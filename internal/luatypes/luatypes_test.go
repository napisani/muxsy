package luatypes_test

import (
	"strings"
	"testing"

	"github.com/napisani/muxsy/internal/hook"
	"github.com/napisani/muxsy/internal/luatypes"
)

type door struct {
	Name  string `lua:"name"`
	Shape string `lua:"shape,optional,enum=round|square"`
}

func (d *door) FromString(name string) { d.Name = name }

type house struct {
	Doors map[string]door `lua:"doors"`
	Floor int             `lua:"floor,optional"`
}

// bell is true, or the tune it plays.
type bell struct {
	on   bool
	tune string
}

func (b *bell) FromBool(on bool) { b.on = on }

func (b *bell) FromString(tune string) { b.tune = tune }

type porch struct {
	Bell bell `lua:"bell,optional"`
}

type street struct {
	Name string `lua:"name"`
}

type knock struct {
	Door  string   `lua:"door"`
	Times []string `lua:"times"`
}

func TestEachDeclarationBecomesItsLuaType(t *testing.T) {
	setting := hook.NewSetting("house", func(h house) (house, error) { return h, nil })
	knocking := hook.NewEvent(hook.Spec{Name: "door.knocking", Answer: hook.Veto}, func(k knock) knock { return k })
	knocked := hook.NewEvent(hook.Spec{Name: "door.knocked", Answer: hook.None}, func(k knock) knock { return k })
	answer := hook.NewCallback[knock, porch]("prepare_porch")
	initOnly := hook.NewCallback[knock, porch]("prepare_hall")
	file := hook.NewSetting("street", func(s street) (street, error) { return s, nil })
	out := luatypes.Write([]hook.Spec{knocking.Spec, knocked.Spec}, []hook.Decoder{setting}, []hook.Callback{answer, initOnly},
		[]luatypes.File{{Shape: file, Callbacks: []hook.Callback{answer}}})
	for _, want := range []string{
		"---@meta muxsy\n",
		"---@class (exact) muxsy.luatypes_test.door\n---@field name string\n---@field shape? \"round\"|\"square\"\n",
		"---@class (exact) muxsy.luatypes_test.house\n---@field doors table<string, string|muxsy.luatypes_test.door>\n---@field floor? integer\n",
		"---@class (exact) muxsy.luatypes_test.knock\n---@field event string # the event's name\n---@field door string\n---@field times string[]\n",
		`---@alias muxsy.Event "door.knocking"|"door.knocked"`,
		`---@overload fun(event: "door.knocking", fn: (fun(ev: muxsy.luatypes_test.knock): boolean?, string?), options?: muxsy.HookOptions)`,
		`---@overload fun(event: "door.knocked", fn: (fun(ev: muxsy.luatypes_test.knock)), options?: muxsy.HookOptions)`,
		"---@type muxsy.luatypes_test.house\nhouse = nil\n",
		"function on(event, fn, options) end",
		"function run_command(host, argv, options) end",
		"---@class (exact) muxsy.luatypes_test.porch\n---@field bell? boolean|string\n",
		"---@type muxsy.luatypes_test.porch|fun(ev: muxsy.luatypes_test.knock): muxsy.luatypes_test.porch?\nprepare_porch = nil\n",
		"---@class (exact) muxsy.luatypes_test.street\n---@field prepare_porch? muxsy.luatypes_test.porch|fun(ev: muxsy.luatypes_test.knock): muxsy.luatypes_test.porch?\n---@field name string\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "---@field prepare_hall") {
		t.Error("a file was given a callback it does not take")
	}
	if strings.Count(out, "---@class (exact) muxsy.luatypes_test.knock") != 1 {
		t.Error("a payload two events share is declared twice")
	}
}
