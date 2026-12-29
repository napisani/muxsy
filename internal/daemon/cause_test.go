package daemon

import (
	"log/slog"
	"testing"
	"time"

	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/delivery"
	"github.com/napisani/muxsy/internal/agents/kinds"
	"github.com/napisani/muxsy/internal/mux/muxtest"
	"github.com/napisani/muxsy/internal/store/sqlite"
)

// A turn that ended before the daemon looked keeps its automation, though a
// person has already started the next: taken for the person's, it would
// trigger the automation that caused it.
func TestATurnsCauseIsNotTheNextTurns(t *testing.T) {
	db, err := sqlite.Open(t.Context(), t.TempDir()+"/muxsy.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	programs, logger := kinds.All(), slog.New(slog.DiscardHandler)
	tracker := agents.NewTracker(programs, nil, 0, time.Now)
	book, err := NewStoreBook(t.Context(), db.Deliveries(), tracker)
	if err != nil {
		t.Fatal(err)
	}
	report := func(event, turn string) {
		tracker.Observe(agents.Event{Agent: "claude", Session: "same", Pane: "%1", Event: event, Turn: turn, Detail: "startup"})
	}
	report("SessionStart", "")
	agent, _ := tracker.OnPane("%1")
	now := time.Now()
	if err := book.Update(func(l *delivery.Ledger) error {
		l.Next = 1
		l.Sends["m1"] = delivery.Send{
			ID: "m1", Agent: agent.ID, Kind: "claude", Pane: "%1", State: delivery.Submitted, Cause: "again", Text: "go",
			Settles: agent.Settles, Starts: agent.Starts, Created: now, Updated: now,
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	tracker.Changes()
	report("UserPromptSubmit", "p1")
	report("Stop", "p1")
	report("UserPromptSubmit", "p2")
	s := &Server{deps: Deps{Deliverer: delivery.New(book, muxtest.New(), tracker, programs, logger)}}
	changes := tracker.Changes()
	if len(changes) != 1 || changes[0].Kind != agents.SettledChange {
		t.Fatalf("changes=%+v", changes)
	}
	if cause := s.causeOf(changes[0]); cause != "again" {
		t.Fatalf("the automation's turn is laid to %q", cause)
	}
}
