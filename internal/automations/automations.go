// Package automations decides when the daemon's automations run: their
// schedules and event triggers, and the policy each occurrence passes before
// its program runs. It knows nothing of the multiplexer, JSON-RPC or Lua; the daemon
// runs the programs and keeps what Engine records.
package automations

import (
	"crypto/rand"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/host"
)

// Source is where an automation was defined.
type Source string

const (
	// Config automations are written in init.lua.
	Config Source = "config"
	// Runtime automations were added through the API.
	Runtime Source = "runtime"
	// Plugin automations are schedules a web plugin's backend registered.
	Plugin Source = "plugin"
)

// Creator is who defined an automation: init.lua, a person, or an agent.
type Creator struct {
	Kind  string    `json:"kind"`
	Agent string    `json:"agent,omitempty"`
	Host  host.Name `json:"host,omitempty"`
	// AgentKind and Session describe the agent, for the envelope its
	// automation's prompts carry.
	AgentKind string `json:"agent_kind,omitempty"`
	Session   string `json:"session,omitempty"`
	// Pairing labels the paired host whose daemon forwarded the add.
	Pairing string `json:"pairing,omitempty"`
}

// Missed is what an occurrence due while the host was down does.
type Missed string

const (
	// SkipMissed records it as skipped.
	SkipMissed Missed = "skip"
	// RunMissedOnce runs one occurrence for all that were missed.
	RunMissedOnce Missed = "once"
)

// Defaults for what an automation leaves out.
const (
	DefaultCap     = 20
	DefaultTimeout = time.Minute
)

// Automation is a trigger and what it does.
type Automation struct {
	Name    string    `json:"name"`
	Host    host.Name `json:"host"`
	Source  Source    `json:"source"`
	Creator Creator   `json:"creator"`
	Editor  Creator   `json:"editor,omitzero"`
	// A partial edit can leave the other author's text in place.
	ActionAuthor Creator `json:"action_author,omitzero"`
	ExpectAuthor Creator `json:"expect_author,omitzero"`
	Revision     string  `json:"revision,omitempty"`
	Expect       string  `json:"expect,omitempty"`
	// Exactly one of Schedule and Event is set.
	Schedule *Schedule    `json:"schedule,omitempty"`
	Event    *EventFilter `json:"event,omitempty"`
	// Program is what a run does, unless Prompt is the shorthand for a
	// program that only prompts Target.
	Program Program `json:"program,omitzero"`
	Prompt  string  `json:"prompt,omitempty"`
	// Target is the session Prompt goes to, and the recipe that spawns it
	// when it is gone.
	Target  Target        `json:"target,omitzero"`
	Missed  Missed        `json:"missed"`
	Cap     int           `json:"cap"`
	Timeout time.Duration `json:"timeout"`
	// CloseAfter is how long a session a run created stays open once its
	// agent has finished successfully; zero keeps it.
	CloseAfter time.Duration `json:"close_after,omitempty"`
}

// Program is a Lua function in init.lua, for a config automation, Lua
// source run on its own, for a runtime one, or a plugin's schedule.
type Program struct {
	Function bool   `json:"function,omitempty"`
	Source   string `json:"source,omitempty"`
	// Plugin and Schedule name the schedule a plugin's backend registered.
	Plugin   string `json:"plugin,omitempty"`
	Schedule string `json:"schedule,omitempty"`
}

// Set reports whether there is a program.
func (p Program) Set() bool { return p.Function || p.Source != "" || p.Plugin != "" }

// Target is the session an automation acts on: the same one each run, or a
// new one per run named from a template.
type Target struct {
	Session string `json:"session,omitempty"`
	New     string `json:"new,omitempty"`
	Recipe  Recipe `json:"recipe,omitzero"`
	// ContinueConversation keeps one agent across runs: each run prompts
	// that agent, resumed when it has stopped, rather than the session's.
	ContinueConversation bool `json:"continue_conversation,omitempty"`
}

