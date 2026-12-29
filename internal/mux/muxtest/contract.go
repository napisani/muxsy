package muxtest

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/napisani/muxsy/internal/mux"
)

// Contract checks what every mux.Backend must do, so a test adapter that
// stands in for a real one behaves as it does. open returns a Backend over an
// empty server, its own for each case. Commands the cases start run until
// killed, which a real multiplexer needs to keep a pane open and this
// Backend ignores.
func Contract(t *testing.T, open func(t *testing.T) mux.Backend) {
	t.Helper()
	ctx := context.Background()
	long := []string{"sleep", "600"}

	t.Run("an empty server has no sessions", func(t *testing.T) {
		topology, err := open(t).Snapshot(ctx)
		if err != nil || len(topology.Sessions) != 0 {
			t.Fatalf("topology=%+v err=%v", topology, err)
		}
	})

	t.Run("every group it declares is reachable", func(t *testing.T) {
		backend := open(t)
		caps := backend.Caps()
		checks := []struct {
			declared bool
			group    string
			reach    func() error
		}{
			{caps.Sessions, "sessions", func() error { _, err := mux.SessionsOf(backend); return err }},
			{caps.SwitchClient, "switching clients", func() error { _, err := mux.SwitcherOf(backend); return err }},
			{caps.Events, "events", func() error { _, err := mux.EventsOf(backend); return err }},
			{caps.BootID, "boot id", func() error { _, err := mux.BootIDOf(backend); return err }},
			{caps.Attach, "attaching", func() error { _, err := mux.AttacherOf(backend); return err }},
			{caps.HostWindows, "host windows", func() error { _, err := mux.HostWindowsOf(backend); return err }},
			{caps.Split, "splitting", func() error { _, err := mux.SplitterOf(backend); return err }},
			{caps.PeerSessions, "showing other hosts' sessions", func() error { _, err := mux.PeerSessionsOf(backend); return err }},
			{caps.Terminals, "streaming terminals", func() error { _, err := mux.TerminalsOf(backend); return err }},
			{caps.Guarded, "guarded writes", func() error { _, err := mux.GuardedOf(backend); return err }},
		}
		for _, check := range checks {
			if err := check.reach(); check.declared && err != nil {
				t.Errorf("declares %s but: %v", check.group, err)
			}
		}
		if _, ok := mux.KeeperOf(backend); caps.KeepAttached && !ok {
			t.Error("declares keeping clients attached but does not")
		}
	})

	t.Run("a session is created as specified and named until killed", func(t *testing.T) {
		backend := open(t)
		sessions := sessionsOf(t, backend)
		dir := t.TempDir()
		id, name, err := sessions.CreateSession(ctx, mux.SessionSpec{Name: "contract", Window: "main", Dir: dir, Command: long})
		if err != nil || name != "contract" {
			t.Fatalf("create id=%q name=%q err=%v", id, name, err)
		}
		session := find(t, backend, id)
		if session.Name != "contract" || len(session.Windows) != 1 || session.Windows[0].Name != "main" || len(session.Windows[0].Panes) != 1 {
			t.Fatalf("session=%+v", session)
		}
		if got := session.Windows[0].Panes[0].Dir; !sameDir(got, dir) {
			t.Errorf("pane dir=%q, want %q", got, dir)
		}
		if paths, err := sessions.PanePaths(ctx, id); err != nil || !slices.ContainsFunc(paths, func(path string) bool { return sameDir(path, dir) }) {
			t.Errorf("pane paths=%q err=%v, want %q", paths, err, dir)
		}
		if got, err := sessions.SessionName(ctx, id); err != nil || got != "contract" {
			t.Errorf("name=%q err=%v", got, err)
		}
		if _, _, err := sessions.CreateSession(ctx, mux.SessionSpec{Name: "contract", Command: long}); err == nil {
			t.Error("a second session took a name in use")
		}
		if err := sessions.KillSession(ctx, id); err != nil {
			t.Fatal(err)
		}
		if _, err := sessions.SessionName(ctx, id); !errors.Is(err, mux.ErrSessionGone) {
			t.Errorf("a killed session's name: %v, want ErrSessionGone", err)
		}
		if err := sessions.KillSession(ctx, id); err != nil {
			t.Errorf("killing a session again: %v", err)
		}
		if topology, _ := backend.Snapshot(ctx); len(topology.Sessions) != 0 {
			t.Errorf("a killed session is listed: %+v", topology.Sessions)
		}
	})

	t.Run("a guarded write lands only on the screen it read", func(t *testing.T) {
		backend := open(t)
		guarded, err := mux.GuardedOf(backend)
		if err != nil {
			t.Skip("no guarded writes")
		}
		id, _, err := sessionsOf(t, backend).CreateSession(ctx, mux.SessionSpec{Name: "guarded", Command: long})
		if err != nil {
			t.Fatal(err)
		}
		pane := find(t, backend, id).Windows[0].Panes[0].ID
		seen, err := backend.View(ctx, pane)
		if err != nil {
			t.Fatal(err)
		}
		other := seen
		other.Screen += "\na line it never showed"
		if wrote, err := guarded.WriteIfShown(ctx, pane, other, []mux.Input{{Keys: []string{"Enter"}}}); err != nil || wrote {
			t.Errorf("a write on a screen it does not show: wrote=%v err=%v", wrote, err)
		}
		if wrote, err := guarded.WriteIfShown(ctx, pane, seen, []mux.Input{{Keys: []string{"Enter"}}}); err != nil || !wrote {
			t.Errorf("a write on the screen it shows: wrote=%v err=%v", wrote, err)
		}
	})

	t.Run("a pane spawns in a new window of its session and closes with it", func(t *testing.T) {
		backend := open(t)
		id, _, err := sessionsOf(t, backend).CreateSession(ctx, mux.SessionSpec{Name: "spawned", Window: "main", Command: long})
		if err != nil {
			t.Fatal(err)
		}
		dir := t.TempDir()
		pane, err := backend.Spawn(ctx, mux.SpawnSpec{Session: id, Name: "second", Dir: dir, Command: long})
		if err != nil {
			t.Fatal(err)
		}
		session := find(t, backend, id)
		window := slices.IndexFunc(session.Windows, func(window mux.Window) bool {
			return slices.ContainsFunc(window.Panes, func(found mux.Pane) bool { return found.ID == pane })
		})
		if len(session.Windows) != 2 || window < 0 || session.Windows[window].Name != "second" || len(session.Windows[window].Panes) != 1 {
			t.Fatalf("pane %s in session=%+v", pane, session)
		}
		if got := session.Windows[window].Panes[0].Dir; !sameDir(got, dir) {
			t.Errorf("spawned pane dir=%q, want %q", got, dir)
		}
		if err := backend.Close(ctx, pane); err != nil {
			t.Fatal(err)
		}
		if session := find(t, backend, id); len(session.Windows) != 1 || session.Windows[0].Name != "main" {
			t.Fatalf("after closing the pane: %+v", session)
		}
	})

	t.Run("a terminal streams a pane, types into it, redraws it, is no client of it and ends with it", func(t *testing.T) {
		backend := open(t)
		terminals, err := mux.TerminalsOf(backend)
		if err != nil {
			t.Skipf("streaming terminals: %v", err)
		}
		id, _, err := sessionsOf(t, backend).CreateSession(ctx, mux.SessionSpec{Name: "stream", Command: long})
		if err != nil {
			t.Fatal(err)
		}
		pane := find(t, backend, id).Windows[0].Panes[0].ID
		var got outputs
		stream, err := terminals.OpenTerminal(ctx, id, pane, got.add)
		if err != nil {
			t.Fatal(err)
		}
		next := got.waitFor(t, 0, "first screen", func(output mux.TerminalOutput) bool {
			return output.Size != nil && output.Size.Width > 0 && strings.HasPrefix(string(output.Screen), mux.ScreenReset)
		})
		// The pane's terminal echoes what is typed, though its program reads none.
		if err := stream.Input(ctx, []byte("typed")); err != nil {
			t.Fatal(err)
		}
		next = got.waitFor(t, next, "the typed text echoed", func(output mux.TerminalOutput) bool {
			return strings.Contains(string(output.Data), "typed") || strings.Contains(string(output.Screen), "typed")
		})
		if err := stream.Redraw(ctx); err != nil {
			t.Fatal(err)
		}
		got.waitFor(t, next, "a screen redrawn with the typed text", func(output mux.TerminalOutput) bool {
			return output.Size != nil && strings.HasPrefix(string(output.Screen), mux.ScreenReset) && strings.Contains(string(output.Screen), "typed")
		})
		if switcher, err := mux.SwitcherOf(backend); err == nil {
			if clients, err := switcher.Clients(ctx); err != nil || len(clients) != 0 {
				t.Fatalf("the stream is listed as a client: %+v err=%v", clients, err)
			}
		}
		if err := backend.Close(ctx, pane); err != nil {
			t.Fatal(err)
		}
		select {
		case <-stream.Done():
			if err := stream.Err(); err != nil {
				t.Fatalf("a closed pane ended the stream with %v", err)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("the stream outlived its pane")
		}
	})

	t.Run("a pane cannot spawn in a session that does not exist", func(t *testing.T) {
		backend := open(t)
		if _, err := backend.Spawn(ctx, mux.SpawnSpec{Session: "$999999", Command: long}); err == nil {
			t.Fatal("spawned into a missing session")
		}
		if topology, _ := backend.Snapshot(ctx); len(topology.Sessions) != 0 {
			t.Fatalf("a failed spawn made sessions: %+v", topology.Sessions)
		}
	})
}

// outputs gathers a terminal stream's output for a case to wait on.
type outputs struct {
	mu   sync.Mutex
	seen []mux.TerminalOutput
}

func (o *outputs) add(output mux.TerminalOutput) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.seen = append(o.seen, output)
}

