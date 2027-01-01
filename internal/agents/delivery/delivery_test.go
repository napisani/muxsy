package delivery

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/claude"
	"github.com/napisani/muxsy/internal/agents/codex"
	"github.com/napisani/muxsy/internal/agents/kinds"
	"github.com/napisani/muxsy/internal/agents/opencode"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/mux/muxtest"
)

// memoryBook keeps a Ledger in memory, as a store would on disk.
type memoryBook struct {
	mu     sync.Mutex
	ledger Ledger
	// failures is how many saves of a submitted send fail, as a full disk
	// would.
	failures int
}

func (b *memoryBook) Ledger() Ledger {
	b.mu.Lock()
	defer b.mu.Unlock()
	return Ledger{Sends: maps.Clone(b.ledger.Sends), Next: b.ledger.Next}
}

func (b *memoryBook) Update(change func(*Ledger) error) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	draft := Ledger{Sends: maps.Clone(b.ledger.Sends), Next: b.ledger.Next}
	if draft.Sends == nil {
		draft.Sends = make(map[string]Send)
	}
	if err := change(&draft); err != nil {
		return err
	}
	for id, send := range draft.Sends {
		if send.State == Submitted && b.ledger.Sends[id].State != Submitted && b.failures > 0 {
			b.failures--
			return errors.New("disk full")
		}
	}
	b.ledger = draft
	return nil
}

// fakeAgents knows agents by id; one that takes messages starts a turn for
// each Enter pressed in its pane.
type fakeAgents struct {
	mu      sync.Mutex
	known   map[string]agents.Agent
	backend *muxtest.Backend
	takes   bool
}

func (f *fakeAgents) Get(id string) (agents.Agent, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	agent, ok := f.known[id]
	if ok && f.takes {
		for _, operation := range f.backend.Log() {
			if operation == "submit "+string(agent.Pane) {
				agent.Starts++
			}
		}
	}
	return agent, ok
}

func (f *fakeAgents) set(agent agents.Agent) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.known[agent.ID] = agent
}

const idleClaude = "────\n❯ \n────\n"

type fixture struct {
	book    *memoryBook
	backend *muxtest.Backend
	agents  *fakeAgents
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	backend := muxtest.New()
	backend.SetScreen("%1", idleClaude, 2, 1)
	f := &fixture{book: &memoryBook{}, backend: backend}
	f.agents = &fakeAgents{known: map[string]agents.Agent{
		"a1": {ID: "a1", Kind: claude.Kind, Pane: "%1", State: agents.Settled},
	}, backend: backend, takes: true}
	return f
}

func (f *fixture) deliverer() *Deliverer {
	d := New(f.book, f.backend, f.agents, kinds.All(), slog.New(slog.DiscardHandler))
	d.confirmTimeout = 300 * time.Millisecond
	return d
}

// settled waits until send id reaches a final or held state.
func (f *fixture) settled(t *testing.T, id string, want State) Send {
	t.Helper()
	var send Send
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if send = f.book.Ledger().Sends[id]; send.State == want {
			return send
		}
	}
	t.Fatalf("send %s is %s (%s), want %s", id, send.State, send.Reason, want)
	return send
}

func (f *fixture) pastes() []string {
	var pasted []string
	for _, operation := range f.backend.Log() {
		if strings.HasPrefix(operation, "paste ") {
			pasted = append(pasted, operation)
		}
	}
	return pasted
}

func TestRecoveryRequiresADroppedFirstSendOfThisLaunch(t *testing.T) {
	f := newFixture(t)
	d := f.deliverer()
	defer d.Close()
	run := agents.Agent{Launch: "a1", Kind: claude.Kind, Pane: "%1", Plan: &agents.LaunchPlan{FirstSend: "m1"}}
	send := Send{ID: "m1", Agent: "a1", Pane: "%1", Kind: claude.Kind, Text: "exact\nfirst prompt", Cause: "job"}
	if _, ok := d.UnsentPrompt(run); ok {
		t.Fatal("absent send treated as unsent")
	}
	for _, state := range []State{Queued, Held, Submitting, Submitted, Indeterminate, Dropped} {
		send.State = state
		f.book.ledger.Sends = map[string]Send{"m1": send}
		got, ok := d.UnsentPrompt(run)
		if ok != (state == Dropped) || ok && got != send {
			t.Fatalf("%s: got=%+v ok=%t", state, got, ok)
		}
	}
	for _, other := range []agents.Agent{
		{
			Launch: "a2",
			Kind:   run.Kind,
			Pane:   run.Pane,
			Plan:   run.Plan,
		},
		{
			Launch: run.Launch,
			Kind:   run.Kind,
			Pane:   "%2",
			Plan:   run.Plan,
		},
		{
			Launch: run.Launch,
			Kind:   codex.Kind,
			Pane:   run.Pane,
			Plan:   run.Plan,
		},
	} {
		if _, ok := d.UnsentPrompt(other); ok {
			t.Fatal("offered another launch's send")
		}
	}
}

