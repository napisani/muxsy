package daemon

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/kinds"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/mux/muxtest"
	"github.com/napisani/muxsy/internal/store"
)

func TestARestartRefusesMissingLocalProvenance(t *testing.T) {
	s := &Server{}
	_, err := s.restartAgent(t.Context(), api.RestartParams{Run: "a1"})
	var refused *api.Error
	if !errors.As(err, &refused) || refused.Code != api.CodeForbidden {
		t.Fatalf("restart without peer provenance: %v", err)
	}
}

func TestARetiredPanesDeadRootCannotAdmitAnOldReport(t *testing.T) {
	old := exec.Command("true")
	if err := old.Run(); err != nil {
		t.Fatal(err)
	}
	pid := old.Process.Pid
	backend := muxtest.New()
	backend.Processes = map[mux.PaneID]int{"%1": pid}
	tracker := agents.NewTracker(kinds.All(), nil, 0, time.Now)
	s := New(Deps{Backend: backend, Agents: tracker, Logger: slog.New(slog.DiscardHandler)})
	oldReport := agents.Event{Agent: "pi", Pane: "%1", Session: "same", PID: pid, Event: "session_shutdown"}
	ready := tracker.Reserve()
	tracker.Spawned(ready, "pi", "%1")
	if s.applyAgentReport(t.Context(), oldReport, []int{pid}) {
		t.Fatal("a report admitted from a dead root changed the new run")
	}
	if got, found := tracker.Get(ready); !found || got.State != agents.Unknown || got.Session != "" || got.PID != 0 {
		t.Fatalf("replacement was changed by an old report: %+v", got)
	}
}

func TestARetiredRunsReportCannotEndItsReplacementsTurn(t *testing.T) {
	pid := os.Getpid()
	backend := muxtest.New()
	backend.Processes = map[mux.PaneID]int{"%1": pid}
	tracker := agents.NewTracker(kinds.All(), nil, 0, time.Now)
	s := New(Deps{Backend: backend, Agents: tracker, Logger: slog.New(slog.DiscardHandler)})
	old := tracker.Reserve()
	tracker.Spawned(old, "claude", "%1")
	tracker.Retire(old)
	current := tracker.Reserve()
	tracker.Spawned(current, "claude", "%1")
	event := agents.Event{Pane: "%1", Agent: "claude", Run: current, Session: "same", Turn: "p1", Event: "UserPromptSubmit", PID: pid}
	s.applyAgentReport(t.Context(), event, []int{pid})
	tracker.Changes()
	event.Event, event.Run = "Stop", old
	changed := s.applyAgentReport(t.Context(), event, []int{pid})
	agent, ok := tracker.Get(current)
	if !ok || changed || agent.State != agents.Working || agent.Settles != 0 || len(agent.Ended) != 0 || len(tracker.Agents()) != 1 || len(tracker.Changes()) != 0 {
		t.Fatalf("retired report changed the turn or emitted an automation event: %+v", agent)
	}
	answer, err := s.waiter().outcome(store.Wait{Agent: current, Turn: "p1"})
	if err != nil || answer.Result != "" {
		t.Fatalf("retired report answered the replacement's wait: %+v, %v", answer, err)
	}
	event.Run = current
	if !s.applyAgentReport(t.Context(), event, []int{pid}) {
		t.Fatal("the current run could not finish")
	}
}

func TestOnlyTheExpectedReplacementConfirmsARestart(t *testing.T) {
	for _, tc := range []struct {
		name    string
		kind    agents.Kind
		session string
		oldRun  bool
		want    bool
	}{
		{"replacement", "pi", "thread", false, true},
		{"old run reporting the same conversation", "pi", "thread", true, false},
		{"different conversation", "pi", "other", false, false},
		{"different program", "claude", "thread", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tracker := agents.NewTracker(kinds.All(), nil, 0, time.Now)
			id := tracker.Reserve()
			tracker.Spawned(id, tc.kind, "%1")
			tracker.Observe(agents.Event{Agent: tc.kind, Pane: "%1", Session: tc.session, Event: "session_start"})
			expected := id
			if tc.oldRun {
				expected = tracker.Reserve()
			}
			s := New(Deps{Backend: muxtest.New(), Agents: tracker, Logger: slog.New(slog.DiscardHandler)})
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			err := s.waitForRestart(ctx, expected, agents.Agent{Kind: "pi", Pane: "%1", Session: "thread"})
			if (err == nil) != tc.want {
				t.Fatalf("confirmation: %v, want success=%t", err, tc.want)
			}
		})
	}
}

func TestPaneInputLocksDoNotBlockAnotherPane(t *testing.T) {
	var locks paneLocks
	unlock := locks.lock("%1")
	defer unlock()
	done := make(chan struct{})
	go func() {
		release := locks.lock("%2")
		release()
		close(done)
	}()
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("an input waited for an unrelated pane")
	}
}
