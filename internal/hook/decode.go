package hook

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
)

// Decode returns a decoder that reads a value of init.lua into a T, then
// converts it. T declares the shape: strings, numbers, bools, []E,
// map[string]E, and structs whose fields carry `lua` tags (see Fields).
// Decoding is strict: a missing field that is not optional, a key no field
// names, a value of the wrong type and a string outside a field's enum are
// errors naming their path. A type whose pointer has FromString(string) may
// also be written as a string, one with FromBool(bool) as a boolean, and a
// type with Validate() error is checked
// once decoded.
func Decode[T, Out any](convert func(T) (Out, error)) func(value Value) (Out, error) {
	return func(value Value) (Out, error) {
		var target T
		if err := decode("", value, reflect.ValueOf(&target).Elem()); err != nil {
			var zero Out
			return zero, err
		}
		return convert(target)
	}
}

// DecodeError is a value of init.lua that does not fit its declared shape.
type DecodeError struct {
	// Path is where in the value, such as ".omarchylab.attach" or "[2]";
	// empty is the value itself.
	Path    string
	Message string
	// Err is the cause, when a convert or a check of the value failed.
	Err error
}

func (e *DecodeError) Error() string {
	if e.Path == "" {
		return e.Message
	}
	return strings.TrimPrefix(e.Path, ".") + ": " + e.Message
}

func (e *DecodeError) Unwrap() error { return e.Err }

// Under names the setting or answer the value belongs to, as in
// "hosts.omarchylab.attach: ...".
func Under(name string, err error) error {
	var decodeErr *DecodeError
	if errors.As(err, &decodeErr) {
		return &DecodeError{Path: "." + name + decodeErr.Path, Message: decodeErr.Message, Err: decodeErr.Err}
	}
	return &DecodeError{Path: "." + name, Message: err.Error(), Err: err}
}

// Function marks a function init.lua wrote where a Setting allows one. The
// function stays in init.lua's state, where muxsy calls it by its path.
type Function struct{ written bool }

// Written is a Function init.lua wrote.
func Written() Function { return Function{written: true} }

// Written reports whether init.lua wrote the function, rather than leaving
// the field out.
func (f Function) Written() bool { return f.written }

var functionType = reflect.TypeFor[Function]()

// IsFunction reports whether t is Function, or a type defined as one to give
// the function a signature: one with a LuaSignature() string method.
func IsFunction(t reflect.Type) bool {
	return t == functionType || (t.Kind() == reflect.Struct && t.ConvertibleTo(functionType))
}

// FromStringer is a type that may also be written as a string.
type FromStringer interface{ FromString(string) }

// FromBooler is a type that may also be written as true or false.
type FromBooler interface{ FromBool(bool) }

// Validator is a type with rules its shape cannot express.
type Validator interface{ Validate() error }

func decode(path string, value Value, target reflect.Value) error {
	if err := decodeShape(path, value, target); err != nil {
		return err
	}
	if validator, ok := target.Addr().Interface().(Validator); ok {
		if err := validator.Validate(); err != nil {
			return &DecodeError{Path: path, Message: err.Error(), Err: err}
		}
	}
	return nil
}

func decodeShape(path string, value Value, target reflect.Value) error {
	if target.Type() == reflect.TypeFor[JSONObject]() {
		body, err := decodeJSONObject(path, value)
		if err == nil {
			target.SetBytes(body)
		}
		return err
	}
	if text, ok := value.(string); ok {
		if shorthand, ok := target.Addr().Interface().(FromStringer); ok {
			shorthand.FromString(text)
			return nil
		}
	}
	if flag, ok := value.(bool); ok {
		if shorthand, ok := target.Addr().Interface().(FromBooler); ok {
			shorthand.FromBool(flag)
			return nil
		}
	}
	// Lua cannot tell an empty list from an empty table of names.
	if list, ok := value.([]Value); ok && len(list) == 0 && (target.Kind() == reflect.Map || target.Kind() == reflect.Struct) {
		value = map[string]Value{}
	}
	mismatch := func(want string) error {
		return &DecodeError{Path: path, Message: fmt.Sprintf("want %s, not %s", want, describe(value))}
	}
	if IsFunction(target.Type()) {
		function, ok := value.(Function)
		if !ok {
			return mismatch("a function")
		}
		target.Set(reflect.ValueOf(function).Convert(target.Type()))
		return nil
	}
	switch target.Kind() {
	case reflect.String:
		text, ok := value.(string)
		if !ok {
			return mismatch("a string")
		}
		target.SetString(text)
	case reflect.Bool:
		flag, ok := value.(bool)
		if !ok {
			return mismatch("true or false")
		}
		target.SetBool(flag)
	case reflect.Float32, reflect.Float64:
		number, ok := value.(float64)
		if !ok {
			return mismatch("a number")
		}
		target.SetFloat(number)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		number, ok := value.(float64)
		if !ok || number != float64(int64(number)) {
			return mismatch("a whole number")
		}
		target.SetInt(int64(number))
	case reflect.Slice:
		list, ok := value.([]Value)
		if !ok {
			return mismatch("a list")
		}
		target.Set(reflect.MakeSlice(target.Type(), len(list), len(list)))
		for index, item := range list {
			if err := decode(fmt.Sprintf("%s[%d]", path, index+1), item, target.Index(index)); err != nil {
				return err
			}
		}
	case reflect.Map:
		entries, ok := value.(map[string]Value)
		if !ok || target.Type().Key().Kind() != reflect.String {
			return mismatch("a table of names")
		}
		target.Set(reflect.MakeMapWithSize(target.Type(), len(entries)))
		for _, key := range sortedKeys(entries) {
			item := reflect.New(target.Type().Elem()).Elem()
			if err := decode(path+"."+key, entries[key], item); err != nil {
				return err
			}
			target.SetMapIndex(reflect.ValueOf(key).Convert(target.Type().Key()), item)
		}
	case reflect.Struct:
		fields, ok := value.(map[string]Value)
		if !ok {
			return mismatch("a table")
		}
		return decodeStruct(path, fields, target)
	default:
		// PANICS: a Setting's shape is a type in code; this is a mistake
		// there, which its decoding test finds.
		panic(fmt.Sprintf("hook.Decode cannot read into a %s", target.Type()))
	}
	return nil
}