// Recipe is how to start a target's agent when its session is gone.
type Recipe struct {
	// Dir is where the agent starts, and the repo a Worktree is made in.
	Dir      string `json:"dir,omitempty"`
	Kind     string `json:"kind,omitempty"`
	Worktree string `json:"worktree,omitempty"`
	Profile  string `json:"profile,omitempty"`
	// Tuning tunes the agent; empty fields are init.lua's for its kind.
	agents.Tuning
}

// EventFilter is the events an automation runs on: one event name, and
// optionally the session, agent kind and outcome they must have.
type EventFilter struct {
	On      string `json:"on"`
	Session string `json:"session,omitempty"`
	Kind    string `json:"kind,omitempty"`
	Outcome string `json:"outcome,omitempty"`
}

// Event is something that happened on this host that automations may run
// on.
type Event struct {
	Name    string    `json:"name"`
	Host    host.Name `json:"host"`
	Agent   string    `json:"agent,omitempty"`
	Kind    string    `json:"kind,omitempty"`
	Session string    `json:"session,omitempty"`
	Pane    string    `json:"pane,omitempty"`
	Outcome string    `json:"outcome,omitempty"`
	// Cause names the automation whose prompt started the turn.
	Cause string    `json:"cause,omitempty"`
	At    time.Time `json:"at"`
}

// Matches reports whether ev is one the filter runs on.
func (f EventFilter) Matches(ev Event) bool {
	return f.On == ev.Name && (f.Session == "" || f.Session == ev.Session) &&
		(f.Kind == "" || f.Kind == ev.Kind) && (f.Outcome == "" || f.Outcome == ev.Outcome)
}

var namePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)

// ErrBadName is a name an automation cannot have.
var ErrBadName = errors.New("a name is lowercase letters, digits, '.', '_' and '-', starting with a letter or digit")

// Validate checks what any automation must hold, wherever it came from.
func (a Automation) Validate() error {
	switch {
	case len(a.Expect) > 1024 || (a.Expect != "" && strings.TrimSpace(a.Expect) == ""):
		return errors.New("expect: use a nonblank description of up to 1024 bytes")
	case !namePattern.MatchString(a.Name):
		return fmt.Errorf("%q: %w", a.Name, ErrBadName)
	case a.Host == "":
		return errors.New("host: name the host that runs it")
	case (a.Schedule == nil) == (a.Event == nil):
		return errors.New("needs exactly one of schedule and event")
	case a.Program.Set() == (a.Prompt != ""):
		return errors.New("needs exactly one of run and prompt")
	case a.Prompt != "" && (a.Target.Session == "") == (a.Target.New == ""):
		return errors.New("target: a prompt needs exactly one of session and new")
	case a.Target.Session != "" && a.Target.New != "":
		return errors.New("target: session and new cannot both be set")
	case a.Target.ContinueConversation && a.Target.Session == "":
		return errors.New("target: continue_conversation needs session; a new session per run starts a new conversation")
	case a.Missed != SkipMissed && a.Missed != RunMissedOnce:
		return errors.New(`missed: must be "skip" or "once"`)
	case a.Cap < 1:
		return errors.New("cap: must be at least 1")
	case a.Timeout < time.Second || a.Timeout > 10*time.Minute:
		return errors.New("timeout: must be from 1s to 10m")
	case a.CloseAfter > 0 && a.Target.Session != "":
		return errors.New("close_after: closes the sessions runs create; target.session is kept for the next run")
	}
	if a.Schedule != nil {
		if err := a.Schedule.Validate(); err != nil {
			return fmt.Errorf("schedule: %w", err)
		}
	}
	return nil
}

// Pause is why an automation does not run.
type Pause string

const (
	// PausedByUser was paused through the API.
	PausedByUser Pause = "user"
	// PausedAtCap ran its cap of runs in an hour.
	PausedAtCap Pause = "cap"
	// Shadowed is a runtime automation whose name init.lua now uses.
	Shadowed Pause = "shadowed"
	// Failing failed FailuresToPause runs in a row.
	Failing Pause = "failing"
)

// FailuresToPause is how many failed runs in a row pause an automation.
const FailuresToPause = 3

// Trigger is what brought an occurrence about.
type Trigger string

