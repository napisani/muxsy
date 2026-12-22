package rex

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/napisani/muxsy/internal/command"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/mux/muxtest"
)

// A window's split tree comes back as muxsy's, each block a pane with what
// its terminal runs, placed in cells from its share of the window.
func TestASnapshotIsReadAsTheTopology(t *testing.T) {
	const read = `{"sessions":[{"view":{"session_id":"session:1","label":"work","active_window_id":"window:2",
	"windows":[{"window_id":"window:1","label":"code","focused_block_id":"block:b","layers":[{"kind":"tiled","layout":
	  {"rect":[0,0,1,1],"split":{"direction":"horizontal","ratio":0.25,
	    "before":{"rect":[0,0,0.25,1],"block_id":"block:a"},
	    "after":{"rect":[0.25,0,0.75,1],"block_id":"block:b"}}}},
	  {"kind":"floating","layout":{"rect":[0.1,0.1,0.8,0.8],"block_id":"block:popup"}}]},
	 {"window_id":"window:2","label":"logs","layers":{}}]},
	"blocks":[{"block_id":"block:a","size":{"columns":40,"rows":40},"process":{"child":{"pid":10,"name":"zsh","cwd":"/home"},"foreground":{"pid":11,"name":"nvim","cwd":"/src"}}},
	 {"block_id":"block:b","size":{"columns":120,"rows":40},"process":{"last_exit":{"exit_code":1},"child":{"pid":12,"name":"zsh","cwd":"/tmp"}}}]}]}`
	var parsed snapshot
	if err := json.Unmarshal([]byte(read), &parsed); err != nil {
		t.Fatal(err)
	}
	want := mux.Topology{Instance: "rex/default", Sessions: []mux.Session{{ID: "session:1", Name: "work", Windows: []mux.Window{
		{
			ID: "window:1", Index: 0, Name: "code", Size: mux.Size{Width: 160, Height: 40},
			Panes: []mux.Pane{
				{ID: "block:a", Program: "nvim", Dir: "/src", Rect: &mux.Rect{Left: 0, Top: 0, Width: 40, Height: 40}},
				{ID: "block:b", Active: true, Dead: true, Program: "zsh", Dir: "/tmp", Rect: &mux.Rect{Left: 40, Top: 0, Width: 120, Height: 40}},
			},
			Tree: &mux.Layout{Horizontal: true, Percent: 75, First: &mux.Layout{Pane: "block:a"}, Second: &mux.Layout{Pane: "block:b"}},
		},
		{ID: "window:2", Index: 1, Name: "logs", Active: true},
	}}}}
	if got := topologyOf(parsed, "rex/default"); !reflect.DeepEqual(got, want) {
		t.Fatalf("topology=%s\nwant     %s", describe(got), describe(want))
	}
}

// describe prints a topology through its pointers, which %+v prints as
// addresses.
func describe(topology mux.Topology) string {
	encoded, _ := json.Marshal(topology)
	return string(encoded)
}

// A screen whose bottom rows are blank keeps them, so the screen is the last
// rows and the scrollback above it stays out.
func TestBlankRowsAtTheBottomOfTheScreenAreKept(t *testing.T) {
	text, x, y := cursor("old\r\ntop\r\ncur\r\n\r\n\x1b[2;4H\n")
	if text != "old\r\ntop\r\ncur\r\n\r\n" || x != 3 || y != 1 {
		t.Fatalf("text=%q x=%d y=%d", text, x, y)
	}
}

func TestTheCursorRexWritesLastIsReadFromZero(t *testing.T) {
	text, x, y := cursor("\x1b[0mone\r\n> typed\x1b[2;8H\n")
	if text != "\x1b[0mone\r\n> typed" || x != 7 || y != 1 {
		t.Fatalf("text=%q x=%d y=%d", text, x, y)
	}
	if text, x, y := cursor("no cursor"); text != "no cursor" || x != 0 || y != 0 {
		t.Fatalf("text=%q x=%d y=%d", text, x, y)
	}
}

