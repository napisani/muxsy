package luavm

import (
	"context"
	"errors"
	"fmt"
	"strings"

	lua "github.com/yuin/gopher-lua"

	"github.com/napisani/muxsy/internal/hook"
)

// Script is a Lua file that returns one table, such as a repository's
// .muxsy.lua, evaluated in a state of its own: Lua's base, string, table and
// math libraries, with nothing that loads code, runs commands, registers
// hooks or prints.
type Script struct {
	l     *lua.LState
	table *lua.LTable
}

// ErrNotATable is a file that returns something other than a table.
var ErrNotATable = errors.New("it must return a table")

// Evaluate runs source, named name in errors, under the time init.lua has to
// load. The caller closes the Script.
func Evaluate(name, source string) (*Script, error) {
	l := Open()
	chunk, err := l.Load(strings.NewReader(source), name)
	if err != nil {
		l.Close()
		return nil, Error(context.Background(), err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), LoadTimeout)
	defer cancel()
	results, err := Call(ctx, l, chunk, 1)
	if err != nil {
		l.Close()
		return nil, err
	}
	table, ok := results[0].(*lua.LTable)
	if !ok {
		l.Close()
		return nil, fmt.Errorf("%s returns a %s: %w", name, results[0].Type(), ErrNotATable)
	}
	return &Script{l: l, table: table}, nil
}

func (s *Script) Close() { s.l.Close() }

// Data is the returned table as plain data, without the callbacks' fields.
func (s *Script) Data(callbacks ...hook.Callback) (hook.Value, error) {
	data := s.l.NewTable()
	s.table.ForEach(func(key, value lua.LValue) { data.RawSet(key, value) })
	for _, callback := range callbacks {
		data.RawSetString(callback.Name, lua.LNil)
	}
	return Value(data)
}

// Has reports whether the table sets callback.
func (s *Script) Has(callback hook.Callback) bool {
	return s.table.RawGetString(callback.Name) != lua.LNil
}

// Call answers callback from the table's field of that name.
func (s *Script) Call(callback hook.Callback, ev hook.Table) (hook.Value, bool, error) {
	return Answer(s.l, s.table.RawGetString(callback.Name), callback.Name, ev)
}