const (
	BySchedule Trigger = "schedule"
	ByEvent    Trigger = "event"
	ByHand     Trigger = "manual"
)

// Occurrence is one time an automation is due.
type Occurrence struct {
	RunID      string    `json:"-"`
	Automation string    `json:"automation"`
	Host       host.Name `json:"host"`
	Trigger    Trigger   `json:"trigger"`
	Due        time.Time `json:"due"`
	Event      *Event    `json:"event,omitempty"`
	// Late is an occurrence due while the host was down.
	Late bool `json:"late,omitempty"`
}

// lateAfter is how long past its due time a scheduled occurrence counts as
// missed rather than merely slow.
const lateAfter = 2 * time.Minute

// Outcome is how a run ended.
type Outcome string

const (
	Done    Outcome = "done"
	Skipped Outcome = "skipped"
	Failed  Outcome = "failed"
	// Interrupted runs were cut off by the daemon stopping; none is re-run.
	Interrupted Outcome = "interrupted"
)

// Call is one muxsy function a run called.
type Call struct {
	Progress Progress `json:"progress,omitzero"`
	Report   *Report  `json:"report,omitempty"`
	Work     *Work    `json:"work,omitempty"`
	Fn       string   `json:"fn"`
	Target   string   `json:"target,omitempty"`
	// Send is the delivery a prompt or spawn queued.
	Send  string `json:"send,omitempty"`
	Exit  *int   `json:"exit,omitempty"`
	Error string `json:"error,omitempty"`
}

// Run is one occurrence and what came of it.
type Run struct {
	Revision   string     `json:"revision,omitempty"`
	Expect     string     `json:"expect,omitempty"`
	ID         string     `json:"id"`
	Occurrence Occurrence `json:"occurrence"`
	Started    time.Time  `json:"started"`
	// Ended is zero while the run's program runs.
	Ended   time.Time `json:"ended,omitzero"`
	Outcome Outcome   `json:"outcome,omitempty"`
	Reason  string    `json:"reason,omitempty"`
	// Acted is a run the policy let its program run.
	Acted bool   `json:"acted,omitempty"`
	Calls []Call `json:"calls,omitempty"`
}

// Each history view has its own window over one set of records.
const runsKept = 20

// State is what changes as an automation runs.
type State struct {
	WorkOverflow bool `json:"work_overflow,omitempty"`
	// Since is when the automation was set up; an event from before it does
	// not trigger it.
	Since time.Time `json:"since,omitzero"`
	// ScheduledFrom is the schedule NextDue was worked out from.
	ScheduledFrom string    `json:"scheduled_from,omitempty"`
	NextDue       time.Time `json:"next_due,omitzero"`
	Pause         Pause     `json:"pause,omitempty"`
	// Shadowed is a runtime automation whose name init.lua now uses. It
	// keeps its own Pause for when the shadow lifts.
	Shadowed bool `json:"shadowed,omitempty"`
	Failures int  `json:"failures,omitempty"`
	// Running is the run whose program runs now, and Sends the deliveries
	// the latest run that acted queued, recorded as each was made: the next
	// occurrence waits behind both.
	Running string   `json:"running,omitempty"`
	Sends   []string `json:"sends,omitempty"`
	// Agent is the agent a continue_conversation target keeps across runs,
	// and AgentRun the run of it a prompt last went to, which names the
	// agent until that run reports its conversation.
	Agent    string `json:"agent,omitempty"`
	AgentRun string `json:"agent_run,omitempty"`
	// Acted are when runs started that ran their program, within the last
	// hour, for the cap.
	Acted []time.Time `json:"acted,omitempty"`
	Runs  []Run       `json:"runs,omitempty"`
}

// Paused is why the automation does not run, or empty when it runs.
func (s State) Paused() Pause {
	if s.Shadowed {
		return Shadowed
	}
	return s.Pause
}

func (s State) clone() State {
	s.Acted, s.Runs, s.Sends = slices.Clone(s.Acted), slices.Clone(s.Runs), slices.Clone(s.Sends)
	return s
}

