package muxtest

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/napisani/muxsy/internal/mux"
)

// Drive checks a real multiplexer's terminals through what muxsy's agents
// and worktrees do with them: type, paste, press keys, read the screen apart
// from its scrollback, find the program a pane started, and split it. open
// returns a Backend over an empty server, which must create sessions and
// split panes.
func Drive(t *testing.T, open func(t *testing.T) mux.Backend) {
	t.Helper()
	ctx := context.Background()
	backend := open(t)
	sessions := sessionsOf(t, backend)
	splitter, err := mux.SplitterOf(backend)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	started := filepath.Join(dir, "started")
	script := `echo $$ "$MUXSY_DRIVE" > "$0"; seq 1 60; printf '\033[2J\033[H'; echo top; exec cat`
	session, _, err := sessions.CreateSession(ctx, mux.SessionSpec{
		Name: "driven", Dir: dir, Command: []string{"sh", "-c", script, started}, Env: map[string]string{"MUXSY_DRIVE": "env"},
	})
	if err != nil {
		t.Fatal(err)
	}
	pane := find(t, backend, session).Windows[0].Panes[0].ID

	var screen string
	eventually(t, "the screen shows only top", func() (bool, string) {
		screen, err = backend.Capture(ctx, pane, 0)
		return err == nil && strings.HasPrefix(screen, "top\n"), screen
	})
	viewed, err := backend.View(ctx, pane)
	if err != nil || !strings.HasPrefix(viewed.Screen, "top\n") || viewed.X != 0 || viewed.Y != 1 {
		t.Fatalf("view=%+v err=%v", viewed, err)
	}
	if rows := strings.Count(viewed.Screen, "\n") + 1; strings.Count(screen, "\n") != rows {
		t.Fatalf("captured %d rows of a %d-row screen: %q", strings.Count(screen, "\n"), rows, screen)
	}
	withHistory, err := backend.Capture(ctx, pane, 2)
	above, ok := strings.CutSuffix(withHistory, screen)
	if lines := strings.Split(strings.TrimSuffix(above, "\n"), "\n"); err != nil || !ok || len(lines) != 2 || !printedBefore(lines) {
		t.Fatalf("two rows of history over the screen: %q err=%v", withHistory, err)
	}

	pid, err := backend.Process(ctx, pane)
	if wrote, _ := os.ReadFile(started); err != nil || string(wrote) != strconv.Itoa(pid)+" env\n" {
		t.Fatalf("process=%d err=%v; the pane's program wrote %q", pid, err, wrote)
	}

	for _, step := range []func() error{
		func() error { return backend.Type(ctx, pane, "typed") },
		func() error { return backend.Submit(ctx, pane) },
		func() error { return backend.Paste(ctx, pane, []byte("pasted")) },
		func() error { return backend.Keys(ctx, pane, []string{"Enter"}) },
	} {
		if err := step(); err != nil {
			t.Fatal(err)
		}
	}
	eventually(t, "the terminal echoes what was typed and pasted, and cat repeats it", func() (bool, string) {
		captured, err := backend.Capture(ctx, pane, 0)
		return err == nil && strings.Count(captured, "typed") >= 2 && strings.Count(captured, "pasted") >= 2, captured
	})
	if shown, styled, err := backend.Preview(ctx, session, "", ""); err != nil || shown != pane || !strings.Contains(styled, "typed") {
		t.Fatalf("preview pane=%s styled=%q err=%v", shown, styled, err)
	}

	beside, err := splitter.SplitPane(ctx, pane, mux.SplitSpec{Horizontal: true, Dir: dir, Command: []string{"sleep", "600"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := splitter.SelectPane(ctx, beside, false); err != nil {
		t.Fatal(err)
	}
	window := find(t, backend, session).Windows[0]
	if tree := window.Layout(); len(window.Panes) != 2 || !tree.Horizontal || tree.First.Pane != pane || tree.Second.Pane != beside {
		t.Fatalf("window=%+v tree=%+v", window, tree)
	}
	if !slices.ContainsFunc(window.Panes, func(p mux.Pane) bool { return p.ID == beside && p.Active }) {
		t.Fatalf("the split is not selected: %+v", window.Panes)
	}
	paths, err := sessions.PanePaths(ctx, session)
	if err != nil || len(paths) != 2 || !slices.ContainsFunc(paths, func(path string) bool { return sameDir(path, dir) }) {
		t.Fatalf("paths=%q err=%v", paths, err)
	}
	if err := backend.Close(ctx, beside); err != nil {
		t.Fatal(err)
	}
	if window := find(t, backend, session).Windows[0]; len(window.Panes) != 1 {
		t.Fatalf("after closing the split: %+v", window)
	}
}

// printedBefore reports whether history lines are what seq printed before
// the screen was cleared: numbers, with at most a blank row among them, as
// a multiplexer that keeps a cleared screen in the scrollback keeps the row
// its cursor was on.
func printedBefore(lines []string) bool {
	blank := 0
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			blank++
		} else if _, err := strconv.Atoi(strings.TrimSpace(line)); err != nil {
			return false
		}
	}
	return blank < len(lines) && blank <= 1
}

// eventually polls check, as a terminal draws what it is sent a moment later.
func eventually(t *testing.T, what string, check func() (bool, string)) {
	t.Helper()
	var last string
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		var ok bool
		if ok, last = check(); ok {
			return
		}
	}
	t.Fatalf("%s: %s", what, last)
}
