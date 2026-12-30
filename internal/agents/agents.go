// Package agents turns what coding agents report about themselves into one
// state per agent. It knows no agent by name: each agent program is a
// package implementing the small interfaces in program.go.
package agents

import (
	"slices"
	"time"

	"github.com/napisani/muxsy/internal/host"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/pace"
)

// Kind names an agent program, as its adapter reports it.
type Kind string

// State is what an agent is doing.
type State string

const (
	Working          State = "working"
	AwaitingApproval State = "awaiting_approval"
	AwaitingInput    State = "awaiting_input"
	// Settled is idle and ready; Outcome says how the last turn ended.
	Settled State = "settled"
	Unknown State = "unknown"
	Exited  State = "exited"
	// Blocked is an agent its screen shows waiting on something no report
	// named, such as a plugin's dialog; see Agent.Look.
	Blocked State = "blocked"
)

// Asking reports whether an agent in state waits on someone: an approval,
// a question, or what its screen shows.
func (s State) Asking() bool { return s == AwaitingApproval || s == AwaitingInput || s == Blocked }

// Outcome is how a settled agent's last turn ended; empty before any turn.
type Outcome string

const (
	OK      Outcome = "ok"
	Aborted Outcome = "aborted"
	Errored Outcome = "errored"
)

// Source is what the current state was learned from. Screen and liveness are
// less certain than the agent's own hooks.
type Source string

const (
	Hook         Source = "hook"
	ScreenSource Source = "screen"
	Liveness     Source = "liveness"
	// Started is an agent muxsy started that has not reported yet.
	Started Source = "started"
)

// EventVersion is the adapters' wire format.
const EventVersion = 1

// MaxReportBytes includes the trailing newline in an adapter request.
const MaxReportBytes = 64 << 10

// SelectionEvent updates an existing run without signaling lifecycle activity.
const SelectionEvent = "selection"

// Event is one report from an adapter: one JSON line.
type Event struct {
	// Run is the launch ID from MUXSY_AGENT, absent for unmanaged programs.
	Run   string `json:"run,omitempty"`
	V     int    `json:"v"`
	Agent Kind   `json:"agent"`
	// Session is the agent's own session id.
	Session   string         `json:"session"`
	Pane      mux.PaneID     `json:"pane"`
	PID       int            `json:"pid,omitempty"`
	Selection Tuning         `json:"selection,omitzero"`
	Resources ResourceReport `json:"resources,omitzero"`
	// Event is the native lifecycle event or SelectionEvent.
	Event string `json:"event"`
	// Turn is the agent's own id for the turn.
	Turn string `json:"turn,omitempty"`
	Tool string `json:"tool,omitempty"`
	// Detail qualifies Event, such as a notification's type, a session
	// start's source or a turn's outcome.
	Detail string `json:"detail,omitempty"`
	// Subagent is the id of the subagent the event is about.
	Subagent string `json:"subagent,omitempty"`
	// Transcript is the agent's session file, for its last reply.
	Transcript string `json:"transcript,omitempty"`
	// Dir is the working directory reported by the adapter.
	Dir string `json:"dir,omitempty"`
	// Reply is the answer a turn ended with, when the report carries it.
	Reply string `json:"reply,omitempty"`
	// Prompt is the text a turn was submitted with, when the report
	// carries it.
	Prompt string `json:"prompt,omitempty"`
}

// LaunchPlan holds the inputs for an explicit retry. Commands come from the
// current configuration; prompt bytes stay exclusively in the delivery ledger.
type LaunchPlan struct {
	Dir       string          `json:"dir"`
	Tuning    Tuning          `json:"tuning,omitzero"`
	Resume    *Conversation   `json:"resume,omitempty"`
	Fork      *Conversation   `json:"fork,omitempty"`
	FirstSend string          `json:"first_send,omitempty"`
	Worktree  *LaunchWorktree `json:"worktree,omitempty"`
	Initiator Initiator       `json:"initiator,omitzero"`
	Labels    Labels          `json:"labels,omitempty"`
}

// LaunchWorktree identifies the environment source instead of saving values
// that could include credentials.
type LaunchWorktree struct {
	Path    string        `json:"path"`
	Profile string        `json:"profile,omitempty"`
	Layout  *LaunchLayout `json:"layout,omitempty"`
}

// LaunchLayout selects the original pane when the layout supplied variables.
type LaunchLayout struct {
	Reason    string `json:"reason"`
	Requested Kind   `json:"requested,omitempty"`
	Prompt    bool   `json:"prompt,omitempty"`
	Window    int    `json:"window"`
	Pane      int    `json:"pane"`
}

