// Package delivery types messages into agents' panes, one at a time per
// pane, only when the agent is at rest with no dialog or draft on screen,
// and confirms each one landed. A send whose outcome is unclear is never
// typed again: every move toward the pane is saved before it is made, so a
// crash cannot repeat one. Its agent takes no further sends, since a late
// report could be mistaken for their confirmation.
package delivery

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/pace"
)

// State is where a send stands.
type State string

const (
	// Queued is accepted and saved; Held is queued behind a busy agent, a
	// dialog or a draft.
	Queued State = "queued"
	Held   State = "held"
	// Submitting is the paste under way: saved before any byte is written.
	Submitting State = "submitting"
	Submitted  State = "submitted"
	// Indeterminate may or may not have reached the agent; it is never
	// typed again.
	Indeterminate State = "indeterminate"
	// Dropped never reached the agent and never will.
	Dropped State = "dropped"
	// Removed was taken off the queue by a person before any of it was typed.
	Removed State = "removed"
)

// Pending reports whether the send still waits to be delivered.
func (s State) Pending() bool { return s == Queued || s == Held }

// Done reports whether the send's delivery is over, however it went.
func (s State) Done() bool {
	return s == Submitted || s == Indeterminate || s == Dropped || s == Removed
}

// Send is one message for one agent.
type Send struct {
	ID     string      `json:"id"`
	Agent  string      `json:"agent"`
	Pane   mux.PaneID  `json:"pane"`
	Kind   agents.Kind `json:"kind"`
	Text   string      `json:"text"`
	State  State       `json:"state"`
	Reason string      `json:"reason,omitempty"`
	// From is the agent that sent it, empty for a person.
	From string `json:"from,omitempty"`
	// Message is what its sender wrote, when Text wraps it in more.
	Message string `json:"message,omitempty"`
	// Via is what a person sent it through, such as a widget's title.
	Via string `json:"via,omitempty"`
	// Widget is the id of the widget Via names.
	Widget string `json:"widget,omitempty"`
	// Dismissed is a person's word that an indeterminate send no longer
	// holds its agent; it may still have landed.
	Dismissed bool `json:"dismissed,omitempty"`
	// Cause names the automation that sent it, so the turn it starts does
	// not trigger that automation again.
	Cause   string    `json:"cause,omitempty"`
	Created time.Time `json:"created"`
	Updated time.Time `json:"updated"`
	// The agent's counts when delivery began; the turn this send started
	// ends when the agent next ends a turn.
	Starts     uint64 `json:"starts,omitempty"`
	Settles    uint64 `json:"settles,omitempty"`
	TurnsEnded uint64 `json:"turns_ended,omitempty"`
}

// Ledger is every send kept, and the number of the next.
type Ledger struct {
	Sends map[string]Send `json:"sends,omitempty"`
	Next  uint64          `json:"next,omitempty"`
}

// Book keeps the Ledger durably: Update returns once the change is on disk.
type Book interface {
	Ledger() Ledger
	Update(change func(*Ledger) error) error
}

// Agents is what delivery reads about agents. *agents.Tracker is one.
type Agents interface {
	Get(id string) (agents.Agent, bool)
}

var (
	confirmPoll = pace.Of(150 * time.Millisecond)
	// recheck is how often held sends look at their agent again, since a
	// draft cleared or a dialog closed raises no event.
	recheck = pace.Of(time.Second)
)

const (
	// confirmTimeout is how long a send may go without a sign it was
	// submitted before it is indeterminate.
	confirmTimeout = 10 * time.Second
	// pasteSettle keeps an Enter from reading as part of the paste; some
	// agents take one within 50 ms of it as a line break.
	pasteSettle = 100 * time.Millisecond
	// drawTimeout is how long an agent may take to draw what was pasted.
	drawTimeout = 3 * time.Second
	// writeTimeout bounds one write to a pane.
	writeTimeout = 10 * time.Second
	// slowStart is how long an agent may take to show its prompt before its
	// sends stop calling it starting.
	slowStart = 2 * time.Minute
	// keptDone is how long finished sends stay for send-status and waits.
	keptDone = 24 * time.Hour
	// keptDropped is how long a send its agent never took stays for a person
	// to recover, as long as agent.stopped lists the agent.
	keptDropped = 7 * 24 * time.Hour
)

