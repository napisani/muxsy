// Package luavm runs Lua that muxsy reads, init.lua and repos' .muxsy.lua,
// in gopher-lua states that can reach nothing but Lua's base, string, table
// and math libraries, and converts values across.
//
// gopher-lua is a VM, not a sandbox, so a state opens only those libraries,
// loses the base functions that load code, and runs every call under a
// context deadline the VM checks on every instruction.
package luavm

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	lua "github.com/yuin/gopher-lua"

	"github.com/napisani/muxsy/internal/hook"
)

// LoadTimeout bounds evaluating a file, and a callback's answer.
const LoadTimeout = 2 * time.Second

// Open is a state with the libraries a config may use, without the base
// functions that would run code it never declared, read files or print.
func Open() *lua.LState {
	l := lua.NewState(lua.Options{SkipOpenLibs: true})
	for _, library := range []struct {
		name string
		open lua.LGFunction
	}{{lua.BaseLibName, lua.OpenBase}, {lua.StringLibName, lua.OpenString}, {lua.TabLibName, lua.OpenTable}, {lua.MathLibName, lua.OpenMath}} {
		l.Push(l.NewFunction(library.open))
		l.Push(lua.LString(library.name))
		l.Call(1, 0)
	}
	// _printregs writes to stderr, around the logging print a config is given.
	for _, name := range []string{"dofile", "loadfile", "load", "loadstring", "require", "module", "collectgarbage", "print", "_printregs", "newproxy"} {
		l.SetGlobal(name, lua.LNil)
	}
	return l
}

// Call runs fn with args and returns its nret results, giving up at ctx's
// deadline.
func Call(ctx context.Context, l *lua.LState, fn *lua.LFunction, nret int, args ...lua.LValue) ([]lua.LValue, error) {
	l.SetContext(ctx)
	defer l.RemoveContext()
	l.Push(fn)
	for _, arg := range args {
		l.Push(arg)
	}
	if err := l.PCall(len(args), nret, nil); err != nil {
		return nil, Error(ctx, err)
	}
	results := make([]lua.LValue, nret)
	for index := range results {
		results[index] = l.Get(-nret + index)
	}
	l.Pop(nret)
	return results, nil
}

// ErrTimedOut is init.lua or a hook running past its time.
var ErrTimedOut = errors.New("timed out")

// ScriptError is init.lua failing where Lua says, as "init.lua:3: boom" or,
// for syntax, "init.lua line:3(column:5) ...".
type ScriptError struct {
	// Line is the line Lua names, or zero.
	Line    int
	Message string
}

func (e *ScriptError) Error() string { return e.Message }

// luaPosition is where gopher-lua writes the line in its messages.
var luaPosition = regexp.MustCompile(`^.*?(?::| line:)(\d+)`)

// Error is a failed run as a ScriptError, without the stack traceback.
func Error(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ErrTimedOut
	}
	var apiError *lua.ApiError
	if !errors.As(err, &apiError) || apiError.Object == nil {
		return err
	}
	failure := &ScriptError{Message: strings.TrimSpace(apiError.Object.String())}
	if position := luaPosition.FindStringSubmatch(failure.Message); position != nil {
		failure.Line, _ = strconv.Atoi(position[1])
	}
	return failure
}

// Value is a Lua value as a Setting decodes it: a table whose keys are
// 1..n is a []hook.Value, any other table a map[string]hook.Value.
func Value(value lua.LValue) (hook.Value, error) {
	budget := 4 << 20
	return valueOf(value, 0, &budget)
}

func valueOf(value lua.LValue, depth int, budget *int) (hook.Value, error) {
	*budget -= 16
	if depth > 64 || *budget < 0 {
		return nil, fmt.Errorf("Lua setting data is too large or deeply nested")
	}
	switch value := value.(type) {
	case lua.LString:
		*budget -= len(value)
		if *budget < 0 {
			return nil, fmt.Errorf("Lua setting data is too large")
		}
		return string(value), nil
	case lua.LNumber:
		return float64(value), nil
	case lua.LBool:
		return bool(value), nil
	case *lua.LFunction:
		return hook.Written(), nil
	case *lua.LUserData:
		if _, ok := value.Value.(hook.EmptyJSONArray); ok {
			return hook.EmptyJSONArray{}, nil
		}
	case *lua.LTable:
		keys := 0
		value.ForEach(func(lua.LValue, lua.LValue) { keys++ })
		if keys == value.Len() {
			list := make([]hook.Value, 0, keys)
			for index := 1; index <= keys; index++ {
				item, err := valueOf(value.RawGetInt(index), depth+1, budget)
				if err != nil {
					return nil, err
				}
				list = append(list, item)
			}
			return list, nil
		}
		fields := make(map[string]hook.Value, keys)
		var problem error
		value.ForEach(func(key, item lua.LValue) {
			name, ok := key.(lua.LString)
			if !ok {
				problem = fmt.Errorf("table keys must be names, not %s", key.Type())
				return
			}
			if problem == nil {
				*budget -= len(name)
				fields[string(name)], problem = valueOf(item, depth+1, budget)
			}
		})
		return fields, problem
	}
	return nil, fmt.Errorf("a %s is not a setting value", value.Type())
}

// Table is payload as a Lua table.
func Table(l *lua.LState, payload hook.Table) *lua.LTable {
	table := l.NewTable()
	for key, value := range payload {
		if converted := ToLua(l, value); converted != lua.LNil {
			table.RawSetString(key, converted)
		}
	}
	return table
}

// ToLua is a hook.Value in Lua; nil for a type no ev holds.
func ToLua(l *lua.LState, value hook.Value) lua.LValue {
	switch value := value.(type) {
	case string:
		return lua.LString(value)
	case float64:
		return lua.LNumber(value)
	case bool:
		return lua.LBool(value)
	case []string:
		list := l.NewTable()
		for _, item := range value {
			list.Append(lua.LString(item))
		}
		return list
	case []hook.Value:
		list := l.NewTable()
		for _, item := range value {
			list.Append(ToLua(l, item))
		}
		return list
	case hook.Table:
		return Table(l, value)
	case map[string]hook.Value:
		return Table(l, value)
	}
	return lua.LNil
}

// Answer is value as the callback name's answer: a table as it is, a function's
// result for ev, and nothing for nil.
func Answer(l *lua.LState, value lua.LValue, name string, ev hook.Table) (hook.Value, bool, error) {
	switch value := value.(type) {
	case *lua.LNilType:
		return nil, false, nil
	case *lua.LFunction:
		ctx, cancel := context.WithTimeout(context.Background(), LoadTimeout)
		defer cancel()
		results, err := Call(ctx, l, value, 1, Table(l, ev))
		if err != nil {
			return nil, false, fmt.Errorf("%s: %w", name, err)
		}
		if results[0] == lua.LNil {
			return nil, false, nil
		}
		answer, err := Value(results[0])
		if err != nil {
			return nil, false, hook.Under(name, err)
		}
		return answer, true, nil
	case *lua.LTable:
		answer, err := Value(value)
		if err != nil {
			return nil, false, hook.Under(name, err)
		}
		return answer, true, nil
	}
	return nil, false, hook.Under(name, fmt.Errorf("want a table or a function, not a %s", value.Type()))
}
