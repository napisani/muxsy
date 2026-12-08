package api

import (
	"encoding/json"
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestParseProtocol(t *testing.T) {
	if got, err := ParseProtocol(" 1.12 "); err != nil || got != (Protocol{Major: 1, Minor: 12}) {
		t.Fatalf("got=%v err=%v", got, err)
	}
	for _, bad := range []string{"", "1", "1.x", "-1.0", "1.0.0"} {
		if _, err := ParseProtocol(bad); err == nil {
			t.Fatalf("%q parsed", bad)
		}
	}
}

func TestAListCarriesEachSessionOnceWithItsHiddenFlag(t *testing.T) {
	list := SessionList{All: []Session{{Name: "main"}, {Name: "_popup_x", Hidden: true}}}
	encoded, err := json.Marshal(list)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(encoded, &fields); err != nil {
		t.Fatal(err)
	}
	if _, sent := fields["visible"]; sent || !strings.Contains(string(fields["all"]), `"hidden":true`) {
		t.Fatalf("encoded=%s", encoded)
	}
	if visible := list.Visible(); len(visible) != 1 || visible[0].Name != "main" {
		t.Fatalf("visible=%+v", visible)
	}
}

func TestProtocolOrder(t *testing.T) {
	if !(Protocol{1, 0}).Before(Protocol{1, 1}) || !(Protocol{1, 9}).Before(Protocol{2, 0}) || (Protocol{1, 1}).Before(Protocol{1, 1}) {
		t.Fatal("protocol order")
	}
}

func TestTheCallerIsThePaneOrInAPopupTheSessionOrTheRexBlock(t *testing.T) {
	for env, want := range map[[4]string]Caller{
		{"%7", "/tmp/tmux-501/default,123,4", "", ""}: {Pane: "%7", Multiplexer: "tmux"},
		{"", "/tmp/tmux-501/default,123,4", "", ""}:   {Session: "$4", Multiplexer: "tmux"},
		{"", "", "", ""}: {},
		{"", "/tmp/tmux-501/default,123,x", "", ""}:    {},
		{"", "", "block:1a2b", ""}:                     {Pane: "block:1a2b", Multiplexer: "rex"},
		{"", "", "block:1a2b", "client:9"}:             {Pane: "block:1a2b", Client: "client:9", Multiplexer: "rex"},
		{"%7", "/tmp/tmux-501/default,123,4", "b", ""}: {Pane: "%7", Multiplexer: "tmux"},
	} {
		getenv := func(name string) string {
			switch name {
			case "TMUX_PANE":
				return env[0]
			case "TMUX":
				return env[1]
			case "REX_BLOCK":
				return env[2]
			case "REX_CLIENT":
				return env[3]
			}
			return ""
		}
		if got := CallerFrom(getenv); got != want {
			t.Errorf("TMUX_PANE=%q TMUX=%q REX_BLOCK=%q REX_CLIENT=%q: %+v, want %+v", env[0], env[1], env[2], env[3], got, want)
		}
	}
}

// The contract is what clients depend on, so it depends on nothing else of
// muxsy's.
func TestTheContractImportsNothingElseOfMuxsy(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, spec := range file.Imports {
			if imported, _ := strconv.Unquote(spec.Path.Value); strings.HasPrefix(imported, "github.com/napisani/muxsy/") {
				t.Errorf("%s imports %s", name, imported)
			}
		}
	}
}
