package tmux

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/napisani/muxsy/internal/command"
	"github.com/napisani/muxsy/internal/mux"
)

func TestRecoveryKeepsEnvironmentOutOfDiagnostics(t *testing.T) {
	const secret = "private-retry-value"
	var log bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&log, &slog.HandlerOptions{Level: slog.LevelDebug}))
	runner := &scriptRunner{}
	b := New(command.Logged(runner, logger, "local"))
	target := mux.FailedPane{Session: "$1", Pane: "%1", Run: "a1"}
	next := mux.SpawnSpec{Dir: "/tmp", Command: []string{"cat"}, Env: map[string]string{"KEY": secret, mux.AgentEnv: "a2"}}
	err := b.RecoverPane(t.Context(), target, next)
	if strings.Contains(log.String(), secret) || strings.Contains(fmt.Sprint(err), secret) {
		t.Fatal("recovery exposed an environment value")
	}
	if len(runner.inputs) != 1 || !strings.Contains(runner.inputs[0], "KEY="+secret) {
		t.Fatal("missing retry environment on stdin")
	}
}

type interruptLaunch struct {
	socketRunner
	cancel context.CancelFunc
	after  bool
}

func (r interruptLaunch) RunInput(ctx context.Context, input []byte, name string, args ...string) ([]byte, error) {
	if r.after {
		if _, err := r.socketRunner.RunInput(ctx, input, name, args...); err != nil {
			return nil, err
		}
	}
	r.cancel()
	return nil, context.Canceled
}

func TestCancelledReplacementReconcilesThePane(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux unavailable")
	}
	for _, after := range []bool{false, true} {
		t.Run(fmt.Sprintf("started=%t", after), func(t *testing.T) {
			socket := fmt.Sprintf("muxsy-cancel-%d-%t", os.Getpid(), after)
			scratchServer(t, socket)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			b := New(interruptLaunch{socketRunner{socket: socket}, cancel, after})
			id, _, err := b.CreateSession(ctx, mux.SessionSpec{Name: "anchor"})
			if err != nil {
				t.Fatal(err)
			}
			pane, err := b.Spawn(ctx, mux.SpawnSpec{Session: id, Command: []string{"cat"}, Env: map[string]string{mux.AgentEnv: "a7"}})
			if after {
				if err != nil || pane == "" {
					t.Fatalf("lost a confirmed launch: %s %v", pane, err)
				}
				if pid := mustProcess(t, b, pane); pid <= 0 {
					t.Fatalf("invalid replacement PID: %d", pid)
				}
				return
			}
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("expected cancellation, got %v", err)
			}
			out, err := b.run(t.Context(), "list-panes", "-s", "-t", string(id), "-F", "#{pane_id}")
			if err != nil || len(strings.Fields(string(out))) != 1 {
				t.Fatalf("leaked placeholder: %s %v", out, err)
			}
		})
	}
}

func TestFailedAgentSurvivesInEveryPaneShape(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux unavailable")
	}
	socket := fmt.Sprintf("muxsy-recovery-%d", os.Getpid())
	scratchServer(t, socket)
	b := New(socketRunner{socket: socket})
	ctx := t.Context()
	env := map[string]string{"MUXSY_AGENT": "a5"}
	fail := []string{"sh", "-c", "printf 'startup failed\\n' >&2; exit 17"}
	id, _, err := b.CreateSession(ctx, mux.SessionSpec{Name: "broken", Command: fail, Env: env})
	if err != nil {
		t.Fatal(err)
	}
	panes, err := b.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	first, ok := panes.FirstPane(id)
	if !ok {
		t.Fatal("failed first pane disappeared")
	}
	second, err := b.Spawn(ctx, mux.SpawnSpec{Session: id, Command: fail, Env: env})
	if err != nil {
		t.Fatal(err)
	}
	third, err := b.SplitPane(ctx, second, mux.SplitSpec{Command: fail, Env: env})
	if err != nil {
		t.Fatal(err)
	}
	for _, pane := range []mux.PaneID{first, second, third} {
		expectFailedPane(t, b, pane, 17)
	}
	if _, screen, err := b.Preview(ctx, id, "", ""); err != nil || !strings.Contains(screen, "startup failed") {
		t.Fatalf("lost diagnostic %q: %v", screen, err)
	}
	if shown, screen, err := b.Preview(ctx, id, "", second); err != nil || shown != second || !strings.Contains(screen, "startup failed") {
		t.Fatalf("preview of the inactive pane %s: %s %q %v", second, shown, screen, err)
	}
	target := mux.FailedPane{Session: id, Pane: third, Run: "a5"}
	if err := b.DismissPane(ctx, target); err != nil {
		t.Fatal(err)
	}
	target.Pane = second
	if _, err := b.run(ctx, "respawn-pane", "-t", string(second), "sh", "-c", "exit 23"); err != nil {
		t.Fatal(err)
	}
	expectFailedPane(t, b, second, 23)
	if err := b.DismissPane(ctx, target); !errors.Is(err, errPaneReplaced) {
		t.Fatalf("dismissed a later occupant: %v", err)
	}
	target.Pane = first
	arg := "sp ace; $FOO 'quoted' ;"
	next := mux.SpawnSpec{Dir: t.TempDir(), Env: map[string]string{mux.AgentEnv: "a6", "MARK": arg}, Command: []string{"sh", "-c", `printf '%s:%s' "$MARK" "$1"; exec cat`, "probe", arg}}
	if err := b.RecoverPane(ctx, target, next); err != nil {
		t.Fatal(err)
	}
	viewOnce(t, b, first, func(v mux.View) bool { return strings.Contains(v.Screen, arg+":"+arg) })
	if err := b.DismissPane(ctx, target); !errors.Is(err, errPaneReplaced) {
		t.Fatalf("closed a live replacement: %v", err)
	}
}

func TestOnlyFailedManagedPanesStayOpen(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux unavailable")
	}
	socket := fmt.Sprintf("muxsy-exit-%d", os.Getpid())
	scratchServer(t, socket)
	b := New(socketRunner{socket: socket})
	ctx := t.Context()
	id, _, err := b.CreateSession(ctx, mux.SessionSpec{Name: "anchor", Command: []string{"cat"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, spec := range []mux.SpawnSpec{
		{
			Session: id,
			Command: []string{"sh", "-c", "exit 0"},
			Env:     map[string]string{mux.AgentEnv: "a1"},
		},
		{Session: id, Command: []string{"sh", "-c", "exit 1"}},
	} {
		if _, err := b.Spawn(ctx, spec); err != nil {
			t.Fatal(err)
		}
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		got, err := b.run(ctx, "list-panes", "-s", "-t", string(id), "-F", "#{pane_dead}:#{remain-on-exit}")
		if err == nil && strings.TrimSpace(string(got)) == "0:off" {
			return
		}
		if err != nil || time.Now().After(deadline) {
			t.Fatalf("remaining panes: %q: %v", got, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func expectFailedPane(t *testing.T, b *Backend, pane mux.PaneID, status int) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	want := fmt.Sprintf("1:%d:off", status)
	for {
		out, err := b.run(t.Context(), "display-message", "-pt", string(pane), "#{pane_dead}:#{pane_dead_status}:#{detach-on-destroy}")
		if err == nil && strings.TrimSpace(string(out)) == want {
			return
		}
		if err != nil || time.Now().After(deadline) {
			t.Fatalf("pane %s status %q, want %s: %v", pane, out, want, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func mustProcess(t *testing.T, b *Backend, id mux.PaneID) int {
	t.Helper()
	pid, err := b.Process(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return pid
}