// A command with env runs through env, since a Rex terminal takes none; with
// no command, env starts the user's login shell.
func TestEnvStartsTheCommandOrTheShell(t *testing.T) {
	t.Setenv("SHELL", "/bin/zsh")
	for _, c := range []struct {
		command []string
		dir     string
		env     map[string]string
		want    terminalOptions
	}{
		{[]string{"claude"}, "/src", map[string]string{"B": "2", "A": "1"}, terminalOptions{Command: []string{"env", "A=1", "B=2", "claude"}, CWD: "/src"}},
		{nil, "", map[string]string{"A": "1"}, terminalOptions{Command: []string{"env", "A=1", "/bin/zsh", "-l"}}},
		{nil, "", nil, terminalOptions{}},
	} {
		if got := options(c.command, c.dir, c.env); !reflect.DeepEqual(got, c.want) {
			t.Errorf("options(%q, %q, %v)=%+v, want %+v", c.command, c.dir, c.env, got, c.want)
		}
	}
}

func TestEveryKeyAgentInputTakesHasARexName(t *testing.T) {
	for _, key := range []string{"Enter", "Escape", "Tab", "BTab", "Space", "BSpace", "Up", "Down", "Left", "Right", "Home", "End", "PageUp", "PageDown"} {
		if _, ok := keyNames[key]; !ok {
			t.Errorf("no Rex key for %s", key)
		}
	}
}

func TestRexKeepsTheMultiplexerContract(t *testing.T) {
	rex := rexExecutable(t)
	muxtest.Contract(t, func(t *testing.T) mux.Backend {
		return New(command.Local{}, rex, privateServer(t, rex))
	})
}

// rexExecutable is the rex to test with: $MUXSY_TEST_REX, else Executable's;
// the test is skipped without one.
func rexExecutable(t *testing.T) string {
	t.Helper()
	if path := os.Getenv("MUXSY_TEST_REX"); path != "" {
		return path
	}
	path, err := Executable()
	if err != nil {
		t.Skip(err)
	}
	return path
}

// privateServer runs a Rex server of the test's own, with no saved sessions
// and an empty config, and returns its address; it stops with the test.
func privateServer(t *testing.T, rex string) string {
	t.Helper()
	// A unix socket path is limited to about 100 bytes, which t.TempDir can pass.
	dir, err := os.MkdirTemp("", "rex")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	config := filepath.Join(dir, "init.lua")
	if err := os.WriteFile(config, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	address := "unix://" + filepath.Join(dir, "rex.sock")
	server := exec.Command(rex, "server", "run", "--listen", address, "--state-dir", filepath.Join(dir, "state"), "--restore=false", "--config", config)
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = server.Process.Signal(os.Interrupt)
		done := make(chan struct{})
		go func() { _ = server.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			_ = server.Process.Kill()
		}
	})
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if exec.Command(rex, "--autostart=false", "-S", address, "server", "status").Run() == nil {
			return address
		}
	}
	t.Fatalf("the Rex server at %s did not start", address)
	return ""
}

func TestBootIDNamesTheServerRun(t *testing.T) {
	rex := rexExecutable(t)
	backend := New(command.Local{}, rex, privateServer(t, rex))
	boot, err := backend.BootID(context.Background())
	if err != nil || boot == "" {
		t.Fatalf("boot=%q err=%v", boot, err)
	}
	gone := New(command.Local{}, rex, "unix://"+filepath.Join(t.TempDir(), "none.sock"))
	if boot, err := gone.BootID(context.Background()); err != nil || boot != "" {
		t.Fatalf("no server: boot=%q err=%v", boot, err)
	}
}

// eventually polls check until it passes or a few seconds go by, as a
// terminal draws what it is sent a moment later.
func eventually(t *testing.T, what string, check func() (bool, string)) {
	t.Helper()
	var last string
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		var ok bool
		if ok, last = check(); ok {
			return
		}
	}
	t.Fatalf("%s: %s", what, last)
}