// Deliverer runs delivery.
type Deliverer struct {
	book     Book
	backend  mux.Backend
	agents   Agents
	programs agents.Programs
	logger   *slog.Logger
	now      func() time.Time
	// step, when set, runs after each saved move of a send; an error stops
	// that pane's delivery there, as a crash would.
	step func(stage string, send Send) error
	// confirmTimeout is how long a typed send may go unconfirmed.
	confirmTimeout time.Duration
	// look asks for the agents to be read again; see LookAgain.
	look func()
	// starting says what a launched agent still waits for; see Starting.
	starting func(agents.Agent) string

	mu      sync.Mutex
	working map[mux.PaneID]bool
	// again are the working panes something changed on since.
	again      map[mux.PaneID]bool
	restarting map[mux.PaneID]bool
	closed     bool
	// done closes with the deliverer, ending retries of a failed save.
	done    chan struct{}
	workers sync.WaitGroup
}

func New(book Book, backend mux.Backend, tracked Agents, programs agents.Programs, logger *slog.Logger) *Deliverer {
	return &Deliverer{
		book: book, backend: backend, agents: tracked, programs: programs, logger: logger, now: time.Now,
		confirmTimeout: confirmTimeout, working: make(map[mux.PaneID]bool), again: make(map[mux.PaneID]bool), restarting: make(map[mux.PaneID]bool), done: make(chan struct{}),
	}
}

// Restore readies sends left by a daemon that stopped: one caught writing
// may have landed, so it is indeterminate, never typed again; held ones are
// queued, to be looked at afresh.
func (d *Deliverer) Restore() error {
	return d.book.Update(func(ledger *Ledger) error {
		now := d.now()
		for id, send := range ledger.Sends {
			switch send.State {
			case Submitting:
				send.State, send.Reason, send.Updated = Indeterminate, "the daemon stopped while typing it", now
			case Held:
				send.State, send.Reason, send.Updated = Queued, "", now
			default:
				continue
			}
			ledger.Sends[id] = send
		}
		return nil
	})
}

// Enqueue saves send as queued, giving it an id, and starts its pane's
// delivery.
func (d *Deliverer) Enqueue(send Send) (Send, error) {
	d.mu.Lock()
	if d.restarting[send.Pane] {
		d.mu.Unlock()
		return Send{}, errors.New("the agent is restarting")
	}
	err := d.book.Update(func(ledger *Ledger) error {
		ledger.Next++
		now := d.now()
		send.ID, send.State, send.Created, send.Updated = "m"+strconv.FormatUint(ledger.Next, 10), Queued, now, now
		if ledger.Sends == nil {
			ledger.Sends = make(map[string]Send)
		}
		d.prune(ledger, now)
		ledger.Sends[send.ID] = send
		return nil
	})
	d.mu.Unlock()
	if err != nil {
		return Send{}, err
	}
	d.wake(send.Pane)
	return send, nil
}

// UnsentPrompt is the one terminal state that proves no write took place.
// Neither an absent receipt nor the lack of a turn proves that.
func (d *Deliverer) UnsentPrompt(run agents.Agent) (Send, bool) {
	if run.Plan == nil || run.Plan.FirstSend == "" {
		return Send{}, false
	}
	send, ok := d.book.Ledger().Sends[run.Plan.FirstSend]
	if !ok || send.State != Dropped || send.Agent != run.Launch || send.Pane != run.Pane || send.Kind != run.Kind {
		return Send{}, false
	}
	return send, true
}

// Writing includes the gap between paste and Enter. A replacement must not
// inherit either half of an old delivery.
func (d *Deliverer) Writing(pane mux.PaneID) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.working[pane] || d.restarting[pane]
}

