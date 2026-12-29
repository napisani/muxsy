package agents

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/pace"
)

// Tracker holds every agent the daemon has heard from, one per pane.
type Tracker struct {
	programs Programs
	now      func() time.Time

	mu     sync.Mutex
	agents map[string]*Agent
	// heard is what Changes last reported of each agent.
	heard map[string]heard
	// expected is the origin of each reserved launch until its plan is
	// remembered: the launch can report before then.
	expected map[string]origin
	next     uint64
	// version counts changes; saved is the version last written.
	version, saved uint64
}

// NewTracker resumes from saved agents, marked restored until they report,
// folding reports in through programs.
func NewTracker(programs Programs, saved map[string]Agent, next uint64, now func() time.Time) *Tracker {
	tracker := &Tracker{programs: programs, now: now, agents: make(map[string]*Agent), heard: make(map[string]heard), next: next}
	for id, agent := range saved {
		agent.ID, agent.Restored = id, true
		tracker.agents[id] = &agent
		tracker.heard[id] = heard{state: agent.State, settles: agent.Settles, kind: agent.Kind, pane: agent.Pane}
	}
	return tracker
}

type Observation uint8

const (
	ReportIgnored Observation = iota
	ReportUnchanged
	ReportChanged
	ReportCreated
)

// Observe applies event to the agent it is from, making that agent when it
// is new to its pane, and reports whether anything visible changed and
// whether the agent is new. A report from a program muxsy does not know
// changes nothing.
func (t *Tracker) Observe(event Event) Observation {
	program, ok := t.programs[event.Agent]
	if !ok {
		return ReportIgnored
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if event.Run != "" {
		n, err := strconv.ParseUint(strings.TrimPrefix(event.Run, "a"), 10, 64)
		if err != nil || n == 0 || n > t.next || event.Run != "a"+strconv.FormatUint(n, 10) {
			event.Run = ""
		}
	}
	agent := t.onPane(event.Pane)
	// Launch IDs increase on this daemon. A newer launch may report before Spawned;
	// an older one cannot take the pane back, even when both resume the same session.
	if agent != nil && event.Run != "" {
		owner := agent.Launch
		if owner == "" && (agent.Kind != event.Agent || agent.Session != event.Session) {
			owner = agent.ID
		}
		if owner != "" && compareIDs(event.Run, owner) < 0 {
			return ReportIgnored
		}
	}
	if event.ObservationOnly() {
		if agent == nil || agent.State == Exited || agent.Kind != event.Agent || agent.Session == "" ||
			agent.Session != event.Session || agent.Launch != event.Run || agent.PID != event.PID {
			return ReportIgnored
		}
		// Metadata cannot invalidate an in-flight screen or process check.
		if !agent.Apply(program, event, t.now()) {
			return ReportUnchanged
		}
		t.version++
		return ReportChanged
	}
	var plan *LaunchPlan
	if agent != nil && agent.Kind == event.Agent && agent.Launch != "" && agent.Launch == event.Run {
		plan = agent.Plan
	}
	created := false
	if agent != nil && agent.Session == "" && agent.Kind == event.Agent {
		// An agent muxsy started has its id before its first report.
		agent.Session = event.Session
	}
	newLaunch := agent != nil && agent.Launch != "" && event.Run != "" && agent.Launch != event.Run
	reopened := agent != nil && agent.State == Exited && event.Run == "" && event.PID != 0 && agent.PID != event.PID
	if agent == nil || agent.Kind != event.Agent || agent.Session != event.Session || newLaunch || reopened {
		if agent != nil {
			delete(t.agents, agent.ID)
		}
		t.next++
		agent = &Agent{ID: "a" + strconv.FormatUint(t.next, 10), Launch: event.Run, Plan: plan, Kind: event.Agent, Session: event.Session, Pane: event.Pane, Since: t.now()}
		t.takeExpected(agent)
		t.agents[agent.ID] = agent
		created = true
	}
	changed := agent.Apply(program, event, t.now())
	agent.reportVersion++
	t.version++
	switch {
	case created:
		return ReportCreated
	case changed:
		return ReportChanged
	default:
		return ReportUnchanged
	}
}

type origin struct {
	initiator Initiator
	labels    Labels
}

// Expect gives the reserved launch id its initiator and labels, which its
// run has from its first report, even one that comes before RememberLaunch.
func (t *Tracker) Expect(id string, initiator Initiator, labels Labels) {
	if initiator == (Initiator{}) && len(labels) == 0 {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.expected == nil {
		t.expected = map[string]origin{}
	}
	t.expected[id] = origin{initiator: initiator, labels: maps.Clone(labels)}
}

// Unreserve forgets the origin of a launch that never started.
func (t *Tracker) Unreserve(id string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.expected, id)
}

// takeExpected gives agent its launch's origin, when it has none of its own.
func (t *Tracker) takeExpected(agent *Agent) {
	expected, ok := t.expected[agent.Launch]
	if ok && agent.Initiator == (Initiator{}) && len(agent.Labels) == 0 {
		agent.Initiator, agent.Labels = expected.initiator, maps.Clone(expected.labels)
	}
}

// Reserve mints the id an agent about to be started will have, so it can be
// told its id before it reports.
func (t *Tracker) Reserve() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.next++
	t.version++
	return "a" + strconv.FormatUint(t.next, 10)
}

