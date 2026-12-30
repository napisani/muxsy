package luavm

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"

	lua "github.com/yuin/gopher-lua"
)

// arrayMark is the metatable of a table that is a JSON array even when it is
// empty, which Lua cannot otherwise tell from an empty object.
const arrayMark = "muxsy.array"

// maxDepth and maxValues bound a value crossing between Lua and JSON.
const (
	maxDepth  = 64
	maxValues = 200_000
)

func MarkArray(l *lua.LState, table *lua.LTable) *lua.LTable {
	l.SetMetatable(table, l.NewTypeMetatable(arrayMark))
	return table
}

func isArray(l *lua.LState, table *lua.LTable) bool {
	return table.Metatable == l.NewTypeMetatable(arrayMark)
}

// JSONNull is shared within one Lua state. A nil would delete a table field
// or shorten an array whose last item is null.
func JSONNull(l *lua.LState) lua.LValue {
	const key = "muxsy.json.null"
	registry := l.Get(lua.RegistryIndex)
	if value := l.GetField(registry, key); value != lua.LNil {
		return value
	}
	value := l.NewUserData()
	l.SetField(registry, key, value)
	return value
}

// DecodeJSON distinguishes missing input from an explicit JSON null.
func DecodeJSON(l *lua.LState, raw json.RawMessage) (lua.LValue, error) {
	if len(raw) == 0 {
		return lua.LNil, nil
	}
	// CONTRACT: encoding/json decodes unknown JSON into any.
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, err
	}
	return JSONValue(l, value), nil
}

// CONTRACT: value is what encoding/json makes of unknown JSON.
func JSONValue(l *lua.LState, value any) lua.LValue {
	switch value := value.(type) {
	case nil:
		return JSONNull(l)
	case string:
		return lua.LString(value)
	case float64:
		return lua.LNumber(value)
	case bool:
		return lua.LBool(value)
	case []any:
		list := MarkArray(l, l.CreateTable(len(value), 0))
		for index, item := range value {
			list.RawSetInt(index+1, JSONValue(l, item))
		}
		return list
	case map[string]any:
		table := l.CreateTable(0, len(value))
		for key, item := range value {
			table.RawSetString(key, JSONValue(l, item))
		}
		return table
	}
	return lua.LNil
}

// EncodeJSON is a Lua value as JSON: a table with items is an array, and any
// other an object unless marked as an array.
func EncodeJSON(l *lua.LState, value lua.LValue) (json.RawMessage, error) {
	left := maxValues
	plain, err := fromLua(l, value, 0, &left)
	if err != nil {
		return nil, err
	}
	return json.Marshal(plain)
}

// CONTRACT: the result is for encoding/json, which takes any.
func fromLua(l *lua.LState, value lua.LValue, depth int, left *int) (any, error) {
	if *left--; *left < 0 || depth > maxDepth {
		return nil, errors.New("the value is too large or too deeply nested")
	}
	switch value := value.(type) {
	case *lua.LUserData:
		if value == JSONNull(l) {
			return nil, nil
		}
	case *lua.LNilType:
		return nil, nil
	case lua.LString:
		return string(value), nil
	case lua.LBool:
		return bool(value), nil
	case lua.LNumber:
		number := float64(value)
		if math.IsNaN(number) || math.IsInf(number, 0) {
			return nil, errors.New("a number that is not finite has no JSON")
		}
		return number, nil
	case *lua.LTable:
		return fromTable(l, value, depth, left)
	}
	return nil, fmt.Errorf("a %s has no JSON", value.Type())
}

// CONTRACT: the result is for encoding/json, which takes any.
func fromTable(l *lua.LState, table *lua.LTable, depth int, left *int) (any, error) {
	keys := 0
	table.ForEach(func(lua.LValue, lua.LValue) { keys++ })
	if isArray(l, table) || keys > 0 && keys == table.Len() {
		length := table.Len()
		list := make([]any, 0, length)
		for index := 1; index <= length; index++ {
			item, err := fromLua(l, table.RawGetInt(index), depth+1, left)
			if err != nil {
				return nil, err
			}
			list = append(list, item)
		}
		return list, nil
	}
	fields := make(map[string]any, keys)
	var problem error
	table.ForEach(func(key, item lua.LValue) {
		name, ok := key.(lua.LString)
		if problem != nil {
			return
		}
		if !ok {
			problem = fmt.Errorf("a table of names cannot also have the key %s", key.String())
			return
		}
		fields[string(name)], problem = fromLua(l, item, depth+1, left)
	})
	return fields, problem
}
