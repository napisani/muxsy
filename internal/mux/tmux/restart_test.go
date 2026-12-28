package tmux

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/napisani/muxsy/internal/command"
	"github.com/napisani/muxsy/internal/mux"
)

func restartTestPane(t *testing.T, argv []string) (*Backend, mux.PaneID, int, mux.View) {
	t.Helper()
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux is not installed")
	}
	socket := fmt.Sprintf("muxsy-restart-%d", os.Getpid())
	scratchServer(t, socket)
	backend := New(socketRunner{socket: socket})
	ctx := t.Context()
	_, _, err := backend.CreateSession(ctx, mux.SessionSpec{Name: "guard", Command: argv})
	if err != nil {
		t.Fatal(err)
	}
	topology, err := backend.Snapshot(ctx)
	if err != nil || len(topology.Sessions) == 0 {
		t.Fatalf("no session: %+v (%v)", topology, err)
	}
	pane := topology.Sessions[0].Windows[0].Panes[0].ID
	pid, err := backend.Process(ctx, pane)
	if err != nil {
		t.Fatal(err)
	}
	seen := viewOnce(t, backend, pane, func(view mux.View) bool { return strings.Contains(view.Screen, "ready") })
	return backend, pane, pid, seen
}

func TestRestartDoesNotQuitAChangedScreenOrProcess(t *testing.T) {
	gate := filepath.Join(t.TempDir(), "repaint")
	backend, pane, pid, seen := restartTestPane(t, []string{"sh", "-c", `printf 'same\n\nsame\nready'; while [ ! -e "$1" ]; do sleep .02; done; printf '\033[2;1Hchanged\033[3;1Halso changed\033[4;6H'; exec cat`, "paint", gate})
	ctx := t.Context()
	if err := os.WriteFile(gate, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	repainted := viewOnce(t, backend, pane, func(view mux.View) bool { return strings.Contains(view.Screen, "also changed") })
	if seen.X != repainted.X || seen.Y != repainted.Y {
		t.Fatalf("the cursor moved during the test: (%d,%d) → (%d,%d)", seen.X, seen.Y, repainted.X, repainted.Y)
	}
	if _, err := backend.run(ctx, "set-option", "-s", "buffer-limit", "1", ";", "set-buffer", "keep clipboard"); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name string
		pid  int
		seen mux.View
	}{
		{"changed blank and duplicate rows", pid, seen},
		{"changed process", pid + 1, repainted},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := backend.RestartPane(ctx, mux.PaneRestart{Pane: pane, PID: test.pid, Seen: test.seen, Quit: []string{"C-c"}}, func() {
				t.Error("the old run was retired despite the changed pane")
			})
			if !errors.Is(err, errRestartPaneChanged) && !errors.Is(err, errFullGuardUnavailable) {
				t.Fatalf("restart error: %v", err)
			}
			if got, err := backend.Process(ctx, pane); err != nil || got != pid {
				t.Fatalf("the pane's process changed: %d (%v)", got, err)
			}
			if got, err := backend.run(ctx, "show-buffer"); err != nil || string(got) != "keep clipboard" {
				t.Fatalf("clipboard changed: %q (%v)", got, err)
			}
			if got, err := backend.run(ctx, "show-options", "-sv", "buffer-limit"); err != nil || strings.TrimSpace(string(got)) != "1" {
				t.Fatalf("buffer limit changed: %q (%v)", got, err)
			}
		})
	}
}

type exitingPane struct {
	polls int
	exit  string
}

func (p *exitingPane) Run(context.Context, string, ...string) ([]byte, error) {
	p.polls++
	if p.polls == 1 {
		return []byte(":0\n"), nil
	}
	return []byte(p.exit), nil
}

func TestRestartWaitsForTheExitingPID(t *testing.T) {
	for _, exit := range []string{"42:1", "43:1", ":1"} {
		t.Run(exit, func(t *testing.T) {
			pane := &exitingPane{exit: exit}
			err := New(pane).waitForPaneExit(t.Context(), "%1", 42)
			if pane.polls != 2 || (err == nil) != (exit == "42:1") {
				t.Fatalf("exit %s after %d polls: %v", exit, pane.polls, err)
			}
		})
	}
}

func TestRestartRejectsAnotherExitInTheSamePane(t *testing.T) {
	backend, pane, pid, seen := restartTestPane(t, []string{"sh", "-c", "printf 'ready'; read line"})
	ctx := t.Context()
	if err := backend.quitIfUnchanged(ctx, mux.PaneRestart{Pane: pane, PID: pid, Seen: seen, Quit: []string{"Enter"}}); err != nil {
		if errors.Is(err, errFullGuardUnavailable) {
			t.Skip("tmux has no full-screen guard")
		}
		t.Fatal(err)
	}
	if err := backend.waitForPaneExit(ctx, pane, pid); err != nil {
		t.Fatal(err)
	}
	if _, err := backend.run(ctx, "respawn-pane", "-t", string(pane), "sh", "-c", "printf 'ready'; read line"); err != nil {
		t.Fatal(err)
	}
	replacement := mustProcess(t, backend, pane)
	if _, err := backend.run(ctx, "send-keys", "-t", string(pane), "Enter"); err != nil {
		t.Fatal(err)
	}
	if err := backend.waitForPaneExit(ctx, pane, replacement); err != nil {
		t.Fatal(err)
	}
	if err := backend.waitForPaneExit(ctx, pane, pid); err == nil {
		t.Fatal("accepted another process's exit")
	}
}

