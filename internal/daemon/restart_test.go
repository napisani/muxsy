package daemon

import (
	"context"
	"errors"
	"log/slog"
	"os/exec"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/kinds"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/mux/muxtest"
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