// Agent is what the daemon knows about one agent process.
type Agent struct {
	// Launch is the reserved MUXSY_AGENT ID, even if the native conversation changes.
	Launch string      `json:"launch,omitempty"`
	Plan   *LaunchPlan `json:"plan,omitempty"`
	ID     string      `json:"id"`
	// Identity is the durable agent this run belongs to, such as g3, once
	// its conversation is remembered.
	Identity string `json:"identity,omitempty"`
	// Initiator and Labels come from the launch until the run has an
	// identity, then from the identity, which keeps them across runs.
	Initiator Initiator `json:"initiator,omitzero"`
	Labels    Labels    `json:"labels,omitempty"`
	// Host is the host the agent runs on, set on agents relayed from
	// another host's daemon.
	Host    host.Name  `json:"host,omitempty"`
	Kind    Kind       `json:"kind"`
	Session string     `json:"session"`
	Pane    mux.PaneID `json:"pane"`
	PID     int        `json:"pid,omitempty"`
	State   State      `json:"state"`
	Outcome Outcome    `json:"outcome,omitempty"`
	// TurnOutcome is how the agent last came to rest, kept while its next
	// turn runs; empty when it last came up ready rather than ending a turn.
	TurnOutcome Outcome   `json:"turn_outcome,omitempty"`
	Source      Source    `json:"source"`
	Since       time.Time `json:"since"`
	// Restored is set for an agent read back after a daemon restart, until
	// it reports again.
	Restored bool `json:"restored,omitempty"`
	// Selection is reported by the program, never inferred from the launch plan.
	Selection      Tuning    `json:"selection,omitzero"`
	SelectionSince time.Time `json:"selection_since,omitzero"`
	Activity       Activity  `json:"activity,omitzero"`
	Resources      Resources `json:"resources,omitzero"`
	// Turns are the turns started and not yet ended; Subagents the subagents
	// still running. Either keeps the agent from settling.
	Turns     []string `json:"turns,omitempty"`
	Subagents []string `json:"subagents,omitempty"`
	// Tool is the last tool the agent called, which tells a permission
	// request for a question from one for an action.
	Tool string `json:"tool,omitempty"`
	// Interrupts and IdleScreens are kept for a ScreenWatcher: the notices
	// on screen when the current turn began, and the polls in a row that
	// found a working agent's screen idle.
	Interrupts  int `json:"interrupts,omitempty"`
	IdleScreens int `json:"idle_screens,omitempty"`
	// Starts counts the turns the agent began and Settles the times it came
	// to rest; a wait compares them with their values when a send began.
	Starts  uint64 `json:"starts,omitempty"`
	Settles uint64 `json:"settles,omitempty"`
	// TurnsEnded counts the rests that ended a turn; coming up ready is
	// a rest but ends none.
	TurnsEnded uint64 `json:"turns_ended,omitempty"`
	// Ended are the ids of the agent's latest finished turns, newest last.
	Ended []string `json:"ended,omitempty"`
	// Transcript is the session file its adapter last reported.
	Transcript string `json:"transcript,omitempty"`
	// Reply is the answer of its latest turn that reported one. It is kept
	// in memory only: after a restart the session file answers instead.
	Reply string `json:"-"`
	// SavedReply is for programs whose native history is only exposed to their adapter.
	SavedReply string `json:"saved_reply,omitempty"`
	// Prompt is the text its latest turn was submitted with, which a
	// ScreenWatcher may find put back in the composer. Kept in memory only.
	Prompt string `json:"-"`
	// Unblocked is the state a Blocked agent returns to.
	Unblocked State `json:"unblocked,omitempty"`
	// ScreenHash is the screen last seen, and ScreenSince when it was first
	// seen: how long it has stood still. LookedAt is the last look.
	ScreenHash  string    `json:"screen_hash,omitempty"`
	ScreenSince time.Time `json:"screen_since,omitempty"`
	// Marks are what a person set on the agent; they go with the record.
	Marks
	LookedAt time.Time `json:"-"`
	// typing is an input under way, whose screen changes are a person's.
	typing bool
	// Reconcile must not apply a finding across a lifecycle report, even a state-preserving one.
	reportVersion uint64
}

// BlockedAfter is how long an agent's screen must stand still, in a turn or
// with a dialog between turns, before the agent counts as blocked. Each
// program redraws a spinner or a timer while it works.
var BlockedAfter = pace.Of(10 * time.Second)

