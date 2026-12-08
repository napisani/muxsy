package hook

import (
	"errors"
	"reflect"
	"testing"
)

type door struct {
	Name   string            `lua:"name"`
	Floors int               `lua:"floors,optional"`
	Open   bool              `lua:"open,optional"`
	Tags   []string          `lua:"tags,optional"`
	Keys   map[string]string `lua:"keys,optional"`
	// Ignored has no lua tag, so init.lua cannot set it.
	Ignored string
}

// FromString reads a door written as just its name.
func (d *door) FromString(name string) { d.Name = name }

func (d *door) Validate() error {
	if d.Name == "back" {
		return errors.New("the back door stays shut")
	}
	return nil
}

func doors(value Value) (map[string]door, error) {
	return Decode(func(doors map[string]door) (map[string]door, error) { return doors, nil })(value)
}

func TestDecodeReadsADeclaredShape(t *testing.T) {
	got, err := doors(map[string]Value{
		"front": map[string]Value{"name": "front", "floors": 2.0, "open": true, "tags": []Value{"red"}, "keys": map[string]Value{"a": "b"}},
		"side":  "side",
	})
	want := map[string]door{
		"front": {Name: "front", Floors: 2, Open: true, Tags: []string{"red"}, Keys: map[string]string{"a": "b"}},
		"side":  {Name: "side"},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got=%+v err=%v", got, err)
	}
	// Lua writes an empty table of names as an empty list.
	if got, err := doors([]Value{}); err != nil || len(got) != 0 {
		t.Fatalf("an empty table of doors: %+v %v", got, err)
	}
	if _, err := doors(map[string]Value{"none": []Value{}}); err == nil || err.Error() != "none.name: is required" {
		t.Fatalf("an empty table for a door: %v", err)
	}
}

func TestDecodeErrorsNameTheirPath(t *testing.T) {
	for value, want := range map[*Value]string{
		ptr("front"):                    "want a table of names, not a string",
		ptr(map[string]Value{"f": 3.0}): "f: want a table, not a number",
		ptr(map[string]Value{"f": map[string]Value{"name": 1.0}}):                            "f.name: want a string, not a number",
		ptr(map[string]Value{"f": map[string]Value{"nmae": "x"}}):                            "f.name: is required",
		ptr(map[string]Value{"f": map[string]Value{"name": "x", "nmae": "x"}}):               `f: unknown key "nmae"; known: floors, keys, name, open, tags`,
		ptr(map[string]Value{"f": map[string]Value{"name": "x", "floors": 1.5}}):             "f.floors: want a whole number, not a number",
		ptr(map[string]Value{"f": map[string]Value{"name": "x", "tags": []Value{"a", 2.0}}}): "f.tags[2]: want a string, not a number",
		ptr(map[string]Value{"f": "back"}):                                                   "f: the back door stays shut",
	} {
		if _, err := doors(*value); err == nil || err.Error() != want {
			t.Errorf("%#v: err=%v, want %q", *value, err, want)
		}
	}
}

func TestUnderNamesTheSetting(t *testing.T) {
	_, err := doors(map[string]Value{"f": map[string]Value{"name": 1.0}})
	if got := Under("doors", err).Error(); got != "doors.f.name: want a string, not a number" {
		t.Fatalf("got %q", got)
	}
	if got := Under("doors", errors.New("duplicate")).Error(); got != "doors: duplicate" {
		t.Fatalf("got %q", got)
	}
}

func ptr(value Value) *Value { return &value }

type lock struct {
	Kind string `lua:"kind,optional,enum=key|code"`
}

func TestAnEnumTakesOnlyItsWordsOrNothing(t *testing.T) {
	read := Decode(func(l lock) (lock, error) { return l, nil })
	for value, want := range map[string]string{"code": "code", "": ""} {
		if got, err := read(map[string]Value{"kind": value}); err != nil || got.Kind != want {
			t.Errorf("%q: got=%+v err=%v", value, got, err)
		}
	}
	if _, err := read(map[string]Value{}); err != nil {
		t.Errorf("left out: %v", err)
	}
	if _, err := read(map[string]Value{"kind": "card"}); err == nil || err.Error() != `kind: must be "key" or "code"` {
		t.Errorf("a word outside the enum: %v", err)
	}
}
