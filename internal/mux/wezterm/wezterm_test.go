package wezterm

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/napisani/muxsy/internal/command"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/mux/muxtest"
)

// Workspaces are sessions and tabs windows, in the order WezTerm lists them,
// each pane placed in cells with the directory its cwd URL names.
func TestAListIsReadAsWorkspacesAndTabs(t *testing.T) {
	const list = `[
	{"window_id":0,"tab_id":0,"pane_id":0,"workspace":"work","size":{"rows":40,"cols":60},"title":"nvim","cwd":"file://host/src/my%20app","left_col":0,"top_row":0,"tab_title":"code","is_active":false},
	{"window_id":0,"tab_id":0,"pane_id":3,"workspace":"work","size":{"rows":40,"cols":59},"title":"zsh","cwd":"file:///tmp","left_col":61,"top_row":0,"tab_title":"code","is_active":true},
	{"window_id":1,"tab_id":2,"pane_id":1,"workspace":"default","size":{"rows":24,"cols":80},"title":"bash","cwd":"","tab_title":"","is_active":true},
	{"window_id":0,"tab_id":5,"pane_id":4,"workspace":"work","size":{"rows":40,"cols":120},"title":"sleep","cwd":"file:///var","tab_title":"","is_active":true}]`
	var entries []entry
	if err := json.Unmarshal([]byte(list), &entries); err != nil {
		t.Fatal(err)
	}
	want := mux.Topology{Instance: "wezterm/default", Sessions: []mux.Session{
		{ID: "work", Name: "work", Windows: []mux.Window{
			{ID: "0", Index: 0, Name: "code", Size: mux.Size{Width: 120, Height: 40}, Panes: []mux.Pane{
				{ID: "0", Dir: "/src/my app", Program: "nvim", Rect: &mux.Rect{Width: 60, Height: 40}},
				{ID: "3", Active: true, Dir: "/tmp", Program: "zsh", Rect: &mux.Rect{Left: 61, Width: 59, Height: 40}},
			}},
			{ID: "5", Index: 1, Name: "sleep", Size: mux.Size{Width: 120, Height: 40}, Panes: []mux.Pane{
				{ID: "4", Active: true, Dir: "/var", Program: "sleep", Rect: &mux.Rect{Width: 120, Height: 40}},
			}},
		}},
		{ID: "default", Name: "default", Windows: []mux.Window{
			{ID: "2", Index: 0, Name: "bash", Size: mux.Size{Width: 80, Height: 24}, Panes: []mux.Pane{
				{ID: "1", Active: true, Program: "bash", Rect: &mux.Rect{Width: 80, Height: 24}},
			}},
		}},
	}}
	if got := topologyOf(entries, "wezterm/default"); !reflect.DeepEqual(got, want) {
		gotJSON, _ := json.Marshal(got)
		wantJSON, _ := json.Marshal(want)
		t.Fatalf("topology=%s\nwant     %s", gotJSON, wantJSON)
	}
}

// The root is the one process on the terminal whose parent is elsewhere;
// two such, as from a process that left its parent, name none.
func TestThePanesProcessIsTheOneWezTermStarted(t *testing.T) {
	if pid, ok := rootProcess("  20  10\n  21  20\n  22  21\n"); !ok || pid != 20 {
		t.Fatalf("pid=%d ok=%v", pid, ok)
	}
	if _, ok := rootProcess("  20  10\n  30   1\n"); ok {
		t.Fatal("chose between two roots")
	}
	if _, ok := rootProcess(""); ok {
		t.Fatal("found a root on an empty terminal")
	}
}

func TestAWorkspaceIsQuotedForLua(t *testing.T) {
	if got := luaString("a \"b\" \\ c\n"); got != `"a \"b\" \\ c\n"` {
		t.Fatalf("quoted=%s", got)
	}
}

func TestEveryKeyAgentInputTakesHasASequence(t *testing.T) {
	for _, key := range []string{"Enter", "Escape", "Tab", "BTab", "Space", "BSpace", "Up", "Down", "Left", "Right", "Home", "End", "PageUp", "PageDown"} {
		if _, ok := keySequences[key]; !ok {
			t.Errorf("no WezTerm sequence for %s", key)
		}
	}
}

func TestWezTermKeepsTheMultiplexerContract(t *testing.T) {
	wezterm, server := executables(t)
	muxtest.Contract(t, func(t *testing.T) mux.Backend {
		privateServer(t)
		return New(command.Local{}, wezterm, server)
	})
}

func TestWezTermTerminalsAreDrivenReadAndLaidOut(t *testing.T) {
	wezterm, server := executables(t)
	muxtest.Drive(t, func(t *testing.T) mux.Backend {
		privateServer(t)
		return New(command.Local{}, wezterm, server)
	})
}

// executables are the wezterm and wezterm-mux-server to test with; the test
// is skipped without them.
func executables(t *testing.T) (string, string) {
	t.Helper()
	wezterm, server, err := Executables()
	if err != nil {
		t.Skip(err)
	}
	return wezterm, server
}

// privateServer gives wezterm a runtime directory and an empty config of the
// test's own, where its mux server listens and no GUI is found, and stops
// the server CreateSession starts there with the test.
func privateServer(t *testing.T) {
	t.Helper()
	// A unix socket path is limited to about 100 bytes, which t.TempDir can pass.
	dir, err := os.MkdirTemp("", "wz")
	if err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(dir, "wezterm.lua")
	if err := os.WriteFile(config, []byte("return {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_RUNTIME_DIR", dir)
	t.Setenv("WEZTERM_CONFIG_FILE", config)
	for _, name := range []string{"WEZTERM_UNIX_SOCKET", "WEZTERM_PANE"} {
		t.Setenv(name, "")
		if err := os.Unsetenv(name); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		if pid, err := os.ReadFile(filepath.Join(dir, "wezterm", "pid")); err == nil {
			if pid, err := strconv.Atoi(strings.TrimSpace(string(pid))); err == nil {
				_ = syscall.Kill(pid, syscall.SIGTERM)
			}
		}
		_ = os.RemoveAll(dir)
	})
}