// Look folds in a look at the agent's screen, begun at looked. A screen
// standing still in a turn, or showing a dialog between turns, blocks the
// agent. A turn's block ends when the screen moves by itself; a block between
// turns, when the dialog is gone. It reports whether the state changed.
func (a *Agent) Look(prompt Prompt, view mux.View, looked, now time.Time) bool {
	// A screen recorded after the look began, as an input records it, is
	// newer than the look.
	if a.typing || a.ScreenSince.After(looked) {
		return false
	}
	moved := view.Hash() != a.ScreenHash
	if moved {
		a.ScreenHash, a.ScreenSince = view.Hash(), now
	}
	switch {
	case a.State == Blocked && a.Unblocked != Working:
		// An answer can leave an idle screen that never moves again, and a
		// resize moves one that still asks.
		if dialogShown(prompt, view, a.Unblocked) {
			return false
		}
	case a.State == Blocked:
		if !moved {
			return false
		}
	case moved || now.Sub(a.ScreenSince) < BlockedAfter:
		return false
	case a.State == Working || ((a.State == Settled || a.State == Unknown) && dialogShown(prompt, view, a.State)):
		a.Unblocked, a.State = a.State, Blocked
		a.Source, a.Since = ScreenSource, now
		return true
	default:
		return false
	}
	a.unblock()
	a.Source, a.Since = ScreenSource, now
	return true
}

// dialogShown reports whether view shows a dialog between turns: one the
// program's composer reader recognizes, or no composer at all once the agent
// has reported unless it reports dialogs. A starting agent and a
// worktree in setup may not have a composer yet.
func dialogShown(prompt Prompt, view mux.View, state State) bool {
	composer := prompt.Composer(view)
	_, reports := prompt.(DialogReporter)
	return composer.Dialog || (!reports && !composer.Found && state == Settled)
}

// Typing marks an input to the agent under way; Typed ends it, recording the
// screen it left so the change it made is not read as the agent moving on,
// or keeping the screen last seen when hash is empty, as for a failed input.
func (a *Agent) Typing() { a.typing = true }

func (a *Agent) Typed(hash string, now time.Time) {
	a.typing = false
	if hash != "" {
		a.ScreenHash, a.ScreenSince = hash, now
	}
}

// unblock returns a Blocked agent to the state it was blocked in.
func (a *Agent) unblock() {
	a.State, a.Unblocked = a.Unblocked, ""
	if a.State == "" {
		a.State = Unknown
	}
}

// endedKept is how many finished turn ids an agent keeps for waits.
const endedKept = 32

// Activity records observed boundaries, not one execution per prompt.
type Activity struct {
	LastStarts   uint64     `json:"last_starts,omitempty"`
	LastUsage    *TurnUsage `json:"last_usage,omitempty"`
	TurnStarted  time.Time  `json:"turn_started,omitzero"`
	LastStarted  time.Time  `json:"last_started,omitzero"`
	LastEnded    time.Time  `json:"last_ended,omitzero"`
	LastActivity time.Time  `json:"last_activity,omitzero"`
	LastTool     string     `json:"last_tool,omitempty"`
	ToolAt       time.Time  `json:"tool_at,omitzero"`
}

func (a *Agent) recordActivity(starts, ended uint64, now time.Time) {
	if a.TurnsEnded > ended {
		// A screen may show a whole new turn between polls, with no known start.
		a.Activity.LastStarts, a.Activity.LastUsage = a.Starts, nil
		a.Activity.LastStarted = a.Activity.TurnStarted
		a.Activity.LastEnded = now
		if a.Activity.LastStarted.After(now) {
			a.Activity.LastStarted = time.Time{}
		}
	}
	switch {
	case a.State == Settled || a.State == Exited:
		a.Activity.TurnStarted = time.Time{}
	case a.Starts > starts && a.Activity.TurnStarted.IsZero():
		a.Activity.TurnStarted = now
	}
	a.Activity.LastActivity = now
}