// Saved is what an Engine keeps across restarts.
type Saved struct {
	Runtime    map[string]Automation `json:"runtime,omitempty"`
	States     map[string]State      `json:"states,omitempty"`
	NextRun    uint64                `json:"next_run,omitempty"`
	DisabledAt time.Time             `json:"disabled_at,omitzero"`
}

// Clone is saved sharing nothing with it.
func (s Saved) Clone() Saved {
	cloned := s
	cloned.Runtime = maps.Clone(s.Runtime)
	cloned.States = make(map[string]State, len(s.States))
	for key, state := range s.States {
		cloned.States[key] = state.clone()
	}
	return cloned
}

// Book writes what the Engine keeps; the run that starts a program is
// written before the program runs.
type Book func(saved Saved) error

// Engine holds a host's automations, when they are due and their runs.
type Engine struct {
	self host.Name
	book Book

	mu           sync.Mutex
	config       map[string]Automation
	saved        Saved
	unsavedTurns bool
}

// New resumes from saved: a run that had not ended when the daemon stopped
// is interrupted.
func New(self host.Name, saved Saved, book Book, now time.Time) *Engine {
	engine := &Engine{self: self, book: book, config: make(map[string]Automation), saved: saved.Clone()}
	if engine.saved.Runtime == nil {
		engine.saved.Runtime = make(map[string]Automation)
	}
	if engine.saved.States == nil {
		engine.saved.States = make(map[string]State)
	}
	for name, a := range engine.saved.Runtime {
		if a.Revision == "" {
			a.Revision = rand.Text()
			engine.saved.Runtime[name] = a
		}
	}
	for name, state := range engine.saved.States {
		for index, run := range state.Runs {
			if run.Ended.IsZero() {
				state.Runs[index].Ended, state.Runs[index].Outcome = now, Interrupted
				state.Runs[index].Reason = "the daemon stopped during the run"
			}
		}
		state.Running = ""
		state.trimHistory()
		engine.saved.States[name] = state
	}
	return engine
}

// Configure takes init.lua's automations, keeps this host's and works out
// when each is due. It returns warnings, such as a runtime automation init.lua
// now shadows.
func (e *Engine) Configure(config []Automation, now time.Time) ([]string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.config = make(map[string]Automation)
	for _, automation := range config {
		if automation.Host == e.self {
			e.config[automation.Name] = automation
		}
	}
	warnings := e.settle(now)
	if !e.saved.DisabledAt.IsZero() {
		e.skipDisabledOccurrences(now)
		e.saved.DisabledAt = time.Time{}
	}
	return warnings, e.save()
}

func (e *Engine) skipDisabledOccurrences(now time.Time) {
	for key, automation := range e.all() {
		state := e.saved.States[key]
		// Due applies missed-run policy to the oldest occurrence from before suspension.
		if automation.Schedule != nil && !state.NextDue.IsZero() && !state.NextDue.Before(e.saved.DisabledAt) && !state.NextDue.After(now) {
			state.NextDue, _ = automation.Schedule.After(state.NextDue, now)
			e.saved.States[key] = state
		}
	}
}

// settle brings the states in line with the definitions.
func (e *Engine) settle(now time.Time) []string {
	var warnings []string
	all := e.all()
	for key := range e.saved.States {
		// A plugin's schedules come once its backend has loaded, and go while it
		// is disabled: a pause outlives both.
		if _, ok := all[key]; !ok && !strings.HasPrefix(key, stateKey(Plugin, "")) {
			delete(e.saved.States, key)
		}
	}
	for _, key := range slices.Sorted(maps.Keys(all)) {
		automation := all[key]
		state, kept := e.saved.States[key]
		if !kept {
			state.Since = now
		}
		state = schedule(automation, state, now)
		if automation.Source == Runtime {
			_, shadowed := e.config[automation.Name]
			if shadowed && !state.Shadowed {
				warnings = append(warnings, fmt.Sprintf("automation %s: init.lua now defines one of that name, so the one added at runtime is paused", automation.Name))
			}
			state.Shadowed = shadowed
		}
		e.saved.States[key] = state
	}
	return warnings
}

