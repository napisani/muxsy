// Package hook declares the places where the user's init.lua changes muxsy.
// An Event is a named moment that hooks, Lua functions registered with on(),
// react to and may answer; a Setting is a value init.lua assigns. Each is
// declared by the package that owns it, so the engine that runs init.lua knows
// none of them by name.
//
// This package imports nothing of muxsy's, so any package can declare a point,
// and the engine depends only on it.
package hook

import (
	"fmt"
	"reflect"
	"time"
)

// Answer is how an Event reads what its hooks return.
type Answer int

const (
	// None ignores return values, so hooks may run in the background.
	None Answer = iota
	// Veto lets any hook stop the moment: returning false, with an optional
	// reason, vetoes it, and the hooks after it do not run. Its hooks run in
	// registration order before the moment goes on.
	Veto
	// Supply is a Veto that also lets a hook do the moment's work itself:
	// the first hook returning a string supplies its result, such as a path
	// it made, and the hooks after it do not run.
	Supply
)

// Spec describes an Event to the engine.
type Spec struct {
	// Name is what on() takes, such as "session.removing". A present
	// participle runs before its moment and may veto it; a past participle
	// reports that it happened.
	Name   string
	Answer Answer
	// Timeout bounds one hook call unless the hook sets its own.
	Timeout time.Duration
	// Budget bounds one Fire over several payloads; zero is no bound beyond
	// each hook's Timeout.
	Budget time.Duration
	// Fields is the struct type whose `lua`-tagged fields a hook's ev
	// holds, which NewEvent sets.
	Fields reflect.Type
}

// Value is a value crossing between Go and init.lua. From init.lua it is a
// string, float64, bool, []Value or map[string]Value; to a hook it is any
// of those, a []string or a Table.
type Value any

// Table is what a hook receives as its ev argument: string, []string or
// nested Table values. The engine adds "event", the Event's name.
type Table map[string]Value

// VetoError is a hook stopping what was about to happen, for its reason.
type VetoError struct{ Reason string }

func (e *VetoError) Error() string { return "cancelled by a hook: " + e.Reason }

// Result is what the hooks of an Event decided for one payload.
type Result struct {
	// Veto is the reason a hook vetoed, or empty when none did.
	Veto string
	// Supplied is what a hook of a Supply event returned, or empty.
	Supplied string
	// Warnings report hooks that failed or timed out without vetoing.
	Warnings []string
}

// Runner runs the hooks registered for an Event, once per payload. A nil
// Runner has no hooks.
type Runner interface {
	Fire(spec Spec, payloads []Table) []Result
}

// Event is a named moment and what its hooks learn of each payload: the
// `lua`-tagged fields of the P that Payload makes of it.
type Event[In, P any] struct {
	Spec
	Payload func(In) P
}

// NewEvent declares an Event; spec.Fields comes from P.
func NewEvent[In, P any](spec Spec, payload func(In) P) Event[In, P] {
	spec.Fields = reflect.TypeFor[P]()
	return Event[In, P]{Spec: spec, Payload: payload}
}

// Fire runs the Event's hooks once per payload, in order, and returns each
// payload's Result.
func (e Event[In, P]) Fire(runner Runner, payloads ...In) []Result {
	if runner == nil {
		return make([]Result, len(payloads))
	}
	tables := make([]Table, len(payloads))
	for index, payload := range payloads {
		tables[index] = TableOf(e.Payload(payload))
	}
	return runner.Fire(e.Spec, tables)
}

// TableOf is the `lua`-tagged fields of the struct payload as a Table:
// strings, string lists, never nil, and nested structs as Tables.
func TableOf[P any](payload P) Table {
	return tableOf(reflect.ValueOf(payload))
}

func tableOf(value reflect.Value) Table {
	table := make(Table)
	for _, field := range Fields(value.Type()) {
		item := value.Field(field.Index)
		switch {
		case item.Kind() == reflect.String:
			table[field.Name] = item.String()
		case item.Kind() == reflect.Slice && item.Type().Elem().Kind() == reflect.String:
			list := make([]string, item.Len())
			for index := range list {
				list[index] = item.Index(index).String()
			}
			table[field.Name] = list
		case item.Kind() == reflect.Struct:
			table[field.Name] = tableOf(item)
		default:
			// PANICS: a payload type declares its fields in code; this is a
			// mistake there, which any test firing the event finds.
			panic(fmt.Sprintf("hook: %s.%s is a %s, which a hook's ev cannot hold", value.Type(), field.Name, item.Type()))
		}
	}
	return table
}

// Callback is a global init.lua may set to a Result, or to a function that
// takes an Event and returns one; muxsy calls it when it needs the answer.
type Callback struct {
	Name string
	// Event and Result are the struct types of the function's ev and of
	// what it returns, for the generated definitions.
	Event, Result reflect.Type
}

// NewCallback declares the Callback name.
func NewCallback[Event, Result any](name string) Callback {
	return Callback{Name: name, Event: reflect.TypeFor[Event](), Result: reflect.TypeFor[Result]()}
}

// Caller calls a Callback, returning its answer as plain data and false when
// it is not set or returned nil.
type Caller interface {
	Call(callback Callback, ev Table) (Value, bool, error)
}

// Decoder describes a Setting to the engine, which decodes each declared
// Setting when init.lua loads, so a bad value is reported then.
type Decoder interface {
	SettingName() string
	// SettingShape is the type the value decodes into, whose shape is what
	// init.lua writes.
	SettingShape() reflect.Type
	// DecodeValue reads a value of init.lua's global into the Setting's
	// type.
	DecodeValue(value Value) (Value, error)
}

// Settings holds the decoded Settings of a loaded init.lua.
type Settings interface {
	// Setting is the decoded value of name, and whether init.lua set it.
	Setting(name string) (Value, bool)
}

// Setting is a global init.lua may assign, such as categories.
type Setting[T any] struct {
	Name   string
	Decode func(value Value) (T, error)
	Shape  reflect.Type
}

// NewSetting declares the Setting name, which init.lua writes as a Shape and
// convert turns into the T muxsy uses, decoded by Decode.
func NewSetting[Shape, T any](name string, convert func(Shape) (T, error)) Setting[T] {
	return Setting[T]{Name: name, Decode: Decode(convert), Shape: reflect.TypeFor[Shape]()}
}

func (s Setting[T]) SettingName() string { return s.Name }

func (s Setting[T]) SettingShape() reflect.Type { return s.Shape }

func (s Setting[T]) DecodeValue(value Value) (Value, error) { return s.Decode(value) }

// Get is the Setting's value, and whether init.lua set it. A nil source
// has none.
func (s Setting[T]) Get(source Settings) (T, bool) {
	var zero T
	if source == nil {
		return zero, false
	}
	value, ok := source.Setting(s.Name)
	if !ok {
		return zero, false
	}
	typed, ok := value.(T)
	return typed, ok
}