// WhileIdle excludes new sends and pane workers while change replaces a run.
func (d *Deliverer) WhileIdle(agent agents.Agent, change func() error) error {
	d.mu.Lock()
	if d.working[agent.Pane] || d.restarting[agent.Pane] {
		d.mu.Unlock()
		return errors.New("delivery or restart is already in progress in this pane")
	}
	for _, send := range d.book.Ledger().Sends {
		if send.Agent == agent.ID && (send.State.Pending() || (send.State == Indeterminate && !send.Dismissed && !turnSince(agent, send))) {
			d.mu.Unlock()
			return fmt.Errorf("send %s is pending or its outcome is unknown", send.ID)
		}
	}
	d.restarting[agent.Pane] = true
	d.mu.Unlock()
	defer func() {
		d.mu.Lock()
		delete(d.restarting, agent.Pane)
		d.mu.Unlock()
		d.wake(agent.Pane)
	}()
	return change()
}

func (d *Deliverer) prune(ledger *Ledger, now time.Time) {
	maps.DeleteFunc(ledger.Sends, func(_ string, send Send) bool {
		kept := keptDone
		if send.State == Dropped {
			kept = keptDropped
		}
		if !send.State.Done() || now.Sub(send.Updated) <= kept {
			return false
		}
		// A human approval can outlive the ordinary receipt window.
		if send.State == Submitted && send.Cause != "" && d.observe(send).Live() {
			return false
		}
		if send.State == Indeterminate {
			// Expiring the record must not make a late report attributable again.
			_, tracked := d.agents.Get(send.Agent)
			return !tracked
		}
		return true
	})
}

// Get reports the current blocker without copying its transient reason into the ledger.
func (d *Deliverer) Get(id string) (Send, bool) {
	ledger := d.book.Ledger()
	send, ok := ledger.Sends[id]
	if !ok || send.State != Queued {
		return send, ok
	}
	if head, found := ledger.next(send.Pane); found && head.ID != id {
		send.Reason = "behind " + head.ID
		if head.Reason != "" {
			send.Reason += ": " + head.Reason
		}
	}
	return send, ok
}

// QueuedSince takes one ledger snapshot for the whole agent list.
func (d *Deliverer) QueuedSince() map[string]time.Time {
	oldest := make(map[string]time.Time)
	for _, send := range d.book.Ledger().Sends {
		if prev := oldest[send.Agent]; send.State.Pending() && (prev.IsZero() || send.Created.Before(prev)) {
			oldest[send.Agent] = send.Created
		}
	}
	return oldest
}

// Queue is what an agent has yet to take, oldest first: sends waiting or
// being typed, and those that may have reached it or never did, until a turn
// settles the doubt or a person removes or dismisses them.
func (d *Deliverer) Queue(id string) []Send {
	agent, tracked := d.agents.Get(id)
	var queue []Send
	for _, send := range d.book.Ledger().Sends {
		settled := send.State == Submitted || send.State == Removed ||
			send.State == Indeterminate && (send.Dismissed || tracked && turnSince(agent, send))
		if send.Agent == id && !settled {
			queue = append(queue, send)
		}
	}
	slices.SortFunc(queue, func(a, b Send) int { return compareIDs(a.ID, b.ID) })
	return queue
}

// Delivered are the sends kept that agent id took, latest first.
func (d *Deliverer) Delivered(id string) []Send {
	var taken []Send
	for _, send := range d.book.Ledger().Sends {
		if send.Agent == id && send.State == Submitted {
			taken = append(taken, send)
		}
	}
	slices.SortFunc(taken, func(a, b Send) int { return compareIDs(b.ID, a.ID) })
	return taken
}

// Remove takes a send off the queue. One already being typed stays: removing
// its record would not take back its text. One that may have landed is only
// dismissed, so it still reads as indeterminate to whoever would resend it.
func (d *Deliverer) Remove(id string) (Send, error) {
	var removed Send
	err := d.book.Update(func(ledger *Ledger) error {
		send, ok := ledger.Sends[id]
		switch {
		case !ok:
			return fmt.Errorf("send %s: %w", id, errGone)
		case send.State == Indeterminate:
			send.Dismissed = true
		case !send.State.Pending() && send.State != Dropped && send.State != Removed:
			return fmt.Errorf("send %s is %s: too late to remove it", id, send.State)
		default:
			send.State, send.Reason = Removed, ""
		}
		send.Updated = d.now()
		ledger.Sends[id], removed = send, send
		return nil
	})
	if err != nil {
		return Send{}, err
	}
	d.wake(removed.Pane)
	return removed, nil
}