// RememberLaunch attaches immutable retry inputs to the current launch only.
func (t *Tracker) RememberLaunch(pane mux.PaneID, run string, plan LaunchPlan) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if agent := t.onPane(pane); agent != nil && agent.Launch == run {
		agent.Plan = &plan
		if agent.Initiator == (Initiator{}) && len(agent.Labels) == 0 {
			agent.Initiator, agent.Labels = plan.Initiator, plan.Labels
		}
		t.version++
	}
	delete(t.expected, run)
}

// Retire forgets the run that was confirmed exited, without touching a replacement.
func (t *Tracker) Retire(id string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.agents[id] != nil {
		delete(t.agents, id)
		t.version++
	}
}

// Spawned records an agent of kind muxsy started in pane under a reserved
// id. It is unknown until its first report joins this record.
func (t *Tracker) Spawned(id string, kind Kind, pane mux.PaneID) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if agent := t.onPane(pane); agent != nil {
		delete(t.agents, agent.ID)
		// The agent starts before this call, so its first report may have
		// made a record already; it keeps what it learned, under this id.
		if agent.Kind == kind && (agent.Launch == "" || agent.Launch == id) {
			// The same agent under its reserved id: what was heard of it moves too.
			if before, ok := t.heard[agent.ID]; ok {
				delete(t.heard, agent.ID)
				t.heard[id] = before
			}
			agent.ID, agent.Launch = id, id
			t.agents[id] = agent
			t.version++
			return
		}
	}
	agent := &Agent{ID: id, Launch: id, Kind: kind, Pane: pane, State: Unknown, Source: Started, Since: t.now()}
	t.takeExpected(agent)
	t.agents[id] = agent
	t.version++
}

func (t *Tracker) onPane(pane mux.PaneID) *Agent {
	for _, agent := range t.agents {
		if agent.Pane == pane {
			return agent
		}
	}
	return nil
}

// Agents is a copy of every agent, in id order.
func (t *Tracker) Agents() []Agent {
	t.mu.Lock()
	defer t.mu.Unlock()
	listed := make([]Agent, 0, len(t.agents))
	for _, agent := range t.agents {
		listed = append(listed, copyAgent(agent))
	}
	slices.SortFunc(listed, func(a, b Agent) int { return compareIDs(a.ID, b.ID) })
	return listed
}

func compareIDs(a, b string) int {
	left, _ := strconv.ParseUint(strings.TrimPrefix(a, "a"), 10, 64)
	right, _ := strconv.ParseUint(strings.TrimPrefix(b, "a"), 10, 64)
	return cmp.Compare(left, right)
}

// OnPane is the agent in pane, if one is known.
func (t *Tracker) OnPane(pane mux.PaneID) (Agent, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if agent := t.onPane(pane); agent != nil {
		return copyAgent(agent), true
	}
	return Agent{}, false
}

// Get is the agent with id, if one is known.
func (t *Tracker) Get(id string) (Agent, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if agent, ok := t.agents[id]; ok {
		return copyAgent(agent), true
	}
	return Agent{}, false
}

// Identified is what a run takes from its durable agent.
type Identified struct {
	Identity  string
	Pinned    bool
	Initiator Initiator
	Labels    Labels
}

// Identify gives the run on pane its durable agent, when that run is still
// of kind on conversation, and reports whether the run changed. A run new
// to its agent takes the agent's pin, initiator and labels.
func (t *Tracker) Identify(pane mux.PaneID, kind Kind, conversation string, identified Identified) (string, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	agent := t.onPane(pane)
	if agent == nil || agent.Kind != kind || agent.Session != conversation {
		return "", false
	}
	hasOrigin := identified.Initiator != (Initiator{}) || len(identified.Labels) > 0
	if agent.Identity == identified.Identity {
		// An identity remembered before its launch was gets its origin from a later report.
		if !hasOrigin || (agent.Initiator == identified.Initiator && maps.Equal(agent.Labels, identified.Labels)) {
			return agent.ID, false
		}
		agent.Initiator, agent.Labels = identified.Initiator, identified.Labels
		t.version++
		return agent.ID, true
	}
	agent.Identity = identified.Identity
	if hasOrigin {
		agent.Initiator, agent.Labels = identified.Initiator, identified.Labels
	}
	if identified.Pinned {
		agent.Pinned = true
	}
	t.version++
	return agent.ID, true
}