// A terminal is typed into, pasted into, read and laid out through the
// operations muxsy's agents and worktrees use.
func TestATerminalIsDrivenReadAndLaidOut(t *testing.T) {
	rex := rexExecutable(t)
	backend := New(command.Local{}, rex, privateServer(t, rex))
	ctx := context.Background()
	dir := t.TempDir()
	session, _, err := backend.CreateSession(ctx, mux.SessionSpec{Name: "driven", Dir: dir, Command: []string{"cat"}})
	if err != nil {
		t.Fatal(err)
	}
	topology, err := backend.Snapshot(ctx)
	if err != nil || len(topology.Sessions) != 1 {
		t.Fatalf("topology=%+v err=%v", topology, err)
	}
	pane := topology.Sessions[0].Windows[0].Panes[0].ID

	if err := backend.Type(ctx, pane, "typed"); err != nil {
		t.Fatal(err)
	}
	if err := backend.Submit(ctx, pane); err != nil {
		t.Fatal(err)
	}
	if err := backend.Paste(ctx, pane, []byte("pasted")); err != nil {
		t.Fatal(err)
	}
	if err := backend.Keys(ctx, pane, []string{"Enter"}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the terminal shows what was typed and pasted", func() (bool, string) {
		captured, err := backend.Capture(ctx, pane, 10)
		return err == nil && strings.Count(captured, "typed") >= 2 && strings.Count(captured, "pasted") >= 2, captured
	})
	viewed, err := backend.View(ctx, pane)
	if err != nil || !strings.Contains(viewed.Screen, "pasted") || viewed.Y < 2 {
		t.Fatalf("view=%+v err=%v", viewed, err)
	}
	if shown, styled, err := backend.Preview(ctx, session, "", ""); err != nil || shown != pane || !strings.Contains(styled, "typed") {
		t.Fatalf("preview pane=%s styled=%q err=%v", shown, styled, err)
	}
	if pid, err := backend.Process(ctx, pane); err != nil || pid <= 0 {
		t.Fatalf("pid=%d err=%v", pid, err)
	}

	beside, err := backend.SplitPane(ctx, pane, mux.SplitSpec{Horizontal: true, Size: 30, Dir: dir, Command: []string{"sleep", "600"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := backend.SelectPane(ctx, beside, true); err != nil {
		t.Fatal(err)
	}
	topology, _ = backend.Snapshot(ctx)
	window := topology.Sessions[0].Windows[0]
	if tree := window.Layout(); len(window.Panes) != 2 || !tree.Horizontal || tree.Percent != 30 || tree.First.Pane != pane || tree.Second.Pane != beside {
		t.Fatalf("window=%+v tree=%+v", window, tree)
	}
	if !slices.ContainsFunc(window.Panes, func(p mux.Pane) bool { return p.ID == beside && p.Active }) {
		t.Fatalf("the split is not focused: %+v", window.Panes)
	}
	paths, err := backend.PanePaths(ctx, session)
	if err != nil || len(paths) != 2 || !slices.ContainsFunc(paths, func(path string) bool { return sameDir(path, dir) }) {
		t.Fatalf("paths=%q err=%v", paths, err)
	}
}

func sameDir(got, want string) bool {
	resolve := func(path string) string {
		if resolved, err := filepath.EvalSymlinks(path); err == nil {
			return resolved
		}
		return path
	}
	return resolve(got) == resolve(want)
}

// A change calls back, and reading a snapshot, which attaches to every
// session, does not.
func TestAChangeCallsBackAndASnapshotDoesNot(t *testing.T) {
	rex := rexExecutable(t)
	backend := New(command.Local{}, rex, privateServer(t, rex))
	ctx := context.Background()
	if _, _, err := backend.CreateSession(ctx, mux.SessionSpec{Name: "watched", Command: []string{"sleep", "600"}}); err != nil {
		t.Fatal(err)
	}
	changed := make(chan struct{}, 64)
	remove, err := backend.Notify(ctx, mux.Change{Func: func() { changed <- struct{}{} }})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := remove(ctx); err != nil {
			t.Error(err)
		}
	}()
	// rex events subscribes a moment after it starts, and the new session's
	// terminal reports its program starting a moment after that.
	for quiet := false; !quiet; {
		select {
		case <-changed:
		case <-time.After(500 * time.Millisecond):
			quiet = true
		}
	}
	if _, err := backend.Snapshot(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case <-changed:
		t.Fatal("a snapshot called back")
	case <-time.After(500 * time.Millisecond):
	}
	if _, _, err := backend.CreateSession(ctx, mux.SessionSpec{Name: "new", Command: []string{"sleep", "600"}}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-changed:
	case <-time.After(5 * time.Second):
		t.Fatal("a new session did not call back")
	}
}

// While a popup in a floating layer has the focus, the window's active pane
// is its first tiled block, not the popup.
func TestAFocusedPopupIsNoActivePane(t *testing.T) {
	var w window
	const read = `{"window_id":"window:1","focused_block_id":"block:popup","layers":[
	  {"kind":"tiled","layout":{"split":{"direction":"vertical","ratio":0.5,"before":{"block_id":"block:a"},"after":{"block_id":"block:b"}}}},
	  {"kind":"floating","layout":{"block_id":"block:popup"}}]}`
	if err := json.Unmarshal([]byte(read), &w); err != nil {
		t.Fatal(err)
	}
	if shown := w.shown(); shown != "block:a" {
		t.Fatalf("shown=%q", shown)
	}
	w.FocusedBlockID = "block:b"
	if shown := w.shown(); shown != "block:b" {
		t.Fatalf("shown=%q", shown)
	}
}

// What changes a snapshot sets off a refresh, at either level; the client
// events a snapshot raises itself, and a terminal's other events, do not.
func TestOnlyEventsThatChangeASnapshotCallBack(t *testing.T) {
	for line, want := range map[string]bool{
		`{"type":"session_created","payload":{}}`:                                       true,
		`{"type":"session_label_changed","payload":{}}`:                                 true,
		`{"type":"session_event","payload":{"event":{"type":"session_label_changed"}}}`: true,
		`{"type":"session_event","payload":{"event":{"type":"block_closed"}}}`:          true,
		`{"type":"client_joined","payload":{}}`:                                         false,
		`{"type":"session_event","payload":{"event":{"type":"client_connected"}}}`:      false,
		`{"type":"session_event","payload":{"event":{"type":"block_owner_changed"}}}`:   false,
		`{"type":"session_event","payload":{}}`:                                         false,
		`{"type":"session_event","payload":{"event":{"type":"block_event","payload":{"creator_name":"com.superlogical.terminal","name":"pwd_changed"}}}}`: true,
		`{"type":"session_event","payload":{"event":{"type":"block_event","payload":{"creator_name":"com.superlogical.terminal","name":"bell"}}}}`:        false,
		`{"type":"session_event","payload":{"event":{"type":"block_event","payload":{"creator_name":"other","name":"pwd_changed"}}}}`:                     false,
	} {
		var read event
		if err := json.Unmarshal([]byte(line), &read); err != nil {
			t.Fatal(err)
		}
		if got := read.changes(); got != want {
			t.Errorf("%s: changes=%v, want %v", line, got, want)
		}
	}
}

// A screen cleared over scrollback reads as the screen alone, its blank rows
// included, with the history asked for above it.
func TestAScreenClearedOverScrollbackReadsAsTheScreen(t *testing.T) {
	rex := rexExecutable(t)
	backend := New(command.Local{}, rex, privateServer(t, rex))
	ctx := context.Background()
	if _, _, err := backend.CreateSession(ctx, mux.SessionSpec{Name: "cleared", Width: 80, Height: 24, Command: []string{"sh", "-c", `seq 1 60; printf '\033[2J\033[H'; echo top; sleep 600`}}); err != nil {
		t.Fatal(err)
	}
	topology, err := backend.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	pane := topology.Sessions[0].Windows[0].Panes[0].ID
	eventually(t, "the screen shows only top", func() (bool, string) {
		captured, err := backend.Capture(ctx, pane, 0)
		return err == nil && strings.HasPrefix(captured, "top\n") && strings.Count(captured, "\n") == 24, captured
	})
	viewed, err := backend.View(ctx, pane)
	if err != nil || !strings.HasPrefix(viewed.Screen, "top") || viewed.Y != 1 || viewed.X != 0 {
		t.Fatalf("view=%+v err=%v", viewed, err)
	}
	if captured, err := backend.Capture(ctx, pane, 2); err != nil || !strings.HasPrefix(captured, "36\n37\ntop\n") {
		t.Fatalf("with history: %q err=%v", captured, err)
	}
}