// CauseOf is the automation whose send was the last typed into the agent
// before it had come to rest before times, having begun starts turns, or
// empty when that send was a person's or an agent's, or another turn began
// after the send's own, as a prompt typed by hand into the pane. An agent
// may report one turn's end twice, its hooks being separate processes, so
// the latest send decides rather than an exact count. A send that may not
// have landed counts, so a doubtful turn never triggers the automation that
// may have caused it.
func (d *Deliverer) CauseOf(agent string, before, starts uint64) string {
	var latest Send
	for _, send := range d.book.Ledger().Sends {
		typed := send.State == Submitting || send.State == Submitted || send.State == Indeterminate
		if send.Agent != agent || !typed || send.Settles >= before {
			continue
		}
		if send.Settles > latest.Settles || (send.Settles == latest.Settles && send.Updated.After(latest.Updated)) {
			latest = send
		}
	}
	if starts > latest.Starts+1 {
		return ""
	}
	return latest.Cause
}

type TurnPhase string

const (
	TurnQueued          TurnPhase = "queued"
	TurnWorking         TurnPhase = "working"
	TurnWaitingInput    TurnPhase = "waiting_input"
	TurnWaitingApproval TurnPhase = "waiting_approval"
	TurnBlocked         TurnPhase = "blocked"
	TurnEnded           TurnPhase = "ended"
	TurnDeliveryFailed  TurnPhase = "delivery_failed"
	TurnUnknown         TurnPhase = "unknown"
)

// TurnObservation is tied to the submitted send, not the latest state of a session.
type TurnObservation struct {
	Agent    string
	Phase    TurnPhase
	Activity agents.Activity
}

func (d *Deliverer) AutomationTurns() map[string]TurnObservation {
	turns := make(map[string]TurnObservation)
	for id, send := range d.book.Ledger().Sends {
		if send.Cause == "" {
			continue
		}
		turns[id] = d.observe(send)
	}
	return turns
}

// A tool can call back after the turn starts but before Enter is confirmed.
// Wait only for that submission, never for a later turn of this agent.
func (d *Deliverer) ReportingTurn(ctx context.Context, caller agents.Agent) (map[string]TurnObservation, error) {
	ctx, cancel := context.WithTimeout(ctx, confirmTimeout)
	defer cancel()
	for {
		turns := make(map[string]TurnObservation)
		confirming := false
		for id, send := range d.book.Ledger().Sends {
			if send.Cause == "" || send.Agent != caller.ID || send.Pane != caller.Pane || send.Kind != caller.Kind ||
				send.Starts+1 != caller.Starts || send.TurnsEnded != caller.TurnsEnded {
				continue
			}
			if send.State == Submitting {
				confirming = true
			}
			if turn := d.observe(send); turn.Live() {
				turns[id] = turn
			}
		}
		if !confirming {
			return turns, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(confirmPoll):
		}
	}
}

func (d *Deliverer) observe(send Send) TurnObservation {
	o := TurnObservation{Agent: send.Agent, Phase: TurnUnknown}
	switch send.State {
	case Queued, Held, Submitting:
		o.Phase = TurnQueued
	case Dropped, Removed:
		o.Phase = TurnDeliveryFailed
	case Submitted:
		a, ok := d.agents.Get(send.Agent)
		if !ok || a.Pane != send.Pane || a.Kind != send.Kind {
			return o
		}
		span := a.Activity
		// The agent can settle on startup without ending a turn. Match both counts.
		if a.TurnsEnded == send.TurnsEnded+1 && span.LastStarts == send.Starts+1 &&
			!span.LastStarted.IsZero() && !span.LastStarted.Before(send.Created) && !span.LastEnded.Before(span.LastStarted) {
			o.Phase, o.Activity = TurnEnded, span
		} else if a.TurnsEnded == send.TurnsEnded && a.Starts == send.Starts+1 &&
			!span.TurnStarted.IsZero() && !span.TurnStarted.Before(send.Created) {
			o.Activity = span
			switch a.State {
			case agents.Working:
				o.Phase = TurnWorking
			case agents.AwaitingInput:
				o.Phase = TurnWaitingInput
			case agents.AwaitingApproval:
				o.Phase = TurnWaitingApproval
			case agents.Blocked:
				o.Phase = TurnBlocked
			}
		}
	}
	return o
}

