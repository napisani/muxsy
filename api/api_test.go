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
	popup := "/tmp/tmux-501/default,123,4"
	for _, c := range []struct {
		env  map[string]string
		want Caller
	}{
		{map[string]string{"TMUX_PANE": "%7", "TMUX": popup}, Caller{Pane: "%7", Multiplexer: "tmux"}},
		{map[string]string{"TMUX": popup}, Caller{Session: "$4", Multiplexer: "tmux"}},
		{map[string]string{}, Caller{}},
		{map[string]string{"TMUX": "/tmp/tmux-501/default,123,x"}, Caller{}},
		{map[string]string{"REX_BLOCK": "block:1a2b"}, Caller{Pane: "block:1a2b", Multiplexer: "rex"}},
		{map[string]string{"REX_BLOCK": "block:1a2b", "REX_CLIENT": "client:9"}, Caller{Pane: "block:1a2b", Client: "client:9", Multiplexer: "rex"}},
		{map[string]string{"TMUX_PANE": "%7", "TMUX": popup, "REX_BLOCK": "b"}, Caller{Pane: "%7", Multiplexer: "tmux"}},
		{map[string]string{"ZELLIJ_SESSION_NAME": "work", "ZELLIJ_PANE_ID": "3"}, Caller{Pane: "work:terminal_3", Multiplexer: "zellij"}},
		{map[string]string{"ZELLIJ_SESSION_NAME": "work"}, Caller{}},
		{map[string]string{"ZELLIJ_SESSION_NAME": "work", "ZELLIJ_PANE_ID": "plugin_3"}, Caller{}},
		{map[string]string{"ZELLIJ_SESSION_NAME": "work", "ZELLIJ_PANE_ID": "3", "TMUX_PANE": "%7"}, Caller{Pane: "%7", Multiplexer: "tmux"}},
		{map[string]string{"WEZTERM_PANE": "12"}, Caller{Pane: "12", Multiplexer: "wezterm"}},
		{map[string]string{"WEZTERM_PANE": "12", "ZELLIJ_SESSION_NAME": "work", "ZELLIJ_PANE_ID": "3"}, Caller{Pane: "work:terminal_3", Multiplexer: "zellij"}},
		{map[string]string{"WEZTERM_PANE": "12", "REX_BLOCK": "b"}, Caller{Pane: "b", Multiplexer: "rex"}},
	} {
		if got := CallerFrom(func(name string) string { return c.env[name] }); got != c.want {
			t.Errorf("%v: %+v, want %+v", c.env, got, c.want)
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