// copyAgent is agent without slices or maps shared with the tracker.
func copyAgent(agent *Agent) Agent {
	copied := *agent
	copied.Turns, copied.Subagents, copied.Ended = slices.Clone(agent.Turns), slices.Clone(agent.Subagents), slices.Clone(agent.Ended)
	copied.Labels = maps.Clone(agent.Labels)
	return copied
}

// ErrNoSuchAgent is an agent the tracker no longer holds: its pane went, or
// its session was replaced, and its marks with it.
var ErrNoSuchAgent = errors.New("no such agent")

// Mark applies a person's action to agent id and returns the agent as it
// became. The change is saved with the agent.
func (t *Tracker) Mark(id string, action MarkAction, until, through time.Time) (Agent, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	agent, ok := t.agents[id]
	if !ok {
		return Agent{}, fmt.Errorf("%w: %s", ErrNoSuchAgent, id)
	}
	if err := agent.Mark(action, t.now(), until, through); err != nil {
		return Agent{}, err
	}
	t.version++
	return copyAgent(agent), nil
}

// MarkSeen marks every agent in panes seen now, as a person's switch to the
// session that holds them does, and reports whether any mark moved.
func (t *Tracker) MarkSeen(panes []mux.PaneID) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	now, changed := t.now(), false
	for _, agent := range t.agents {
		if slices.Contains(panes, agent.Pane) && agent.SeenAt.Before(now) {
			// A seen takes no argument that can be refused.
			_ = agent.Mark(MarkSeen, now, time.Time{}, time.Time{})
			changed = true
		}
	}
	if changed {
		t.version++
	}
	return changed
}

// Checks are how Reconcile looks at the machine.
type Checks struct {
	// Panes are the panes that exist; an agent's pane missing is forgotten.
	// Read is when they were listed: an agent that changed since, such as one
	// just started, may be in a pane the list predates, and is kept.
	Panes map[mux.PaneID]bool
	Dead  map[mux.PaneID]bool
	Read  time.Time
	// Alive reports whether a process runs.
	Alive func(pid int) bool
	// Screen captures a pane's screen, for an agent whose program reads it.
	Screen func(pane mux.PaneID) (string, bool)
	// View reads a pane's screen and cursor, for every agent that may block.
	View func(pane mux.PaneID) (mux.View, bool)
}