// schedule sets when the automation is next due, keeping the time already
// worked out unless its schedule changed.
func schedule(automation Automation, state State, now time.Time) State {
	written := ""
	if automation.Schedule != nil {
		written = automation.Schedule.String()
	}
	if written == state.ScheduledFrom {
		return state
	}
	state.ScheduledFrom, state.NextDue = written, time.Time{}
	if automation.Schedule != nil {
		state.NextDue, _ = automation.Schedule.First(now)
	}
	return state
}

// stateKey keeps a config automation's state apart from that of the runtime
// one it shadows.
func stateKey(source Source, name string) string { return string(source) + "/" + name }

func keyOf(automation Automation) string { return stateKey(automation.Source, automation.Name) }

// all is every definition by state key, shadowed ones included.
func (e *Engine) all() map[string]Automation {
	all := make(map[string]Automation, len(e.config)+len(e.saved.Runtime))
	for _, automation := range e.saved.Runtime {
		all[keyOf(automation)] = automation
	}
	for _, automation := range e.config {
		all[keyOf(automation)] = automation
	}
	return all
}

// active is every automation this host runs, by name; a config one hides
// a runtime one of its name.
func (e *Engine) active() map[string]Automation {
	active := maps.Clone(e.saved.Runtime)
	maps.Copy(active, e.config)
	return active
}

func (e *Engine) find(name string) (Automation, bool) {
	automation, ok := e.active()[name]
	return automation, ok
}

// Due returns the scheduled occurrences due at now and moves each
// automation on to its next due time. A paused automation moves on without
// one.
func (e *Engine) Due(now time.Time) ([]Occurrence, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	var due []Occurrence
	all := e.all()
	for _, key := range slices.Sorted(maps.Keys(all)) {
		automation, state := all[key], e.saved.States[key]
		if automation.Schedule == nil || state.NextDue.IsZero() || state.NextDue.After(now) {
			continue
		}
		if state.Paused() == "" {
			due = append(due, Occurrence{
				Automation: automation.Name, Host: e.self, Trigger: BySchedule, Due: state.NextDue,
				Late: now.Sub(state.NextDue) > lateAfter,
			})
		}
		state.NextDue, _ = automation.Schedule.After(state.NextDue, now)
		e.saved.States[key] = state
	}
	if len(due) == 0 {
		return nil, nil
	}
	return due, e.save()
}

// OnEvent returns the occurrences ev brings about: one for each automation
// whose filter matches, except one whose own prompt started the turn.
func (e *Engine) OnEvent(ev Event) []Occurrence {
	e.mu.Lock()
	defer e.mu.Unlock()
	var due []Occurrence
	active := e.active()
	for _, name := range slices.Sorted(maps.Keys(active)) {
		automation := active[name]
		state := e.saved.States[keyOf(automation)]
		if automation.Event == nil || !automation.Event.Matches(ev) || ev.Cause == name || state.Paused() != "" || ev.At.Before(state.Since) {
			continue
		}
		event := ev
		due = append(due, Occurrence{Automation: name, Host: e.self, Trigger: ByEvent, Due: ev.At, Event: &event})
	}
	return due
}

// Next is the soonest time a scheduled automation is due, and false when
// none is.
func (e *Engine) Next() (time.Time, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	var next time.Time
	for _, state := range e.saved.States {
		if !state.NextDue.IsZero() && (next.IsZero() || state.NextDue.Before(next)) {
			next = state.NextDue
		}
	}
	return next, !next.IsZero()
}

// ErrNoAutomation is a name no automation on this host has.
var ErrNoAutomation = errors.New("no automation has that name")

// sends are the deliveries the automation's latest acting run queued, for
// Begin to ask, without the Engine's lock, whether any still waits.
func (e *Engine) sends(name string) []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	automation, ok := e.find(name)
	if !ok {
		return nil
	}
	return slices.Clone(e.saved.States[keyOf(automation)].Sends)
}