// waitFor waits until an output from index from on satisfies match, and
// returns where the next wait starts.
func (o *outputs) waitFor(t *testing.T, from int, what string, match func(mux.TerminalOutput) bool) int {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		o.mu.Lock()
		for index := from; index < len(o.seen); index++ {
			if match(o.seen[index]) {
				o.mu.Unlock()
				return index + 1
			}
		}
		o.mu.Unlock()
	}
	t.Fatalf("no %s", what)
	return 0
}

func sessionsOf(t *testing.T, backend mux.Backend) mux.Sessions {
	t.Helper()
	sessions, err := mux.SessionsOf(backend)
	if err != nil {
		t.Skipf("creating sessions: %v", err)
	}
	return sessions
}

// find is the session with id as the backend now reports it.
func find(t *testing.T, backend mux.Backend, id mux.SessionID) mux.Session {
	t.Helper()
	topology, err := backend.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, session := range topology.Sessions {
		if session.ID == id {
			return session
		}
	}
	t.Fatalf("session %s is not listed: %+v", id, topology.Sessions)
	return mux.Session{}
}

// sameDir compares directories as the filesystem resolves them: a
// multiplexer may report a temporary directory through its symlinks.
func sameDir(got, want string) bool {
	resolve := func(path string) string {
		if resolved, err := filepath.EvalSymlinks(path); err == nil {
			return resolved
		}
		return path
	}
	return got != "" && resolve(got) == resolve(want)
}