func (o TurnObservation) Live() bool {
	switch o.Phase {
	case TurnWorking, TurnWaitingInput, TurnWaitingApproval, TurnBlocked:
		return true
	}
	return false
}

// Wake looks at every pane with sends waiting, as when an agent changed.
func (d *Deliverer) Wake() {
	panes := make(map[mux.PaneID]bool)
	for _, send := range d.book.Ledger().Sends {
		if send.State.Pending() {
			panes[send.Pane] = true
		}
	}
	for pane := range panes {
		d.dropGone(pane)
		d.wake(pane)
	}
}

// dropGone drops the next sends of pane whose agent is gone before it
// returns, so that a list read after Wake says they were never typed.
func (d *Deliverer) dropGone(pane mux.PaneID) {
	if !d.claim(pane) {
		return
	}
	defer d.release(pane)
	for {
		send, ok := d.book.Ledger().next(pane)
		if !ok {
			return
		}
		if _, here := d.recipient(send); here || d.deliver(send) != nil {
			return
		}
	}
}

// recipient is send's agent, and whether it is still there to take it.
func (d *Deliverer) recipient(send Send) (agents.Agent, bool) {
	agent, ok := d.agents.Get(send.Agent)
	return agent, ok && agent.Pane == send.Pane && agent.State != agents.Exited
}

// Run looks at held sends again every second until ctx ends.
func (d *Deliverer) Run(ctx context.Context) {
	ticker := time.NewTicker(recheck)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			d.Wake()
		}
	}
}

// Close stops starting deliveries and waits for those under way.
func (d *Deliverer) Close() {
	d.mu.Lock()
	if !d.closed {
		d.closed = true
		close(d.done)
	}
	d.mu.Unlock()
	d.workers.Wait()
}

// wake starts pane's worker unless one runs: one writer per pane.
func (d *Deliverer) wake(pane mux.PaneID) {
	if !d.claim(pane) {
		return
	}
	go func() {
		d.work(pane)
		d.release(pane)
	}()
}

// claim makes the caller pane's one writer until it calls release. While
// another is, the pane is looked at again once that one is done, as it may
// have read the agent before what woke the caller.
func (d *Deliverer) claim(pane mux.PaneID) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.working[pane] {
		d.again[pane] = true
	}
	if d.closed || d.working[pane] || d.restarting[pane] {
		return false
	}
	d.working[pane] = true
	d.workers.Add(1)
	return true
}

func (d *Deliverer) release(pane mux.PaneID) {
	defer d.workers.Done()
	d.mu.Lock()
	again := d.again[pane]
	delete(d.working, pane)
	delete(d.again, pane)
	d.mu.Unlock()
	if again {
		d.wake(pane)
	}
}

// work delivers pane's sends oldest first until none is left or the next
// must wait.
func (d *Deliverer) work(pane mux.PaneID) {
	for {
		send, ok := d.book.Ledger().next(pane)
		if !ok {
			return
		}
		if err := d.deliver(send); err != nil && !errors.Is(err, errRemoved) {
			if !errors.Is(err, errHeld) {
				d.logger.Warn("delivery.stopped", "send", send.ID, "err", err.Error())
			}
			return
		}
	}
}

func (l Ledger) next(pane mux.PaneID) (Send, bool) {
	var first Send
	for _, send := range l.Sends {
		if send.Pane == pane && send.State.Pending() && (first.ID == "" || compareIDs(send.ID, first.ID) < 0) {
			first = send
		}
	}
	return first, first.ID != ""
}