func TestATimedOutRestartKeepsThePaneForALateExit(t *testing.T) {
	gate := filepath.Join(t.TempDir(), "exit")
	backend, pane, pid, seen := restartTestPane(t, []string{"sh", "-c", `printf 'ready'; read line; while [ ! -e "$1" ]; do sleep .02; done`, "wait", gate})
	ctx := t.Context()
	restart := mux.PaneRestart{Pane: pane, PID: pid, Seen: seen, Quit: []string{"Enter"}}
	_, err := backend.RestartPane(ctx, restart, func() { t.Error("retired a run that had not exited") })
	if errors.Is(err, errFullGuardUnavailable) {
		t.Skip("tmux has no full-screen guard")
	}
	if err == nil {
		t.Fatal("the restart returned success before the old process exited")
	}
	if err := os.WriteFile(gate, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := backend.waitForPaneExit(ctx, pane, pid); err != nil {
		t.Fatalf("the pane did not survive its old process's late exit: %v", err)
	}
}

type refuseDirectTmuxCommand struct {
	command.Runner
	verb, option string
}

func (r refuseDirectTmuxCommand) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	if len(args) >= 3 && args[1] == r.verb && args[2] == r.option {
		return nil, errors.New("the tmux command failed")
	}
	return r.Runner.Run(ctx, name, args...)
}

func TestCleanupWarningDoesNotTurnAReplacementIntoAFailure(t *testing.T) {
	backend, pane, pid, seen := restartTestPane(t, []string{"sh", "-c", `printf 'ready'; read line`})
	backend.runner = refuseDirectTmuxCommand{Runner: backend.runner, verb: "set-option", option: "-pu"}
	ctx := t.Context()
	restart := mux.PaneRestart{Pane: pane, PID: pid, Seen: seen, Quit: []string{"Enter"}, Next: mux.SpawnSpec{
		Dir: t.TempDir(), Command: []string{"sh", "-c", `printf 'replacement ready'; exec cat`},
	}}
	retired := false
	warning, err := backend.RestartPane(ctx, restart, func() { retired = true })
	if errors.Is(err, errFullGuardUnavailable) {
		t.Skip("tmux has no full-screen guard")
	}
	if err != nil || warning == "" || !retired {
		t.Fatalf("restart: warning=%q err=%v old run retired=%t", warning, err, retired)
	}
	viewOnce(t, backend, pane, func(view mux.View) bool { return strings.Contains(view.Screen, "replacement ready") })
}

func TestManagedRestartKeepsTheFailedReplacement(t *testing.T) {
	backend, pane, pid, seen := restartTestPane(t, []string{"sh", "-c", `printf 'ready'; read line`})
	ctx := t.Context()
	restart := mux.PaneRestart{Pane: pane, PID: pid, Seen: seen, Quit: []string{"Enter"}, Next: mux.SpawnSpec{
		Dir: t.TempDir(), Env: map[string]string{mux.AgentEnv: "a12"}, Command: []string{"sh", "-c", "echo resume-failed; exit 17"},
	}}
	_, err := backend.RestartPane(ctx, restart, func() {})
	if errors.Is(err, errFullGuardUnavailable) {
		t.Skip("tmux has no full-screen guard")
	}
	if err != nil {
		t.Fatal(err)
	}
	expectFailedPane(t, backend, pane, 17)
	topology, err := backend.Snapshot(ctx)
	if err != nil || len(topology.Sessions) != 1 {
		t.Fatalf("lost replacement: %+v %v", topology, err)
	}
	target := mux.FailedPane{Session: topology.Sessions[0].ID, Pane: pane, Run: "a12", Last: true}
	if err := backend.RecoverPane(ctx, target, mux.SpawnSpec{Dir: t.TempDir(), Command: []string{"cat"}}); err != nil {
		t.Fatal(err)
	}
}

func TestARespawnFailureLeavesTheExitedPaneIntact(t *testing.T) {
	backend, pane, pid, seen := restartTestPane(t, []string{"sh", "-c", `printf 'ready'; read line`})
	backend.runner = refuseDirectTmuxCommand{Runner: backend.runner, verb: "respawn-pane", option: "-t"}
	ctx := t.Context()
	restart := mux.PaneRestart{Pane: pane, PID: pid, Seen: seen, Quit: []string{"Enter"}, Next: mux.SpawnSpec{
		Dir: t.TempDir(), Command: []string{"cat"},
	}}
	retired := false
	_, err := backend.RestartPane(ctx, restart, func() { retired = true })
	if errors.Is(err, errFullGuardUnavailable) {
		t.Skip("tmux has no full-screen guard")
	}
	if err == nil || !retired {
		t.Fatalf("restart err=%v old run retired=%t", err, retired)
	}
	if err := backend.waitForPaneExit(ctx, pane, pid); err != nil {
		t.Fatalf("the original dead pane was not kept: %v", err)
	}
}