// Apply reports changes visible to a subscriber, including progress within a turn.
func (a *Agent) Apply(reporter Reporter, event Event, now time.Time) bool {
	previous, model := a.Resources, a.Selection.Model
	selectionChanged := a.observeSelection(event, now)
	if event.Subagent == "" {
		a.Resources.observe(event.Resources, model != a.Selection.Model, now)
	}
	if event.ObservationOnly() {
		return selectionChanged || previous != a.Resources
	}
	before, restored := a.summary(), a.Restored
	a.Restored, a.IdleScreens = false, 0
	// A report is news the screen did not have: a blocked agent goes back to
	// what it was doing before the reporter reads it, and any agent's screen
	// must stand still afresh, as one still while it started may not have
	// drawn its composer yet.
	if a.State == Blocked {
		a.unblock()
	}
	a.ScreenSince = now
	if event.PID != 0 {
		a.PID = event.PID
	}
	if event.Transcript != "" && event.Transcript != a.Transcript {
		// Another conversation, as after /clear, has not been answered in.
		a.Transcript, a.Reply = event.Transcript, ""
	}
	starts, ended, activity := a.Starts, a.TurnsEnded, a.Activity
	reporter.Report(a, event)
	if event.Tool != "" && event.Subagent == "" && len(event.Tool) <= 256 {
		a.Activity.LastTool, a.Activity.ToolAt = event.Tool, now
	}
	if a.summary() != before || a.Starts != starts || a.TurnsEnded != ended || event.Tool != "" {
		a.recordActivity(starts, ended, now)
		if u := event.Resources.TurnUsage; a.TurnsEnded > ended && event.Subagent == "" && u != nil &&
			u.Input >= 0 && u.Output >= 0 && u.Input <= 1<<53-1-u.Output {
			a.Activity.LastUsage = u
		}
	}
	// A new turn's answer is unknown until it reports one, so an earlier
	// turn's never stands in for it.
	if a.Starts > starts {
		a.Reply = ""
	}
	if event.Reply != "" {
		a.Reply = event.Reply
	}
	if a.summary() == before {
		// A report confirms a restored agent, which then shows as current.
		return restored || selectionChanged || a.Activity != activity || previous != a.Resources
	}
	a.Source, a.Since = Hook, now
	return true
}

type summary struct {
	state   State
	outcome Outcome
}

func (a *Agent) summary() summary { return summary{a.State, a.Outcome} }

// Set moves the agent to state, counting each time it comes to rest.
func (a *Agent) Set(state State, outcome Outcome) {
	if state == Settled && a.State != Settled {
		a.Settles++
		a.TurnOutcome = outcome
		if outcome != "" {
			a.TurnsEnded++
		}
	}
	if outcome != Errored {
		a.Resources.Failure = ""
	}
	a.State, a.Outcome = state, outcome
}

// Start begins a turn; turns already open stay open, as a prompt queued
// while busy runs after the current one. A turn reported twice, as by two
// copies of an adapter, counts once.
func (a *Agent) Start(turn string) {
	if turn == "" || !slices.Contains(a.Turns, turn) {
		a.Starts++
	}
	if turn != "" && !slices.Contains(a.Turns, turn) {
		a.Turns = append(a.Turns, turn)
	}
	a.Set(Working, "")
}

// End closes turn, or every turn when it is empty, and settles with outcome
// once nothing is left running.
func (a *Agent) End(turn string, outcome Outcome) {
	if turn == "" {
		for _, open := range a.Turns {
			a.Finished(open)
		}
		a.Turns = nil
	} else {
		a.Turns = slices.DeleteFunc(a.Turns, func(open string) bool { return open == turn })
		a.Finished(turn)
	}
	a.SettleIfIdle(outcome)
}

// Finished records turn as over, for a wait on it.
func (a *Agent) Finished(turn string) {
	if turn == "" || slices.Contains(a.Ended, turn) {
		return
	}
	a.Ended = append(a.Ended, turn)
	if len(a.Ended) > endedKept {
		a.Ended = a.Ended[len(a.Ended)-endedKept:]
	}
}

// SettleIfIdle settles with outcome when no turn or subagent runs, and
// else keeps the agent working.
func (a *Agent) SettleIfIdle(outcome Outcome) {
	if len(a.Turns) == 0 && len(a.Subagents) == 0 {
		a.Set(Settled, outcome)
		return
	}
	a.Set(Working, "")
}

// Ready marks a fresh session: nothing runs in it yet.
func (a *Agent) Ready() {
	a.Turns, a.Subagents = nil, nil
	a.Set(Settled, "")
}

// Resume returns from a dialog to what was running.
func (a *Agent) Resume() {
	if len(a.Turns) > 0 || len(a.Subagents) > 0 {
		a.Set(Working, "")
		return
	}
	a.Set(Settled, a.Outcome)
}

// Waiting is a permission request: a question to answer when the last tool
// is one of questions, else an action to approve.
func (a *Agent) Waiting(questions ...string) {
	if slices.Contains(questions, a.Tool) {
		a.Set(AwaitingInput, "")
		return
	}
	a.Set(AwaitingApproval, "")
}

// Exit marks an agent whose process or pane is gone.
func (a *Agent) Exit(now time.Time) bool {
	if a.State == Exited {
		return false
	}
	a.Set(Exited, "")
	a.Activity.TurnStarted = time.Time{}
	a.Source, a.Since, a.Restored = Liveness, now, false
	return true
}