func compareIDs(a, b string) int {
	left, _ := strconv.ParseUint(strings.TrimPrefix(a, "m"), 10, 64)
	right, _ := strconv.ParseUint(strings.TrimPrefix(b, "m"), 10, 64)
	return int(left) - int(right)
}

// errHeld stops a pane's worker until something changes.
var errHeld = errors.New("held")

func (d *Deliverer) deliver(send Send) error {
	agent, here := d.recipient(send)
	if !here {
		err := d.move(send, Dropped, "the agent is gone", "dropped")
		// A failed launch offers its unsent prompt again once this is known.
		d.mu.Lock()
		look := d.look
		d.mu.Unlock()
		if look != nil {
			look()
		}
		return err
	}
	reason := d.priorUnclearReason(send)
	if reason == "" {
		reason, _ = d.hold(agent)
	}
	if reason != "" {
		if send.State == Held && send.Reason == reason {
			return errHeld
		}
		if err := d.move(send, Held, reason, "held"); err != nil {
			return err
		}
		return errHeld
	}
	return d.typeIn(send, agent)
}

// priorUnclearReason is why send waits behind an earlier one to its agent
// that may have reached it: indeterminate, or left submitting by a daemon
// that stopped and could not mark it so. A late report of that one could
// otherwise confirm send, until the agent has begun and ended a turn since
// it was typed: the report it may have owed has landed by then. A person may
// also dismiss it.
func (d *Deliverer) priorUnclearReason(send Send) string {
	agent, tracked := d.agents.Get(send.Agent)
	var latest string
	for _, earlier := range d.book.Ledger().Sends {
		unclear := earlier.State == Indeterminate || earlier.State == Submitting
		if earlier.Agent == send.Agent && unclear && !earlier.Dismissed && !(tracked && turnSince(agent, earlier)) &&
			compareIDs(earlier.ID, send.ID) < 0 && compareIDs(earlier.ID, latest) > 0 {
			latest = earlier.ID
		}
	}
	if latest == "" {
		return ""
	}
	return "send " + latest + " may have reached the agent; delivery resumes after a turn starts and ends, or once a person dismisses it"
}

// turnSince reports whether agent began a turn and ended one after send was
// typed. Coming to rest alone is not enough: the start send may have caused
// could still be on its way.
func turnSince(agent agents.Agent, send Send) bool {
	return agent.Starts > send.Starts && agent.TurnsEnded > send.TurnsEnded
}

// hold is why agent cannot take a message now, or empty when it can, and
// the screen it read to tell.
func (d *Deliverer) hold(agent agents.Agent) (string, mux.View) {
	switch {
	case agent.State.Asking():
		return "the agent is waiting on someone", mux.View{}
	// An agent muxsy started is ready once its prompt shows, which it may
	// not report: Codex reports nothing before its first prompt.
	case agent.State != agents.Settled && agent.State != agents.Unknown:
		return "the agent is busy", mux.View{}
	}
	ctx, cancel := context.WithTimeout(context.Background(), writeTimeout)
	defer cancel()
	view, err := d.backend.View(ctx, agent.Pane)
	if err != nil {
		return "cannot read the agent's screen: " + err.Error(), mux.View{}
	}
	if view.InputDisabled {
		return "pane input is disabled", mux.View{}
	}
	// The paste would land, but the mode would take the Enter.
	if view.InMode {
		return "the pane is in copy mode", mux.View{}
	}
	composer := d.composer(agent.Kind, view)
	watcher, watches := d.programs[agent.Kind].(agents.ScreenWatcher)
	switch {
	case composer.Dialog:
		return "a dialog is on screen", mux.View{}
	case !composer.Found && agent.State == agents.Unknown:
		return d.notStarted(agent), mux.View{}
	case !composer.Found:
		return "no composer on screen", mux.View{}
	case !composer.Targets(agent.Session):
		return "the target conversation is not open", mux.View{}
	case composer.Draft:
		return "a draft is in the composer", mux.View{}
	case composer.Busy || watches && watcher.ReadScreen(view.Screen).Busy:
		return "the agent is busy", mux.View{}
	}
	return "", view
}

