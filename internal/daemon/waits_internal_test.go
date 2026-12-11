package daemon

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/delivery"
	"github.com/napisani/muxsy/internal/store"
	"github.com/napisani/muxsy/internal/store/sqlite/sqlitetest"
)

type sendsByID map[string]delivery.Send

func (s sendsByID) Get(id string) (delivery.Send, bool) { send, ok := s[id]; return send, ok }

type agentsByID map[string]agents.Agent

func (a agentsByID) Get(id string) (agents.Agent, bool) { agent, ok := a[id]; return agent, ok }

// decisions is a store whose Decide can fail, or find another call's
// answer already decided.
type decisions struct {
	store.Waits
	fail   error
	before *store.Answer
}

func (d *decisions) Decide(ctx context.Context, id string, answer store.Answer) (store.Answer, error) {
	if d.fail != nil {
		return store.Answer{}, d.fail
	}
	if d.before != nil {
		if _, err := d.Waits.Decide(ctx, id, *d.before); err != nil {
			return store.Answer{}, err
		}
	}
	return d.Waits.Decide(ctx, id, answer)
}

// testWaiter is a waiter over sends, agents and store, on a clock the test
// moves; it never holds a resumed call.
func testWaiter(sends sendsByID, agentList agentsByID, waits store.Waits, clock *time.Time) waiter {
	return waiter{
		store: waits, sends: sends, agents: agentList,
		agentID: func(address string) (string, error) { return address, nil },
		logger:  slog.New(slog.NewTextHandler(io.Discard, nil)),
		now:     func() time.Time { return *clock },
		poll:    time.Millisecond,
	}
}

func timeout(n float64) *float64 { return &n }

func TestANewWaitAnswersWithItsIDAndTimesOutAtItsDeadline(t *testing.T) {
	clock := time.UnixMilli(1_800_000_000_000)
	sends := sendsByID{"m1": {ID: "m1", Agent: "a1", State: delivery.Held, Reason: "a draft is in the composer"}}
	w := testWaiter(sends, agentsByID{"a1": {ID: "a1", State: agents.Working}}, sqlitetest.Open(t).Waits(), &clock)
	ctx := context.Background()
	first, err := w.wait(ctx, api.WaitParams{Send: "m1", TimeoutSeconds: timeout(60)})
	if err != nil || first.Result != api.WaitPending || first.WaitID == "" || first.State != "held" {
		t.Fatalf("first=%+v err=%v", first, err)
	}
	clock = clock.Add(60*time.Second - time.Nanosecond)
	if early, err := w.wait(ctx, api.WaitParams{WaitID: first.WaitID}); err != nil || early.Result != api.WaitPending {
		t.Fatalf("just before the deadline: %+v err=%v", early, err)
	}
	clock = clock.Add(time.Nanosecond)
	late, err := w.wait(ctx, api.WaitParams{WaitID: first.WaitID})
	if err != nil || late.Result != api.WaitTimedOut || late.WaitID != first.WaitID {
		t.Fatalf("past its deadline: %+v err=%v", late, err)
	}
}

func TestATurnWaitIsReachedOnceTheAgentEndsThatTurn(t *testing.T) {
	clock := time.Now()
	agentList := agentsByID{"a1": {ID: "a1", State: agents.Working}}
	w := testWaiter(sendsByID{}, agentList, sqlitetest.Open(t).Waits(), &clock)
	ctx := context.Background()
	started, err := w.wait(ctx, api.WaitParams{Agent: "a1", Turn: "t1"})
	if err != nil || started.Result != api.WaitPending {
		t.Fatalf("started=%+v err=%v", started, err)
	}
	agentList["a1"] = agents.Agent{ID: "a1", State: agents.Settled, Ended: []string{"t1"}}
	if reached, err := w.wait(ctx, api.WaitParams{WaitID: started.WaitID}); err != nil || reached.Result != api.WaitReached {
		t.Fatalf("reached=%+v err=%v", reached, err)
	}
}