// begin passes an occurrence through the policy and records its run.
// pending describes checkedSends, which may no longer be the latest run's
// sends by the time begin takes the lock. A run acts only if Acted is set.
func (e *Engine) begin(occurrence Occurrence, checkedSends []string, pending bool, now time.Time) (Automation, Run, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	automation, ok := e.find(occurrence.Automation)
	if !ok {
		return Automation{}, Run{}, fmt.Errorf("%s: %w", occurrence.Automation, ErrNoAutomation)
	}
	key := keyOf(automation)
	state := e.saved.States[key]
	e.saved.NextRun++
	occurrence.RunID = "u" + strconv.FormatUint(e.saved.NextRun, 10)
	run := Run{ID: occurrence.RunID, Occurrence: occurrence, Started: now, Revision: automation.Revision, Expect: automation.Expect}
	state.Acted = slices.DeleteFunc(state.Acted, func(at time.Time) bool { return now.Sub(at) >= time.Hour })
	switch {
	case state.Paused() != "":
		run.Reason = "paused: " + string(state.Paused())
	case occurrence.Late && automation.Missed == SkipMissed:
		run.Reason = "missed while the host was down"
	case state.Running != "":
		run.Reason = "the previous run " + state.Running + " is still running"
	case !slices.Equal(state.Sends, checkedSends):
		run.Reason = "the previous occurrence's sends changed during the delivery check"
	case pending:
		run.Reason = "the previous occurrence's prompt is still waiting to be delivered"
	case len(state.Acted) >= automation.Cap:
		state.Pause = PausedAtCap
		run.Reason = fmt.Sprintf("ran %d times within an hour, so it is paused", len(state.Acted))
	default:
		run.Acted = true
		state.Acted, state.Running, state.Sends = append(state.Acted, now), run.ID, nil
	}
	if !run.Acted {
		run.Ended, run.Outcome = now, Skipped
	}
	state.Runs = append(state.Runs, run)
	state.trimHistory()
	e.saved.States[key] = state
	return automation, run, e.save()
}

// Continued is the agent and run a continue_conversation target last
// prompted.
func (e *Engine) Continued(name string) (agent, run string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	automation, ok := e.find(name)
	if !ok {
		return "", ""
	}
	state := e.saved.States[keyOf(automation)]
	return state.Agent, state.AgentRun
}

// Continue records the agent and run a continue_conversation target
// prompted; an empty agent keeps the one recorded only if run is its.
func (e *Engine) Continue(name, agent, run string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	automation, ok := e.find(name)
	if !ok {
		return fmt.Errorf("%s: %w", name, ErrNoAutomation)
	}
	key := keyOf(automation)
	state := e.saved.States[key]
	if agent == "" && run != state.AgentRun {
		state.Agent = ""
	} else if agent != "" {
		state.Agent = agent
	}
	state.AgentRun = run
	e.saved.States[key] = state
	return e.save()
}

// sent records a delivery the running run id queued, as it queues it, so it
// is known though the run never finishes.
func (e *Engine) sent(name, id, send string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	key, state, index, ok := e.run(name, id)
	if !ok {
		return fmt.Errorf("run %s of %s: %w", id, name, ErrNoAutomation)
	}
	state.Sends = append(state.Sends, send)
	// A worker can report before Lua returns or the daemon can stop mid-program.
	r := &state.Runs[index]
	r.Calls = append(slices.Clone(r.Calls), Call{Fn: "send", Send: send})
	e.saved.States[key] = state
	return e.save()
}

// run finds run id of the automation name, which may be a runtime one
// shadowed since it started.
func (e *Engine) run(name, id string) (string, State, int, bool) {
	for _, source := range []Source{Config, Plugin, Runtime} {
		key := stateKey(source, name)
		state, ok := e.saved.States[key]
		if index := slices.IndexFunc(state.Runs, func(run Run) bool { return run.ID == id }); ok && index >= 0 {
			return key, state, index, true
		}
	}
	return "", State{}, 0, false
}