// notStarted is why an agent that has reported nothing shows no prompt.
func (d *Deliverer) notStarted(agent agents.Agent) string {
	d.mu.Lock()
	starting := d.starting
	d.mu.Unlock()
	if starting != nil {
		if reason := starting(agent); reason != "" {
			return reason
		}
	}
	if !agent.Since.IsZero() && d.now().Sub(agent.Since) > slowStart {
		return "the agent has not started; its pane may say why"
	}
	return "the agent is starting"
}

// Starting sets starting, which says what an agent muxsy launched waits for
// before it runs, such as its worktree's setup, or nothing.
func (d *Deliverer) Starting(starting func(agents.Agent) string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.starting = starting
}

// composer reads the composer of an agent of kind; muxsy finds none on the
// screen of a program it does not know.
func (d *Deliverer) composer(kind agents.Kind, view mux.View) agents.Composer {
	program, ok := d.programs[kind]
	if !ok {
		return agents.Composer{}
	}
	return program.Composer(view)
}

// typeIn pastes the send, presses Enter and confirms it. Each move toward the
// pane is saved first, and nothing is retried once any byte may have left.
func (d *Deliverer) typeIn(send Send, agent agents.Agent) error {
	send.Starts, send.Settles, send.TurnsEnded = agent.Starts, agent.Settles, agent.TurnsEnded
	if err := d.move(send, Submitting, "", "submitting"); err != nil {
		return err
	}
	send.State = Submitting
	// Saving Submitting leaves time for the composer to change.
	reason, seen := d.hold(agent)
	ctx, cancel := context.WithTimeout(context.Background(), writeTimeout)
	defer cancel()
	if reason == "" {
		pasted, err := d.paste(ctx, send, seen)
		if err != nil {
			return d.finishAttempt(send, Indeterminate, "pasting failed: "+err.Error(), "indeterminate")
		}
		if !pasted {
			reason = "the screen changed before the paste"
		}
	}
	if reason != "" {
		if err := d.finishAttempt(send, Held, reason, "held"); err != nil {
			return err
		}
		return errHeld
	}
	if err := d.check("pasted", send); err != nil {
		return err
	}
	time.Sleep(pasteSettle)
	submitted, err := d.submit(ctx, send, agent, d.composer(agent.Kind, seen).Scoped)
	if err != nil {
		return d.finishAttempt(send, Indeterminate, "pressing Enter failed: "+err.Error(), "indeterminate")
	}
	if !submitted {
		return d.finishAttempt(send, Indeterminate, "the conversation changed after paste; check the pane for a draft", "indeterminate")
	}
	if err := d.check("entered", send); err != nil {
		return err
	}
	if d.confirmed(send) {
		return d.finishAttempt(send, Submitted, "", "submitted")
	}
	return d.finishAttempt(send, Indeterminate, "the agent reported no turn starting", "indeterminate")
}

func (d *Deliverer) submit(ctx context.Context, send Send, agent agents.Agent, scoped bool) (bool, error) {
	if scoped {
		view, drawn, err := d.pasted(ctx, send, agent)
		if err != nil || !drawn {
			return false, err
		}
		if guarded, err := mux.GuardedOf(d.backend); err == nil {
			return guarded.WriteIfShown(ctx, send.Pane, view, []mux.Input{{Keys: []string{"Enter"}}})
		}
	}
	return true, d.backend.Submit(ctx, send.Pane)
}

// pasted waits for the agent to draw the paste in its composer, still on the
// conversation it was for, and returns the screen that shows it.
func (d *Deliverer) pasted(ctx context.Context, send Send, agent agents.Agent) (mux.View, bool, error) {
	for deadline := d.now().Add(drawTimeout); ; time.Sleep(confirmPoll) {
		view, err := d.backend.View(ctx, send.Pane)
		if err != nil {
			return mux.View{}, false, err
		}
		composer := d.composer(agent.Kind, view)
		if view.InputDisabled || composer.Dialog || composer.Found && !composer.Targets(agent.Session) {
			return mux.View{}, false, nil
		}
		// A turn's last frame can still show the agent busy.
		if composer.Scoped && composer.Found && composer.Draft && !composer.Busy {
			return view, true, nil
		}
		if d.now().After(deadline) {
			return mux.View{}, false, nil
		}
	}
}