// Two calls on one wait can each decide it; both answer with the first
// decision, so asking again never changes the answer.
func TestTheFirstAnswerDecidedStands(t *testing.T) {
	clock := time.Now()
	agentList := agentsByID{"a1": {ID: "a1", State: agents.Working}}
	waits := &decisions{Waits: sqlitetest.Open(t).Waits()}
	w := testWaiter(sendsByID{}, agentList, waits, &clock)
	ctx := context.Background()
	started, _ := w.wait(ctx, api.WaitParams{Agent: "a1", Turn: "t1"})
	// This call sees the agent gone; another decided the turn reached first.
	delete(agentList, "a1")
	waits.before = &store.Answer{Result: api.WaitReached, Agent: "a1", State: string(agents.Settled), At: clock}
	if got, err := w.wait(ctx, api.WaitParams{WaitID: started.WaitID}); err != nil || got.Result != api.WaitReached {
		t.Fatalf("got=%+v err=%v, want the first decision", got, err)
	}
	waits.before = nil
	if again, err := w.wait(ctx, api.WaitParams{WaitID: started.WaitID}); err != nil || again.Result != api.WaitReached {
		t.Fatalf("again=%+v err=%v", again, err)
	}
}

// An answer the store could not keep is not given: the wait answers pending,
// and the next call decides it again.
func TestAnAnswerThatCannotBeSavedIsAskedForAgain(t *testing.T) {
	clock := time.Now()
	agentList := agentsByID{"a1": {ID: "a1", State: agents.Working}}
	waits := &decisions{Waits: sqlitetest.Open(t).Waits()}
	w := testWaiter(sendsByID{}, agentList, waits, &clock)
	ctx := context.Background()
	started, _ := w.wait(ctx, api.WaitParams{Agent: "a1", Turn: "t1"})
	agentList["a1"] = agents.Agent{ID: "a1", State: agents.Settled, Ended: []string{"t1"}}
	waits.fail = errors.New("disk full")
	if unsaved, err := w.wait(ctx, api.WaitParams{WaitID: started.WaitID}); err != nil || unsaved.Result != api.WaitPending || unsaved.WaitID != started.WaitID {
		t.Fatalf("unsaved=%+v err=%v", unsaved, err)
	}
	waits.fail = nil
	if saved, err := w.wait(ctx, api.WaitParams{WaitID: started.WaitID}); err != nil || saved.Result != api.WaitReached {
		t.Fatalf("saved=%+v err=%v", saved, err)
	}
	if record, _, _ := waits.Get(ctx, started.WaitID); record.Answer == nil || record.Answer.Result != api.WaitReached {
		t.Fatalf("record=%+v", record)
	}
}

// An agent muxsy starts can report coming up ready after its first prompt
// was typed; that rest is not the end of the prompt's turn.
func TestAComingUpReadyAfterTheSendIsNotItsTurnEnding(t *testing.T) {
	clock := time.Now()
	sends := sendsByID{"m1": {ID: "m1", Agent: "a1", State: delivery.Submitted}}
	ready := agents.Agent{ID: "a1", State: agents.Unknown}
	ready.Ready()
	ready.Start("t1")
	ready.Set(agents.AwaitingApproval, "")
	w := testWaiter(sends, agentsByID{"a1": ready}, sqlitetest.Open(t).Waits(), &clock)
	if got, err := w.wait(context.Background(), api.WaitParams{Send: "m1", TimeoutSeconds: timeout(0)}); err != nil || got.Result != api.WaitNeedsInput {
		t.Fatalf("got=%+v err=%v, want needs_input", got, err)
	}
}

func TestAWaitOnAnIndeterminateSendFailsTheSameWayEveryTime(t *testing.T) {
	clock := time.Now()
	sends := sendsByID{"m1": {ID: "m1", Agent: "a1", State: delivery.Queued}}
	w := testWaiter(sends, agentsByID{}, sqlitetest.Open(t).Waits(), &clock)
	ctx := context.Background()
	started, _ := w.wait(ctx, api.WaitParams{Send: "m1"})
	sends["m1"] = delivery.Send{ID: "m1", Agent: "a1", State: delivery.Indeterminate, Reason: "the daemon stopped mid-paste"}
	for range 2 {
		_, err := w.wait(ctx, api.WaitParams{WaitID: started.WaitID})
		if rpcErr, ok := errors.AsType[*api.Error](err); !ok || rpcErr.Code != api.CodeIndeterminate {
			t.Fatalf("err=%v", err)
		}
	}
}