// Reconcile checks agents against what hooks cannot report: forgets those
// whose pane is gone, exits those whose process is, and has a ScreenWatcher
// read the screen of an agent whose program has one. It reports whether
// anything visible changed. The checks run without the lock, so a slow
// screen read holds up no report.
func (t *Tracker) Reconcile(checks Checks) bool {
	type finding struct {
		gone, dead    bool
		screen        *Screen
		view          *mux.View
		reportVersion uint64
	}
	looked := t.now()
	findings := make(map[string]finding)
	for _, agent := range t.Agents() {
		found := finding{reportVersion: agent.reportVersion}
		switch {
		case !checks.Panes[agent.Pane] && !agent.Since.After(checks.Read):
			found.gone = true
		case !checks.Panes[agent.Pane]:
		case checks.Dead[agent.Pane]:
			// A startup failure can precede the first report and its PID.
			found.dead = !agent.Since.After(checks.Read)
		case agent.PID != 0 && !checks.Alive(agent.PID):
			found.dead = true
		case agent.State != Exited:
			if watcher, ok := t.programs[agent.Kind].(ScreenWatcher); ok {
				if text, ok := checks.Screen(agent.Pane); ok {
					screen := watcher.ReadScreen(text)
					found.screen = &screen
				}
			}
			if mayBlock(agent.State) && checks.View != nil && looked.Sub(agent.LookedAt) >= lookEvery {
				if view, ok := checks.View(agent.Pane); ok {
					found.view = &view
				}
			}
		}
		findings[agent.ID+"\x00"+agent.Session] = found
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.now()
	changed := false
	for id, agent := range t.agents {
		found, ok := findings[id+"\x00"+agent.Session]
		if !ok || found.reportVersion != agent.reportVersion {
			continue
		}
		switch {
		case found.gone:
			delete(t.agents, id)
			changed = true
		case found.dead:
			changed = agent.Exit(now) || changed
		case found.screen != nil:
			starts, ended := agent.Starts, agent.TurnsEnded
			// SAFETY: a screen is read only for a program that is a ScreenWatcher.
			if t.programs[agent.Kind].(ScreenWatcher).ApplyScreen(agent, *found.screen, now) {
				if agent.Starts != starts || agent.TurnsEnded != ended {
					agent.recordActivity(starts, ended, now)
				}
				changed = true
			}
		}
		if found.view != nil && mayBlock(agent.State) {
			agent.LookedAt = looked
			changed = agent.Look(t.programs[agent.Kind], *found.view, looked, now) || changed
		}
	}
	if changed {
		t.version++
	}
	return changed
}

// mayBlock reports whether an agent in state is one Look reads: one
// waiting on a report, or exited, is not.
func mayBlock(state State) bool {
	return state == Working || state == Settled || state == Unknown || state == Blocked
}

// lookEvery spaces the looks at one agent's screen, a multiplexer call each, far
// inside BlockedAfter.
var lookEvery = pace.Of(time.Second)

// ReadNow applies what a screen-followed agent shows after an input changed its
// screen, so the caller does not answer with the state from before it.
func (t *Tracker) ReadNow(id, screen string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	agent, ok := t.agents[id]
	if !ok || agent.State == Exited {
		return
	}
	watcher, ok := t.programs[agent.Kind].(ScreenWatcher)
	if !ok {
		return
	}
	starts, ended, now := agent.Starts, agent.TurnsEnded, t.now()
	seen := watcher.ReadScreen(screen)
	// A poll keeps a busy screen blocked, as a frozen spinner is; one an
	// answer just changed is no longer asking.
	answered := agent.State == Blocked && seen.Busy
	if answered {
		agent.unblock()
		agent.Source, agent.Since = ScreenSource, now
	}
	if !watcher.ApplyScreen(agent, seen, now) && !answered {
		return
	}
	if agent.Starts != starts || agent.TurnsEnded != ended {
		agent.recordActivity(starts, ended, now)
	}
	t.version++
}

// Typing and Typed bracket an input to the agent with id; see Agent.Typing.
func (t *Tracker) Typing(id string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if agent, ok := t.agents[id]; ok {
		agent.Typing()
	}
}

func (t *Tracker) Typed(id, hash string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if agent, ok := t.agents[id]; ok {
		agent.Typed(hash, t.now())
	}
}

// Baseline records the notices already on a new agent's screen, when its
// program watches the screen, so only a later one counts against its turn.
func (t *Tracker) Baseline(pane mux.PaneID, text string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	agent := t.onPane(pane)
	if agent == nil {
		return
	}
	if watcher, ok := t.programs[agent.Kind].(ScreenWatcher); ok {
		agent.Interrupts = watcher.ReadScreen(text).Notices
	}
}

// Program is the program of the agent with id, for what only it knows.
func (t *Tracker) Program(id string) (Program, bool) {
	agent, ok := t.Get(id)
	if !ok {
		return nil, false
	}
	program, ok := t.programs[agent.Kind]
	return program, ok
}

// Knows reports whether kind is a program the tracker folds reports in for.
func (t *Tracker) Knows(kind Kind) bool {
	_, ok := t.programs[kind]
	return ok
}

// Snapshot is the agents as they stood at one version, to persist.
type Snapshot struct {
	Agents  map[string]Agent
	Next    uint64
	Version uint64
}

// Unsaved returns the agents to persist, unless the last one Saved records
// is current.
func (t *Tracker) Unsaved() (Snapshot, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.version == t.saved {
		return Snapshot{}, false
	}
	snapshot := Snapshot{Agents: make(map[string]Agent, len(t.agents)), Next: t.next, Version: t.version}
	for id, agent := range t.agents {
		snapshot.Agents[id] = copyAgent(agent)
	}
	return snapshot, true
}

// Saved records that snapshot was written; a failed write is not recorded,
// so the next Unsaved offers the agents again.
func (t *Tracker) Saved(snapshot Snapshot) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.saved = max(t.saved, snapshot.Version)
}

// Validate checks a saved agent, so a damaged state file is refused.
func Validate(id string, agent Agent, next uint64) error {
	number, err := strconv.ParseUint(strings.TrimPrefix(id, "a"), 10, 64)
	if !strings.HasPrefix(id, "a") || err != nil || number == 0 || number > next {
		return fmt.Errorf("agent id %q is not one this store minted", id)
	}
	if agent.Kind == "" || agent.Pane == "" {
		return fmt.Errorf("agent %q has no kind or pane", id)
	}
	return nil
}