func decodeStruct(path string, fields map[string]Value, target reflect.Value) error {
	known := make(map[string]bool)
	for _, field := range Fields(target.Type()) {
		known[field.Name] = true
		value, present := fields[field.Name]
		if !present {
			if !field.Optional {
				return &DecodeError{Path: path + "." + field.Name, Message: "is required"}
			}
			continue
		}
		into := target.Field(field.Index)
		if err := decode(path+"."+field.Name, value, into); err != nil {
			return err
		}
		// An optional field written empty is unset, as one left out is.
		if len(field.Enum) > 0 && !slices.Contains(field.Enum, into.String()) && !(field.Optional && into.String() == "") {
			return &DecodeError{Path: path + "." + field.Name, Message: "must be " + quotedList(field.Enum)}
		}
	}
	for _, key := range sortedKeys(fields) {
		if !known[key] {
			names := make([]string, 0, len(known))
			for name := range known {
				names = append(names, name)
			}
			slices.Sort(names)
			return &DecodeError{Path: path, Message: fmt.Sprintf("unknown key %q; known: %s", key, strings.Join(names, ", "))}
		}
	}
	return nil
}

// Field is one `lua`-tagged field of a struct: `lua:"name"`, with options
// after commas: "optional", and "enum=a|b" for a string that must be one of
// those words; an optional one may also be empty, meaning unset.
type Field struct {
	Name     string
	Index    int
	Optional bool
	Enum     []string
}

// FieldsOf are the `lua`-tagged fields of the struct type T, in order.
func FieldsOf[T any]() []Field { return Fields(reflect.TypeFor[T]()) }

// Fields are the `lua`-tagged fields of the struct type t, in order.
func Fields(t reflect.Type) []Field {
	var fields []Field
	for index := range t.NumField() {
		tag, ok := t.Field(index).Tag.Lookup("lua")
		if !ok {
			continue
		}
		parts := strings.Split(tag, ",")
		field := Field{Name: parts[0], Index: index}
		for _, option := range parts[1:] {
			switch {
			case option == "optional":
				field.Optional = true
			case strings.HasPrefix(option, "enum="):
				field.Enum = strings.Split(strings.TrimPrefix(option, "enum="), "|")
			default:
				// PANICS: tags are written in code; a misspelt option is a
				// mistake there, which its decoding test finds.
				panic(fmt.Sprintf("%s.%s: unknown lua tag option %q", t, t.Field(index).Name, option))
			}
		}
		fields = append(fields, field)
	}
	return fields
}

// quotedList is words as `"a" or "b"`.
func quotedList(words []string) string {
	quoted := make([]string, len(words))
	for index, word := range words {
		quoted[index] = fmt.Sprintf("%q", word)
	}
	if len(quoted) < 2 {
		return strings.Join(quoted, "")
	}
	return strings.Join(quoted[:len(quoted)-1], ", ") + " or " + quoted[len(quoted)-1]
}

// sortedKeys orders a table's keys, so the first error is the same every load.
func sortedKeys(entries map[string]Value) []string {
	keys := make([]string, 0, len(entries))
	for key := range entries {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

func describe(value Value) string {
	switch value.(type) {
	case string:
		return "a string"
	case float64:
		return "a number"
	case bool:
		return "a boolean"
	case []Value:
		return "a list"
	case map[string]Value:
		return "a table"
	case Function:
		return "a function"
	}
	return fmt.Sprintf("%T", value)
}