// finish records how the run ended and what its program called. A failure
// counts toward pausing the automation, and finish returns the pause it
// caused, if any.
func (e *Engine) finish(name, id string, outcome Outcome, reason string, calls []Call, now time.Time) (Pause, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	key, state, index, ok := e.run(name, id)
	if !ok {
		return "", fmt.Errorf("run %s of %s: %w", id, name, ErrNoAutomation)
	}
	run := &state.Runs[index]
	run.Ended, run.Outcome, run.Reason = now, outcome, reason
	run.Calls = finishedCalls(calls, run.Calls)
	if state.Running == id {
		state.Running = ""
	}
	var paused Pause
	switch {
	case outcome != Failed:
		state.Failures = 0
	case state.Failures+1 >= FailuresToPause && state.Pause == "":
		state.Failures++
		state.Pause, paused = Failing, Failing
	default:
		state.Failures++
	}
	state.trimHistory()
	e.saved.States[key] = state
	return paused, e.save()
}

// What the API's changes to automations are refused for.
var (
	ErrNameTaken        = errors.New("an automation of that name exists")
	ErrConfigAutomation = errors.New("init.lua defines it; edit init.lua to change it")
)

// Add keeps an automation added at runtime. A name init.lua or another
// runtime automation already has is refused.
func (e *Engine) Add(automation Automation, now time.Time) (View, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := automation.Validate(); err != nil {
		return View{}, err
	}
	if _, taken := e.active()[automation.Name]; taken {
		return View{}, fmt.Errorf("%s: %w", automation.Name, ErrNameTaken)
	}
	automation.Source = Runtime
	automation.Revision = rand.Text()
	e.saved.Runtime[automation.Name] = automation
	e.settle(now)
	return View{Automation: automation, State: e.saved.States[keyOf(automation)].clone()}, e.save()
}

// Remove drops a runtime automation, with its runs, and returns it as it
// stood for the caller to log; init.lua's cannot be removed.
func (e *Engine) Remove(name string, now time.Time) (View, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	automation, ok := e.saved.Runtime[name]
	if !ok {
		if _, config := e.config[name]; config {
			return View{}, fmt.Errorf("%s: %w", name, ErrConfigAutomation)
		}
		return View{}, fmt.Errorf("%s: %w", name, ErrNoAutomation)
	}
	removed := View{Automation: automation, State: e.saved.States[keyOf(automation)].clone()}
	delete(e.saved.Runtime, name)
	e.settle(now)
	return removed, e.save()
}

// SetPaused pauses an automation for the user, or resumes it from any pause
// but shadowing, starting its cap and failure count afresh.
func (e *Engine) SetPaused(name string, paused bool) (View, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	automation, ok := e.find(name)
	if !ok {
		return View{}, fmt.Errorf("%s: %w", name, ErrNoAutomation)
	}
	key := keyOf(automation)
	state := e.saved.States[key]
	switch {
	case paused && state.Pause == "":
		state.Pause = PausedByUser
	case !paused:
		state.Pause, state.Failures, state.Acted = "", 0, nil
	}
	e.saved.States[key] = state
	return View{Automation: automation, State: state.clone()}, e.save()
}

// Get is the automation that runs under name, with its state.
func (e *Engine) Get(name string) (View, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	automation, ok := e.find(name)
	if !ok {
		return View{}, false
	}
	return View{Automation: automation, State: e.saved.States[keyOf(automation)].clone()}, true
}

// Paused reports whether the automation is paused now, for a run to stop at
// its next call.
func (e *Engine) Paused(name string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	automation, ok := e.find(name)
	return !ok || e.saved.States[keyOf(automation)].Paused() != ""
}

// View is an automation with its state.
type View struct {
	Automation
	State
}

// List is every automation this host has, by name, a config one before the
// runtime one it shadows.
func (e *Engine) List() []View {
	e.mu.Lock()
	defer e.mu.Unlock()
	all := e.all()
	views := make([]View, 0, len(all))
	for _, key := range slices.Sorted(maps.Keys(all)) {
		views = append(views, View{Automation: all[key], State: e.saved.States[key].clone()})
	}
	slices.SortStableFunc(views, func(a, b View) int { return strings.Compare(a.Name, b.Name) })
	return views
}

var ErrSave = errors.New("could not save automation state")

func (e *Engine) save() error {
	if e.book != nil {
		if err := e.book(e.saved.Clone()); err != nil {
			return fmt.Errorf("%w: %w", ErrSave, err)
		}
	}
	e.unsavedTurns = false
	return nil
}