// paste pastes send's text, only onto the screen seen when the multiplexer
// can check that and paste in one step, and reports whether it pasted.
func (d *Deliverer) paste(ctx context.Context, send Send, seen mux.View) (bool, error) {
	text := Printable(send.Text)
	guarded, err := mux.GuardedOf(d.backend)
	if err != nil {
		return true, d.backend.Paste(ctx, send.Pane, []byte(text))
	}
	return guarded.WriteIfShown(ctx, send.Pane, seen, []mux.Input{{Text: text, Bracketed: true}})
}

// Until the outcome is saved, a restart must treat Submitting as ambiguous.
func (d *Deliverer) finishAttempt(send Send, state State, reason, stage string) error {
	for pause := time.Second; ; pause = min(2*pause, 30*time.Second) {
		err := d.save(send, state, reason)
		if err == nil {
			send.State, send.Reason = state, reason
			return d.check(stage, send)
		}
		if errors.Is(err, errGone) {
			return err
		}
		d.logger.Warn("delivery.save", "send", send.ID, "state", string(state), "err", err.Error())
		select {
		case <-d.done:
			return err
		case <-time.After(pause):
		}
	}
}

// confirmed waits for the agent to report a turn starting. An emptied
// prompt is not enough: the report can lag Enter, and until it lands the
// agent still looks settled, so the next send would be typed into this turn.
func (d *Deliverer) confirmed(send Send) bool {
	deadline := d.now().Add(d.confirmTimeout)
	d.mu.Lock()
	look := d.look
	d.mu.Unlock()
	for polls := 1; ; polls++ {
		if agent, ok := d.agents.Get(send.Agent); ok && (agent.Starts > send.Starts || agent.State == agents.Working) {
			return true
		}
		if d.now().After(deadline) {
			return false
		}
		time.Sleep(confirmPoll)
		if look != nil && polls%lookEvery == 0 {
			look()
		}
	}
}

// lookEvery is how many confirmation polls pass between asks to read the
// agents again: about a second.
var lookEvery = int(pace.Of(time.Second) / confirmPoll)

// LookAgain sets look, which asks for the agents to be read again, as when a
// send is dropped, which a client shows with the agent that never ran. A typed
// send not yet seen to start a turn calls it about once a second: an agent
// followed from its screen alone is seen starting only when its screen is
// read, which the daemon otherwise does once a poll.
func (d *Deliverer) LookAgain(look func()) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.look = look
}

// move saves send in state, then runs the test step for stage.
func (d *Deliverer) move(send Send, state State, reason, stage string) error {
	if err := d.save(send, state, reason); err != nil {
		return err
	}
	send.State, send.Reason = state, reason
	return d.check(stage, send)
}

// errGone is a send no longer in the ledger.
var errGone = errors.New("the send is gone")

// errRemoved is a send a person removed after its worker picked it up.
var errRemoved = errors.New("the send was removed")

func (d *Deliverer) save(send Send, state State, reason string) error {
	return d.book.Update(func(ledger *Ledger) error {
		current, ok := ledger.Sends[send.ID]
		if !ok {
			return fmt.Errorf("send %s: %w", send.ID, errGone)
		}
		if current.State == Removed {
			return errRemoved
		}
		current.State, current.Reason, current.Updated = state, reason, d.now()
		current.Starts, current.Settles, current.TurnsEnded = send.Starts, send.Settles, send.TurnsEnded
		ledger.Sends[send.ID] = current
		return nil
	})
}

func (d *Deliverer) check(stage string, send Send) error {
	if d.step == nil {
		return nil
	}
	return d.step(stage, send)
}

// Printable is text without the control characters that would move the
// cursor or open an escape sequence in the pane, the C1 range included;
// newlines and tabs are the message's own shape, and a bracketed paste keeps
// a newline from submitting it early.
func Printable(text string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		if r < 0x20 || (r >= 0x7f && r <= 0x9f) {
			return -1
		}
		return r
	}, text)
}
