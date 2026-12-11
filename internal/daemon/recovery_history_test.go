package daemon

import (
	"errors"
	"log/slog"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/delivery"
	"github.com/napisani/muxsy/internal/agents/kinds"
	"github.com/napisani/muxsy/internal/automations"
	"github.com/napisani/muxsy/internal/mux/muxtest"
	"github.com/napisani/muxsy/internal/store/sqlite"
	"pgregory.net/rapid"
)

func TestAnInterruptedAutomationNeverRetypesOrConfirmsItsUncertainSend(outer *testing.T) {
	rapid.Check(outer, func(t *rapid.T) {
		ctx := t.Context()
		file := filepath.Join(outer.TempDir(), "muxsy.db")
		logger := slog.New(slog.DiscardHandler)
		programs := kinds.All()
		backend := muxtest.New()
		backend.SetScreen("%1", "────\n❯ \n────\n", 2, 1)
		var db *sqlite.DB
		var s *Server
		var book *StoreBook
		open := func() {
			var err error
			db, err = sqlite.Open(ctx, file)
			if err != nil {
				t.Fatal(err)
			}
			snapshot, err := db.Agents().Load(ctx)
			if err != nil {
				t.Fatal(err)
			}
			tracker := agents.NewTracker(programs, snapshot.Agents, snapshot.Next, time.Now)
			book, err = NewStoreBook(ctx, db.Deliveries(), tracker)
			if err != nil {
				t.Fatal(err)
			}
			d := delivery.New(book, backend, tracker, programs, logger)
			if err := d.Restore(); err != nil {
				t.Fatal(err)
			}
			s = New(Deps{Self: "box", Logger: logger, Backend: backend, Deliverer: d, Agents: tracker, WaitStore: db.Waits(), AutomationStore: db.Automations(), AutomationConfig: func() []automations.Automation {
				return []automations.Automation{{Name: "review", Host: "box", Source: automations.Config, Cap: 10, Schedule: &automations.Schedule{Every: time.Hour}}}
			}})
			s.ConfigureAutomations()
		}
		closeHost := func() {
			s.deps.Deliverer.Close()
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
		}
		open()
		defer closeHost()
		report := func(event, turn string) {
			s.deps.Agents.Observe(agents.Event{Agent: "claude", Session: "same", Pane: "%1", Event: event, Turn: turn, Detail: "startup"})
		}
		report("SessionStart", "")
		_, run, err := s.beginOccurrence(automations.Occurrence{Automation: "review"})
		if err != nil || !run.Acted {
			t.Fatalf("first run: %+v %v", run, err)
		}
		now := time.Now()
		if err := book.Update(func(l *delivery.Ledger) error {
			l.Next = 1
			l.Sends["m1"] = delivery.Send{ID: "m1", Agent: "a1", Kind: "claude", Pane: "%1", State: delivery.Submitting, Cause: "review", Text: "only once", Created: now, Updated: now}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if err := s.automations.engine.Sent("review", run.ID, "m1"); err != nil {
			t.Fatal(err)
		}
		waiting, err := s.wait(ctx, api.WaitParams{Send: "m1"})
		if err != nil || waiting.Result != api.WaitPending {
			t.Fatalf("initial wait: %+v %v", waiting, err)
		}
		if rapid.Bool().Draw(t, "paste landed") {
			if err := backend.Paste(ctx, "%1", []byte("only once")); err != nil {
				t.Fatal(err)
			}
		}
		before := slices.Clone(backend.Log())
		restart := func() { closeHost(); open() }
		restart()
		resume := func() {
			if _, err := s.wait(ctx, api.WaitParams{WaitID: waiting.WaitID}); !errors.Is(err, api.ErrIndeterminate) {
				t.Fatalf("resumed wait: %v", err)
			}
		}
		for _, step := range rapid.SliceOfN(rapid.SampledFrom([]string{"restart", "turn", "resume", "wake"}), 1, 10).Draw(t, "recovery") {
			switch step {
			case "restart":
				restart()
			case "turn":
				report("UserPromptSubmit", "other")
				report("Stop", "other")
			case "resume":
				resume()
			case "wake":
				s.deps.Deliverer.Wake()
			}
		}
		resume()
		s.deps.Deliverer.Wake()
		s.deps.Deliverer.Close()
		saved, err := db.Automations().Load(ctx)
		if err != nil {
			t.Fatal(err)
		}
		runs := saved.States["config/review"].Runs
		ledger, err := db.Deliveries().Load(ctx)
		if err != nil {
			t.Fatal(err)
		}
		wait, found, err := db.Waits().Get(ctx, waiting.WaitID)
		if err != nil || !found || wait.Answer == nil || wait.Answer.Code != api.CodeIndeterminate {
			t.Fatalf("persisted wait: %+v, %v", wait, err)
		}
		if len(ledger.Sends) != 1 || ledger.Sends["m1"].State != delivery.Indeterminate || !slices.Equal(before, backend.Log()) {
			t.Fatalf("sends=%+v, pane operations before=%v after=%v", ledger.Sends, before, backend.Log())
		}
		if len(runs) != 1 || runs[0].ID != run.ID || runs[0].Outcome != automations.Interrupted {
			t.Fatalf("recovered automation runs: %+v", runs)
		}
	})
}