func TestRestartAndSendsCannotShareAPane(t *testing.T) {
	f := newFixture(t)
	d := f.deliverer()
	t.Cleanup(d.Close)
	agent, _ := f.agents.Get("a1")
	send := Send{Agent: agent.ID, Pane: agent.Pane, Kind: agent.Kind, Text: "hello"}
	if err := d.WhileIdle(agent, func() error {
		if _, err := d.Enqueue(send); err == nil {
			t.Error("a send was accepted during restart")
		}
		if err := d.WhileIdle(agent, func() error { t.Error("a second restart entered"); return nil }); err == nil {
			t.Error("a second restart was accepted")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := f.book.Update(func(ledger *Ledger) error {
		send.State = Held
		ledger.Sends = map[string]Send{"m1": send}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := d.WhileIdle(agent, func() error { t.Error("restart entered with a pending send"); return nil }); err == nil {
		t.Fatal("restart accepted a pending send")
	}
}

func TestASendToAnAgentAtRestIsPastedEnteredAndConfirmed(t *testing.T) {
	f := newFixture(t)
	d := f.deliverer()
	defer d.Close()
	send, err := d.Enqueue(Send{Agent: "a1", Pane: "%1", Kind: claude.Kind, Text: "hello\x1b[31m there"})
	if err != nil || send.ID != "m1" || send.State != Queued {
		t.Fatalf("send=%+v err=%v", send, err)
	}
	done := f.settled(t, send.ID, Submitted)
	if done.Starts != 0 {
		t.Fatalf("done=%+v", done)
	}
	if log := f.backend.Log(); len(log) != 2 || log[0] != "paste %1" || log[1] != "submit %1" {
		t.Fatalf("operations=%q", log)
	}
	if pasted := f.backend.Pasted["%1"]; len(pasted) != 1 || pasted[0] != "hello[31m there" {
		t.Fatalf("pasted=%q: control characters must not reach the pane", pasted)
	}
}

// An idle agent reports nothing after a daemon restart, so its restored
// state and screen must be enough to deliver.
func TestARestoredAgentAtRestTakesASend(t *testing.T) {
	f := newFixture(t)
	f.agents.set(agents.Agent{ID: "a1", Kind: claude.Kind, Pane: "%1", State: agents.Settled, Restored: true})
	d := f.deliverer()
	defer d.Close()
	send, _ := d.Enqueue(Send{Agent: "a1", Pane: "%1", Kind: claude.Kind, Text: "hi"})
	f.settled(t, send.ID, Submitted)
}

func TestASendIsHeldUntilTheAgentCanTakeIt(t *testing.T) {
	for name, set := range map[string]func(f *fixture){
		"busy": func(f *fixture) {
			f.agents.set(agents.Agent{ID: "a1", Kind: claude.Kind, Pane: "%1", State: agents.Working})
		},
		"question": func(f *fixture) {
			f.agents.set(agents.Agent{ID: "a1", Kind: claude.Kind, Pane: "%1", State: agents.AwaitingApproval})
		},
		"restored busy": func(f *fixture) {
			f.agents.set(agents.Agent{ID: "a1", Kind: claude.Kind, Pane: "%1", State: agents.Working, Restored: true})
		},
		"draft": func(f *fixture) { f.backend.SetScreen("%1", "────\n❯ half typed\n────\n", 12, 1) },
		"dialog": func(f *fixture) {
			f.backend.SetScreen("%1", " Do you want to proceed?\n ❯ 1. Yes\n Enter to confirm\n", 1, 1)
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			set(f)
			d := f.deliverer()
			defer d.Close()
			send, _ := d.Enqueue(Send{Agent: "a1", Pane: "%1", Kind: claude.Kind, Text: "hi"})
			held := f.settled(t, send.ID, Held)
			if held.Reason == "" || len(f.pastes()) != 0 {
				t.Fatalf("held=%+v pastes=%q", held, f.pastes())
			}
			f.agents.set(agents.Agent{ID: "a1", Kind: claude.Kind, Pane: "%1", State: agents.Settled})
			f.backend.SetScreen("%1", idleClaude, 2, 1)
			d.Wake()
			f.settled(t, send.ID, Submitted)
		})
	}
}

func TestASendReturnsToHeldIfDraftAppearsBeforePaste(t *testing.T) {
	f := newFixture(t)
	d := f.deliverer()
	t.Cleanup(d.Close)
	d.step = func(stage string, send Send) error {
		if stage == "submitting" {
			f.backend.SetScreen(send.Pane, "────\n❯ human draft\n────\n", 13, 1)
		}
		return nil
	}
	send, err := d.Enqueue(Send{Agent: "a1", Pane: "%1", Kind: claude.Kind, Text: "muxsy send"})
	if err != nil {
		t.Fatal(err)
	}
	d.Close()
	if log := f.backend.Log(); len(log) != 0 {
		t.Errorf("touched a pane with a draft: %v", log)
	}
	if saved, ok := d.Get(send.ID); !ok || saved.State != Held || saved.Reason != "a draft is in the composer" {
		t.Errorf("send = %+v, want held because of the draft", saved)
	}
}

// draftAfterLook starts a person's draft right after the n-th screen read.
type draftAfterLook struct {
	*muxtest.Backend
	n, looks int
}

func (b *draftAfterLook) View(ctx context.Context, pane mux.PaneID) (mux.View, error) {
	view, err := b.Backend.View(ctx, pane)
	if b.looks++; b.looks == b.n {
		b.Backend.SetScreen(pane, "────\n❯ human draft\n────\n", 13, 1)
	}
	return view, err
}

// A draft a person starts after the last screen check, before the paste,
// holds the send: the multiplexer pastes only onto the screen checked.
func TestAPasteIsHeldWhenADraftAppearsAfterTheLastCheck(t *testing.T) {
	f := newFixture(t)
	backend := &draftAfterLook{Backend: f.backend, n: 2}
	d := New(f.book, backend, f.agents, kinds.All(), slog.New(slog.DiscardHandler))
	d.confirmTimeout = 300 * time.Millisecond
	send, err := d.Enqueue(Send{Agent: "a1", Pane: "%1", Kind: claude.Kind, Text: "muxsy send"})
	if err != nil {
		t.Fatal(err)
	}
	d.Close()
	if len(f.pastes()) != 0 {
		t.Fatalf("pasted into the draft: %v", f.backend.Log())
	}
	if got, _ := d.Get(send.ID); got.State != Held {
		t.Fatalf("send=%+v, want held", got)
	}
}

func TestOpenCodeSendDoesNotLeaveItsConversation(t *testing.T) {
	for _, screenTarget := range []string{"new", "ses_other"} {
		t.Run(screenTarget, func(t *testing.T) {
			f := newFixture(t)
			f.agents.set(agents.Agent{ID: "a1", Kind: opencode.Kind, Pane: "%1", State: agents.Settled, Session: "ses_target"})
			f.backend.SetScreen("%1", openCodeScreen(screenTarget, ""), 5, 1)
			d := f.deliverer()
			defer d.Close()
			send, err := d.Enqueue(Send{Agent: "a1", Pane: "%1", Kind: opencode.Kind, Text: "for target only"})
			if err != nil {
				t.Fatal(err)
			}
			if held := f.settled(t, send.ID, Held); held.Reason != "the target conversation is not open" || len(f.backend.Log()) != 0 {
				t.Fatalf("send=%+v writes=%v", held, f.backend.Log())
			}
		})
	}
}

func TestOpenCodeSwitchAfterPasteDoesNotPressEnter(t *testing.T) {
	f := newFixture(t)
	f.agents.set(agents.Agent{ID: "a1", Kind: opencode.Kind, Pane: "%1", State: agents.Settled, Session: "ses_target"})
	f.backend.SetScreen("%1", openCodeScreen("ses_target", ""), 5, 1)
	d := f.deliverer()
	defer d.Close()
	d.step = func(stage string, send Send) error {
		if stage == "pasted" {
			f.backend.SetScreen(send.Pane, openCodeScreen("ses_other", "some other draft"), 10, 1)
		}
		return nil
	}
	send, err := d.Enqueue(Send{Agent: "a1", Pane: "%1", Kind: opencode.Kind, Text: "for target only"})
	if err != nil {
		t.Fatal(err)
	}
	f.settled(t, send.ID, Indeterminate)
	if log := f.backend.Log(); len(log) != 1 || !strings.HasPrefix(log[0], "paste ") {
		t.Fatalf("want paste only, wrote %v", log)
	}
}

func TestOpenCodeIsGivenTimeToDrawThePasteBeforeEnter(t *testing.T) {
	f := newFixture(t)
	f.agents.set(agents.Agent{ID: "a1", Kind: opencode.Kind, Pane: "%1", State: agents.Settled, Session: "ses_target"})
	f.backend.SetScreen("%1", openCodeScreen("ses_target", ""), 5, 1)
	d := f.deliverer()
	defer d.Close()
	d.step = func(stage string, send Send) error {
		if stage == "pasted" {
			f.backend.SetScreen(send.Pane, openCodeScreen("ses_target", ""), 5, 1)
			time.AfterFunc(400*time.Millisecond, func() {
				f.backend.SetScreen(send.Pane, openCodeScreen("ses_target", "drawn late"), 15, 1)
			})
		}
		return nil
	}
	send, err := d.Enqueue(Send{Agent: "a1", Pane: "%1", Kind: opencode.Kind, Text: "drawn late"})
	if err != nil {
		t.Fatal(err)
	}
	// The fake agent starts no turn on a guarded Enter, so the send ends in
	// doubt; what counts is that Enter was pressed.
	f.settled(t, send.ID, Indeterminate)
	if log := f.backend.Log(); !slices.Contains(log, "keys %1 Enter") {
		t.Fatalf("Enter never pressed: %v", log)
	}
}

func TestOpenCodeStillDrawnBusyAfterThePasteIsGivenTimeToRest(t *testing.T) {
	f := newFixture(t)
	f.agents.set(agents.Agent{ID: "a1", Kind: opencode.Kind, Pane: "%1", State: agents.Settled, Session: "ses_target"})
	f.backend.SetScreen("%1", openCodeScreen("ses_target", ""), 5, 1)
	d := f.deliverer()
	defer d.Close()
	d.step = func(stage string, send Send) error {
		if stage == "pasted" {
			f.backend.SetScreen(send.Pane, openCodeScreen("ses_target", "next")+"   ■■■ esc interrupt", 9, 1)
			time.AfterFunc(400*time.Millisecond, func() {
				f.backend.SetScreen(send.Pane, openCodeScreen("ses_target", "next"), 9, 1)
			})
		}
		return nil
	}
	send, err := d.Enqueue(Send{Agent: "a1", Pane: "%1", Kind: opencode.Kind, Text: "next"})
	if err != nil {
		t.Fatal(err)
	}
	f.settled(t, send.ID, Indeterminate)
	if log := f.backend.Log(); !slices.Contains(log, "keys %1 Enter") {
		t.Fatalf("Enter never pressed: %v", log)
	}
}

func openCodeScreen(target, draft string) string {
	return "  ┃\n  ┃  " + draft + "\n  ┃\n  ┃  Build · Test Model Test\n  ╹▀▀▀▀▀\n  muxsy:" + target + "  /tmp/example"
}

func TestSendsToOnePaneGoOneAtATimeInOrder(t *testing.T) {
	f := newFixture(t)
	d := f.deliverer()
	defer d.Close()
	first, _ := d.Enqueue(Send{Agent: "a1", Pane: "%1", Kind: claude.Kind, Text: "one"})
	second, _ := d.Enqueue(Send{Agent: "a1", Pane: "%1", Kind: claude.Kind, Text: "two"})
	f.settled(t, first.ID, Submitted)
	f.settled(t, second.ID, Submitted)
	if pasted := f.backend.Pasted["%1"]; len(pasted) != 2 || pasted[0] != "one" || pasted[1] != "two" {
		t.Fatalf("pasted=%q", pasted)
	}
	if log := f.backend.Log(); log[1] != "submit %1" || log[2] != "paste %1" {
		t.Fatalf("the second paste overtook the first Enter: %q", log)
	}
}

func TestASendNobodyConfirmsIsIndeterminateAndNotTypedAgain(t *testing.T) {
	f := newFixture(t)
	f.agents.takes = false
	d := f.deliverer()
	defer d.Close()
	send, _ := d.Enqueue(Send{Agent: "a1", Pane: "%1", Kind: claude.Kind, Text: "hi"})
	f.settled(t, send.ID, Indeterminate)
	d.Wake()
	time.Sleep(100 * time.Millisecond)
	if len(f.pastes()) != 1 {
		t.Fatalf("pastes=%q", f.pastes())
	}
}

func TestAutomationTurnsRequireTheExactConfirmedSend(t *testing.T) {
	f := newFixture(t)
	d := f.deliverer()
	defer d.Close()
	now := time.Now()
	agent := agents.Agent{ID: "a1", Pane: "%1", Kind: claude.Kind, Settles: 3, TurnsEnded: 2,
		Activity: agents.Activity{LastStarted: now, LastEnded: now.Add(time.Minute), LastStarts: 2}}
	f.agents.set(agent)
	send := Send{Agent: agent.ID, Pane: agent.Pane, Kind: agent.Kind, Created: now, State: Submitted, Cause: "nightly", Starts: 1, Settles: 2, TurnsEnded: 1}
	f.book.ledger.Sends = map[string]Send{"m1": send}
	if got := d.AutomationTurns(); got["m1"].Phase != "ended" || got["m1"].Activity != agent.Activity {
		t.Fatalf("missing turn: %+v", got)
	}
	for _, state := range []State{Held, Submitting, Indeterminate, Removed, Dropped} {
		other := send
		other.State = state
		f.book.ledger.Sends["m1"] = other
		if d.AutomationTurns()["m1"].Phase == "ended" {
			t.Errorf("counted %s", state)
		}
	}
	f.book.ledger.Sends["m1"] = send
	agent.Settles++
	f.agents.set(agent)
	if got := d.AutomationTurns(); got["m1"].Phase != "ended" || got["m1"].Activity != agent.Activity {
		t.Fatal("lost the turn of an agent that came up ready after the send took its counts")
	}
	agent.Activity.LastStarts++
	f.agents.set(agent)
	if d.AutomationTurns()["m1"].Phase == "ended" {
		t.Fatal("counted a later turn")
	}
	agent.Activity.LastStarts--
	agent.Activity.LastStarted = time.Time{}
	f.agents.set(agent)
	if d.AutomationTurns()["m1"].Phase == "ended" {
		t.Fatal("counted a turn without a start")
	}
}

func TestOnlyTheSubmittedAutomationTurnCanReport(t *testing.T) {
	f := newFixture(t)
	d := f.deliverer()
	defer d.Close()
	now := time.Now()
	agent := agents.Agent{ID: "a1", Pane: "%1", Kind: claude.Kind, Starts: 1, State: agents.AwaitingInput, Activity: agents.Activity{TurnStarted: now}}
	f.agents.set(agent)
	send := Send{Agent: agent.ID, Pane: agent.Pane, Kind: agent.Kind, Created: now, State: Submitted, Cause: "digest"}
	f.book.ledger.Sends = map[string]Send{"m1": send}
	if got := d.AutomationTurns()["m1"]; !got.Live() || got.Phase != "waiting_input" || got.Agent != "a1" {
		t.Fatalf("wait: %+v", got)
	}
	for _, state := range []State{Queued, Submitting, Indeterminate, Held, Dropped, Removed} {
		send.State = state
		f.book.ledger.Sends["m1"] = send
		if d.AutomationTurns()["m1"].Live() {
			t.Fatalf("accepted %s as a submitted turn", state)
		}
	}
	send.State = Submitted
	f.book.ledger.Sends["m1"] = send
	agent.Starts++
	f.agents.set(agent)
	if d.AutomationTurns()["m1"].Live() {
		t.Fatal("credited a later question to the first turn")
	}
}

func TestWaitingAutomationKeepsItsReceiptUntilTheTurnChanges(t *testing.T) {
	f := newFixture(t)
	d := f.deliverer()
	defer d.Close()
	now := time.Now()
	a := agents.Agent{ID: "a1", Pane: "%1", Kind: claude.Kind, Starts: 1, State: agents.AwaitingApproval, Activity: agents.Activity{TurnStarted: now}}
	f.agents.set(a)
	f.book.ledger.Sends = map[string]Send{"m1": {Agent: a.ID, Pane: a.Pane, Kind: a.Kind, Created: now, Updated: now, State: Submitted, Cause: "digest"}}
	later := now.Add(keptDone + time.Hour)
	d.prune(&f.book.ledger, later)
	turns, err := d.ReportingTurn(t.Context(), a)
	if err != nil || turns["m1"].Phase != TurnWaitingApproval {
		t.Fatalf("approval: %v, %v", turns, err)
	}
	a.Starts++
	f.agents.set(a)
	d.prune(&f.book.ledger, later)
	if _, ok := f.book.ledger.Sends["m1"]; ok {
		t.Fatal("kept a receipt for an unrelated turn")
	}
}

func TestQueueAgeCountsOnlyPendingSends(t *testing.T) {
	f := newFixture(t)
	f.book.ledger = Ledger{Sends: map[string]Send{
		"m1": {Agent: "a1", State: Dropped, Created: time.Unix(1, 0)},
		"m2": {Agent: "a1", State: Held, Created: time.Unix(2, 0)},
		"m3": {Agent: "a1", State: Queued, Created: time.Unix(3, 0)},
		"m4": {Agent: "a2", State: Submitted, Created: time.Unix(4, 0)},
	}}
	d := f.deliverer()
	defer d.Close()
	if got := d.QueuedSince(); len(got) != 1 || !got["a1"].Equal(time.Unix(2, 0)) {
		t.Fatalf("queued since: %+v", got)
	}
}

func TestQueuedSendShowsTheBlockerWithoutSavingIt(t *testing.T) {
	f := newFixture(t)
	f.book.ledger = Ledger{Next: 10, Sends: map[string]Send{
		"m7":  {ID: "m7", Pane: "%2", State: Held, Reason: "another pane"},
		"m8":  {ID: "m8", Pane: "%1", State: Indeterminate},
		"m9":  {ID: "m9", Pane: "%1", State: Held, Reason: "send m8 may have reached the agent"},
		"m10": {ID: "m10", Pane: "%1", State: Queued},
	}}
	d := f.deliverer()
	defer d.Close()
	if got, ok := d.Get("m10"); !ok || got.State != Queued || got.Reason != "behind m9: send m8 may have reached the agent" {
		t.Fatalf("queued status: %+v", got)
	}
	if saved := f.book.Ledger().Sends["m10"]; saved.Reason != "" {
		t.Fatalf("saved a transient queue reason: %+v", saved)
	}
	if err := d.save(f.book.ledger.Sends["m9"], Submitted, ""); err != nil {
		t.Fatal(err)
	}
	if got, _ := d.Get("m10"); got.Reason != "" {
		t.Fatalf("still blocked: %+v", got)
	}
}

func TestAnIndeterminateSendHoldsItsAgentAcrossRestartAndExpiry(t *testing.T) {
	f := newFixture(t)
	first := f.deliverer()
	at := time.Now()
	first.now = func() time.Time { return at }
	if err := f.book.Update(func(ledger *Ledger) error {
		ledger.Next = 1
		ledger.Sends = map[string]Send{
			"m1": {ID: "m1", Agent: "a1", Pane: "%1", Kind: claude.Kind, State: Submitting, Updated: at},
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := first.Restore(); err != nil {
		t.Fatal(err)
	}
	first.Close()

	later := func() time.Time { return at.Add(keptDone + time.Hour) }
	resumed := f.deliverer()
	resumed.now = later
	waiting, err := resumed.Enqueue(Send{Agent: "a1", Pane: "%1", Kind: claude.Kind, Text: "stay queued"})
	if err != nil {
		t.Fatal(err)
	}
	resumed.Close()
	if old, ok := resumed.Get("m1"); !ok || old.State != Indeterminate {
		t.Fatalf("the ambiguity did not survive expiry: %+v, found=%v", old, ok)
	}
	if got, _ := resumed.Get(waiting.ID); got.State != Held || !strings.Contains(got.Reason, "m1") || len(f.backend.Log()) != 0 {
		t.Fatalf("the held Send touched the pane or gave no reason: %+v, operations=%v", got, f.backend.Log())
	}

	delete(f.agents.known, "a1")
	f.agents.set(agents.Agent{ID: "a2", Kind: claude.Kind, Pane: "%1", State: agents.Settled})
	replacement := f.deliverer()
	replacement.now = later
	fresh, err := replacement.Enqueue(Send{Agent: "a2", Pane: "%1", Kind: claude.Kind, Text: "for the new agent"})
	if err != nil {
		t.Fatal(err)
	}
	replacement.Close()
	if got, _ := replacement.Get(waiting.ID); got.State != Dropped {
		t.Errorf("the old Send followed the replacement: %+v", got)
	}
	if got, _ := replacement.Get(fresh.ID); got.State != Submitted {
		t.Errorf("the replacement was held: %+v", got)
	}
	if _, ok := replacement.Get("m1"); ok {
		t.Error("the expired Send was kept after its agent was gone")
	}
}

// Once the agent began and ended a turn after the unclear send was typed, any
// report that send owed has landed, so it no longer holds the agent; coming
// to rest alone does not release it.
func TestAnIndeterminateSendStopsHoldingOnceItsAgentBeganAndEndedATurn(t *testing.T) {
	f := newFixture(t)
	f.agents.set(agents.Agent{ID: "a1", Kind: claude.Kind, Pane: "%1", State: agents.Settled, Starts: 2, Settles: 3, TurnsEnded: 3})
	if err := f.book.Update(func(ledger *Ledger) error {
		ledger.Next = 1
		ledger.Sends = map[string]Send{"m1": {
			ID: "m1", Agent: "a1", Pane: "%1", Kind: claude.Kind, State: Indeterminate,
			Starts: 2, Settles: 2, TurnsEnded: 2,
		}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	d := f.deliverer()
	defer d.Close()
	later, err := d.Enqueue(Send{Agent: "a1", Pane: "%1", Kind: claude.Kind, Text: "after a turn"})
	if err != nil {
		t.Fatal(err)
	}
	if got := f.settled(t, later.ID, Held); !strings.Contains(got.Reason, "m1") || len(f.pastes()) != 0 {
		t.Fatalf("a rest with no turn begun released the hold: %+v, pastes=%v", got, f.pastes())
	}

	f.agents.set(agents.Agent{ID: "a1", Kind: claude.Kind, Pane: "%1", State: agents.Settled, Starts: 3, Settles: 4, TurnsEnded: 4})
	d.Wake()
	f.settled(t, later.ID, Submitted)
	if old, _ := d.Get("m1"); old.State != Indeterminate {
		t.Errorf("the unclear send was retyped or rewritten: %+v", old)
	}
}

// A send that truly never landed starts no turn, so only a person can release
// what waits behind it.
func TestAPersonDismissingAnIndeterminateSendReleasesTheHeldOnes(t *testing.T) {
	f := newFixture(t)
	if err := f.book.Update(func(ledger *Ledger) error {
		ledger.Next = 1
		ledger.Sends = map[string]Send{"m1": {ID: "m1", Agent: "a1", Pane: "%1", Kind: claude.Kind, State: Indeterminate}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	d := f.deliverer()
	defer d.Close()
	later, err := d.Enqueue(Send{Agent: "a1", Pane: "%1", Kind: claude.Kind, Text: "after the dismissal"})
	if err != nil {
		t.Fatal(err)
	}
	f.settled(t, later.ID, Held)

	dismissed, err := d.Remove("m1")
	if err != nil {
		t.Fatal(err)
	}
	if dismissed.State != Indeterminate || !dismissed.Dismissed {
		t.Fatalf("a dismissed send must still read as possibly landed: %+v", dismissed)
	}
	f.settled(t, later.ID, Submitted)
	for _, send := range d.Queue("a1") {
		if send.ID == "m1" {
			t.Errorf("the dismissed send is still queued: %+v", send)
		}
	}
	if pastes := f.pastes(); len(pastes) != 1 {
		t.Errorf("pastes=%v, want only the later send's", pastes)
	}
}

// A send a stopped daemon left submitting, whose Restore could not save it
// indeterminate, may have landed as much as an indeterminate one.
func TestASendLeftSubmittingHoldsTheAgentsLaterSends(t *testing.T) {
	f := newFixture(t)
	if err := f.book.Update(func(ledger *Ledger) error {
		ledger.Next = 1
		ledger.Sends = map[string]Send{"m1": {ID: "m1", Agent: "a1", Pane: "%1", Kind: claude.Kind, State: Submitting}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	d := f.deliverer()
	later, err := d.Enqueue(Send{Agent: "a1", Pane: "%1", Kind: claude.Kind, Text: "stay queued"})
	if err != nil {
		t.Fatal(err)
	}
	d.Close()
	if got, _ := d.Get(later.ID); got.State != Held || !strings.Contains(got.Reason, "m1") || len(f.backend.Log()) != 0 {
		t.Fatalf("send=%+v operations=%v, want held behind m1", got, f.backend.Log())
	}
}

func TestAnEmptiedPromptWithNoTurnStartingIsIndeterminate(t *testing.T) {
	f := newFixture(t)
	f.agents.takes = false
	f.backend.Hook = func(operation string) {
		switch operation {
		case "paste %1":
			f.backend.SetScreen("%1", "────\n❯ hi\n────\n", 4, 1)
		case "submit %1":
			f.backend.SetScreen("%1", idleClaude, 2, 1)
		}
	}
	d := f.deliverer()
	defer d.Close()
	send, _ := d.Enqueue(Send{Agent: "a1", Pane: "%1", Kind: claude.Kind, Text: "hi"})
	f.settled(t, send.ID, Indeterminate)
}

// lag is how long after Enter the fake agent reports its turn starting.
const lag = 120 * time.Millisecond

func TestTheNextSendWaitsForTheTurnToStartThoughThePromptCleared(t *testing.T) {
	f := newFixture(t)
	f.agents.takes = false
	var mu sync.Mutex
	var submitted, pasted []time.Time
	f.backend.Hook = func(operation string) {
		mu.Lock()
		defer mu.Unlock()
		switch operation {
		case "paste %1":
			pasted = append(pasted, time.Now())
		case "submit %1":
			submitted = append(submitted, time.Now())
			go func() {
				time.Sleep(lag)
				agent, _ := f.agents.Get("a1")
				agent.Starts++
				f.agents.set(agent)
			}()
		}
	}
	d := f.deliverer()
	defer d.Close()
	first, _ := d.Enqueue(Send{Agent: "a1", Pane: "%1", Kind: claude.Kind, Text: "one"})
	second, _ := d.Enqueue(Send{Agent: "a1", Pane: "%1", Kind: claude.Kind, Text: "two"})
	f.settled(t, first.ID, Submitted)
	f.settled(t, second.ID, Submitted)
	mu.Lock()
	defer mu.Unlock()
	if len(pasted) != 2 || pasted[1].Sub(submitted[0]) < lag {
		t.Fatalf("the second paste came %v after the first Enter, before its turn started", pasted[1].Sub(submitted[0]))
	}
}

func TestARemovedSendIsNeverTyped(t *testing.T) {
	f := newFixture(t)
	d := f.deliverer()
	defer d.Close()
	busy := agents.Agent{ID: "a1", Kind: claude.Kind, Pane: "%1", State: agents.Working}
	f.agents.set(busy)
	first, err := d.Enqueue(Send{Agent: "a1", Pane: "%1", Text: "first"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := d.Enqueue(Send{Agent: "a1", Pane: "%1", Text: "second"})
	if err != nil {
		t.Fatal(err)
	}
	picked := f.settled(t, first.ID, Held)
	if queue := d.Queue("a1"); len(queue) != 2 || queue[0].ID != first.ID || queue[1].ID != second.ID {
		t.Fatalf("queue %+v, want both in the order sent", queue)
	}
	if _, err := d.Remove(first.ID); err != nil {
		t.Fatal(err)
	}
	f.agents.set(agents.Agent{ID: "a1", Kind: claude.Kind, Pane: "%1", State: agents.Settled})
	// The worker read the send before the removal and moves it after.
	if err := d.deliver(picked); !errors.Is(err, errRemoved) {
		t.Fatalf("delivering a removed send: %v", err)
	}
	d.Wake()
	f.settled(t, second.ID, Submitted)
	if pastes := f.pastes(); len(pastes) != 1 || f.book.Ledger().Sends[first.ID].State != Removed {
		t.Fatalf("pasted %q, want only the second", pastes)
	}
	if queue := d.Queue("a1"); len(queue) != 0 {
		t.Fatalf("queue %+v, want nothing left", queue)
	}
}

func TestASendSaysWhyItsAgentHasNotStarted(t *testing.T) {
	f := newFixture(t)
	d := f.deliverer()
	f.backend.SetScreen("%1", "$ \n", 2, 0)
	agent := agents.Agent{ID: "a1", Kind: claude.Kind, Pane: "%1", State: agents.Unknown, Since: time.Now()}
	if reason, _ := d.hold(agent); reason != "the agent is starting" {
		t.Errorf("a new agent: %q", reason)
	}
	agent.Since = agent.Since.Add(-slowStart - time.Second)
	if reason, _ := d.hold(agent); !strings.Contains(reason, "has not started") {
		t.Errorf("an agent that never came up: %q", reason)
	}
	d.Starting(func(agents.Agent) string { return "its worktree is being set up" })
	if reason, _ := d.hold(agent); reason != "its worktree is being set up" {
		t.Errorf("an agent waiting on its worktree: %q", reason)
	}
}

func TestAnUndeliveredSendOutlastsAFinishedOne(t *testing.T) {
	f := newFixture(t)
	d := f.deliverer()
	defer d.Close()
	at := time.Now()
	f.book.ledger = Ledger{Next: 2, Sends: map[string]Send{
		"m1": {ID: "m1", Agent: "gone", Pane: "%9", State: Dropped, Updated: at},
		"m2": {ID: "m2", Agent: "gone", Pane: "%9", State: Submitted, Updated: at},
	}}
	for _, step := range []struct {
		after          time.Duration
		dropped, typed bool
	}{{time.Hour, true, true}, {keptDone + time.Hour, true, false}, {keptDropped + time.Hour, false, false}} {
		ledger := f.book.Ledger()
		d.prune(&ledger, at.Add(step.after))
		_, dropped := ledger.Sends["m1"]
		_, typed := ledger.Sends["m2"]
		if dropped != step.dropped || typed != step.typed {
			t.Errorf("after %s: dropped kept %v, typed kept %v", step.after, dropped, typed)
		}
	}
}

func TestASendBeingTypedCannotBeRemoved(t *testing.T) {
	f := newFixture(t)
	d := f.deliverer()
	defer d.Close()
	refused := make(chan error, 1)
	d.step = func(stage string, send Send) error {
		if stage == "pasted" {
			_, err := d.Remove(send.ID)
			refused <- err
		}
		return nil
	}
	send, err := d.Enqueue(Send{Agent: "a1", Pane: "%1", Text: "hello"})
	if err != nil {
		t.Fatal(err)
	}
	f.settled(t, send.ID, Submitted)
	if err := <-refused; err == nil {
		t.Fatal("removed a send whose text is in the pane")
	}
}

func TestASendToAGoneAgentIsDropped(t *testing.T) {
	f := newFixture(t)
	d := f.deliverer()
	defer d.Close()
	looked := make(chan struct{}, 1)
	d.LookAgain(func() { looked <- struct{}{} })
	send, _ := d.Enqueue(Send{Agent: "a9", Pane: "%9", Kind: claude.Kind, Text: "hi"})
	if dropped := f.settled(t, send.ID, Dropped); dropped.Reason != "the agent is gone" {
		t.Fatalf("dropped=%+v", dropped)
	}
	select {
	case <-looked:
	case <-time.After(time.Second):
		t.Fatal("clients are not told that the prompt was never sent")
	}
}

func TestWakeDropsWhatAGoneAgentNeverGotBeforeItReturns(t *testing.T) {
	f := newFixture(t)
	f.agents.set(agents.Agent{ID: "a1", Pane: "%1", Kind: claude.Kind, State: agents.Working})
	d := f.deliverer()
	defer d.Close()
	send, err := d.Enqueue(Send{Agent: "a1", Pane: "%1", Kind: claude.Kind, Text: "hi"})
	if err != nil {
		t.Fatal(err)
	}
	f.settled(t, send.ID, Held)
	for d.Writing("%1") {
		time.Sleep(time.Millisecond)
	}
	f.agents.set(agents.Agent{ID: "a1", Pane: "%1", Kind: claude.Kind, State: agents.Exited})
	d.Wake()
	if got := f.book.Ledger().Sends[send.ID]; got.State != Dropped {
		t.Fatalf("send: %+v", got)
	}
}

func TestAWakeWhileAPaneIsBusyIsNotLost(t *testing.T) {
	f := newFixture(t)
	d := f.deliverer()
	defer d.Close()
	if !d.claim("%9") {
		t.Fatal("an idle pane could not be claimed")
	}
	send, err := d.Enqueue(Send{Agent: "gone", Pane: "%9", Kind: claude.Kind, Text: "hi"})
	if err != nil {
		t.Fatal(err)
	}
	if got := f.book.Ledger().Sends[send.ID]; got.State != Queued {
		t.Fatalf("written by two: %+v", got)
	}
	d.release("%9")
	f.settled(t, send.ID, Dropped)
}

var errCrash = errors.New("crash")

func TestACrashAtEachStepNeverTypesASendTwice(t *testing.T) {
	for stage, want := range map[string]struct {
		state  State
		pastes int
	}{
		"held":       {Submitted, 1},
		"submitting": {Indeterminate, 0},
		"pasted":     {Indeterminate, 1},
		"entered":    {Indeterminate, 1},
		"submitted":  {Submitted, 1},
	} {
		t.Run(stage, func(t *testing.T) {
			f := newFixture(t)
			if stage == "held" {
				f.backend.SetScreen("%1", "────\n❯ typing\n────\n", 8, 1)
			}
			crashed := make(chan struct{})
			first := f.deliverer()
			first.step = func(at string, _ Send) error {
				if at == stage {
					close(crashed)
					return errCrash
				}
				return nil
			}
			send, _ := first.Enqueue(Send{Agent: "a1", Pane: "%1", Kind: claude.Kind, Text: "once"})
			<-crashed
			first.Close()

			f.backend.SetScreen("%1", idleClaude, 2, 1)
			second := f.deliverer()
			defer second.Close()
			if err := second.Restore(); err != nil {
				t.Fatal(err)
			}
			second.Wake()
			f.settled(t, send.ID, want.state)
			time.Sleep(50 * time.Millisecond)
			if len(f.pastes()) != want.pastes {
				t.Fatalf("pastes=%q, want %d", f.pastes(), want.pastes)
			}
		})
	}
}

func TestACrashRightAfterQueueingDeliversOnce(t *testing.T) {
	f := newFixture(t)
	f.agents.set(agents.Agent{ID: "a1", Kind: claude.Kind, Pane: "%1", State: agents.Working})
	first := f.deliverer()
	send, _ := first.Enqueue(Send{Agent: "a1", Pane: "%1", Kind: claude.Kind, Text: "once"})
	f.settled(t, send.ID, Held)
	first.Close()
	f.agents.set(agents.Agent{ID: "a1", Kind: claude.Kind, Pane: "%1", State: agents.Settled})
	second := f.deliverer()
	defer second.Close()
	if err := second.Restore(); err != nil {
		t.Fatal(err)
	}
	if restored := f.book.Ledger().Sends[send.ID]; restored.State != Queued {
		t.Fatalf("restored=%+v", restored)
	}
	second.Wake()
	f.settled(t, send.ID, Submitted)
	if len(f.pastes()) != 1 {
		t.Fatalf("pastes=%q", f.pastes())
	}
}

var _ mux.Backend = (*muxtest.Backend)(nil)

func TestAFailedSaveOfTheOutcomeIsRetriedNotRetyped(t *testing.T) {
	f := newFixture(t)
	f.book.failures = 1
	d := f.deliverer()
	defer d.Close()
	send, _ := d.Enqueue(Send{Agent: "a1", Pane: "%1", Kind: claude.Kind, Text: "hi"})
	f.settled(t, send.ID, Submitted)
	if pastes := f.pastes(); len(pastes) != 1 {
		t.Fatalf("pastes=%q", pastes)
	}
}

func TestAStartedAgentTakesItsFirstPromptOnceItsPromptShows(t *testing.T) {
	f := newFixture(t)
	f.agents.set(agents.Agent{ID: "a1", Kind: codex.Kind, Pane: "%1", State: agents.Unknown})
	f.backend.SetScreen("%1", "loading…\n", 0, 0)
	d := f.deliverer()
	defer d.Close()
	send, _ := d.Enqueue(Send{Agent: "a1", Pane: "%1", Kind: codex.Kind, Text: "hi"})
	if held := f.settled(t, send.ID, Held); held.Reason != "the agent is starting" {
		t.Fatalf("held=%+v", held)
	}
	f.backend.SetScreen("%1", "› \n", 2, 0)
	d.Wake()
	f.settled(t, send.ID, Submitted)
}

func TestTheCauseOfATurnIsTheLastSendTypedBeforeItsRest(t *testing.T) {
	at := time.Date(2026, 11, 24, 9, 0, 0, 0, time.UTC)
	book := &memoryBook{ledger: Ledger{Sends: map[string]Send{
		"m1": {ID: "m1", Agent: "a1", State: Submitted, Starts: 0, Settles: 1, Updated: at},
		"m2": {ID: "m2", Agent: "a1", State: Submitted, Cause: "again", Starts: 1, Settles: 2, Updated: at.Add(time.Minute)},
		"m3": {ID: "m3", Agent: "a1", State: Held, Cause: "other", Settles: 3, Updated: at.Add(2 * time.Minute)},
		"m4": {ID: "m4", Agent: "a2", State: Submitted, Cause: "elsewhere", Settles: 2, Updated: at.Add(3 * time.Minute)},
	}}}
	d := New(book, muxtest.New(), &fakeAgents{}, kinds.All(), slog.New(slog.DiscardHandler))
	cases := []struct {
		before, starts uint64
		want           string
	}{
		{2, 1, ""},      // the person's m1 started the turn ending at the second rest
		{3, 2, "again"}, // m2's turn
		{4, 2, "again"}, // the same turn reported ending twice; m3 was never typed
		{4, 3, ""},      // a prompt typed by hand into the pane after m2's turn
		{1, 0, ""},      // before any send
	}
	for _, c := range cases {
		if got := d.CauseOf("a1", c.before, c.starts); got != c.want {
			t.Errorf("CauseOf(a1, %d, %d) = %q, want %q", c.before, c.starts, got, c.want)
		}
	}
}

// No text a Send carries reaches the pane with a control character that
// could move the cursor or open an escape sequence.
func FuzzPrintableLeavesNoControlCharacters(f *testing.F) {
	for _, seed := range []string{"run the tests", "a\tb\nc", "\x1b[2J\x1b]0;title\x07", "\x9b31m\r\x00\x7f", "é∑\u202e"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, text string) {
		out := Printable(text)
		for _, r := range out {
			if r != '\n' && r != '\t' && (r < 0x20 || (r >= 0x7f && r <= 0x9f)) {
				t.Fatalf("Printable(%q) kept %U", text, r)
			}
		}
		if again := Printable(out); again != out {
			t.Fatalf("Printable is not stable: %q then %q", out, again)
		}
	})
}
