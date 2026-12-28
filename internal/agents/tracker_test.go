package agents_test

import (
	"errors"
	"testing"
	"time"

	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/agentstest"
	"github.com/napisani/muxsy/internal/agents/claude"
	"github.com/napisani/muxsy/internal/agents/codex"
	"github.com/napisani/muxsy/internal/agents/kinds"
	"github.com/napisani/muxsy/internal/agents/pi"
	"github.com/napisani/muxsy/internal/mux"
)

var at = agentstest.At

func newTracker() *agents.Tracker {
	return agents.NewTracker(kinds.All(), nil, 0, func() time.Time { return at })
}

func TestSelectionReportsCannotMoveOrReplaceARun(t *testing.T) {
	tracker := newTracker()
	event := agents.Event{Agent: pi.Kind, Pane: "%1", Session: "s", PID: 23, Event: agents.SelectionEvent,
		Selection: agents.Tuning{Model: "provider/one", Effort: "high"}}
	if tracker.Observe(event) != agents.ReportIgnored {
		t.Fatal("a selection created a run")
	}
	start := event
	start.Event = "session_start"
	tracker.Observe(start)
	tracker.Changes()
	event.Selection = agents.Tuning{Model: "provider/two"}
	if tracker.Observe(event) != agents.ReportChanged || tracker.Observe(event) != agents.ReportUnchanged {
		t.Fatal("a selection change should be published once")
	}
	for _, stale := range []agents.Event{
		{
			Agent:   pi.Kind,
			Session: "previous",
			PID:     23,
		},
		{
			Agent:   pi.Kind,
			Session: "s",
			PID:     42,
		},
		{
			Agent:   claude.Kind,
			Session: "s",
			PID:     23,
		},
	} {
		stale.Pane, stale.Event, stale.Selection = event.Pane, event.Event, start.Selection
		if tracker.Observe(stale) != agents.ReportIgnored {
			t.Fatal("accepted stale selection", stale)
		}
	}
	got := tracker.Agents()[0]
	if got.Selection != event.Selection || got.Starts != 0 || got.Settles != 1 || len(tracker.Changes()) != 0 {
		t.Fatalf("after selection change: %+v", got)
	}
	start.Session, start.Selection = "fresh", agents.Tuning{}
	tracker.Observe(start)
	if got := tracker.Agents()[0]; got.Selection != (agents.Tuning{}) || !got.SelectionSince.IsZero() {
		t.Fatalf("new run inherited selection: %+v", got)
	}
}

func TestResourceReportsNeverCreateOrReopenTurns(t *testing.T) {
	tracker := newTracker()
	ms := int64(0)
	event := agents.Event{Agent: pi.Kind, Pane: "%1", Session: "s", PID: 22, Event: agents.ResourceEvent,
		Resources: agents.ResourceReport{Request: true, Usage: agents.Tokens{Input: 15}, DurationMS: &ms}}
	if tracker.Observe(event) != agents.ReportIgnored {
		t.Fatal("created a run")
	}
	start := event
	start.Event = "session_start"
	start.Resources = agents.ResourceReport{Window: 1000, Used: 345}
	tracker.Observe(start)
	a := tracker.Agents()[0]
	if a.Resources.Used != 345 {
		t.Fatal(a.Resources)
	}
	a.State = agents.Blocked
	restored := agents.NewTracker(kinds.All(), map[string]agents.Agent{a.ID: a}, 1, func() time.Time { return at.Add(time.Minute) })
	if restored.Observe(event) != agents.ReportChanged {
		t.Fatal("dropped resource sample")
	}
	got := restored.Agents()[0]
	if !got.Resources.Timed || got.Resources.Usage.Input != 15 || got.Resources.Window != 0 || !got.Restored || got.Activity != a.Activity || got.State != agents.Blocked || got.Since != a.Since || got.TurnsEnded != a.TurnsEnded || len(restored.Changes()) != 0 {
		t.Fatalf("resource changed lifecycle: %+v", got)
	}
	event.Resources = agents.ResourceReport{Request: true}
	restored.Observe(event)
	if got := restored.Agents()[0].Resources; got.Timed || got.Usage.Input != 0 {
		t.Fatal("carried over a previous request", got)
	}
	event.Resources = agents.ResourceReport{Compacted: true}
	tracker.Observe(event)
	if got := tracker.Agents()[0].Resources; got.CompactedAt != at || got.Window != 0 {
		t.Fatal(got)
	}
	event.PID++
	if tracker.Observe(event) != agents.ReportIgnored {
		t.Fatal("accepted stale process")
	}
}

func TestSelectionPreservesABlockAndStateAge(t *testing.T) {
	agent := agents.Agent{State: agents.Blocked, Unblocked: agents.Working, Since: at, ScreenSince: at, Source: agents.ScreenSource, Restored: true}
	event := agents.Event{Event: agents.SelectionEvent, Selection: agents.Tuning{Model: "provider/id", Effort: "off"}}
	now := at.Add(time.Minute)
	if !agent.Apply(pi.Program{}, event, now) || agent.Selection != event.Selection || agent.SelectionSince != now ||
		agent.State != agents.Blocked || agent.Unblocked != agents.Working || !agent.Restored ||
		agent.Source != agents.ScreenSource || agent.Since != at || agent.ScreenSince != at {
		t.Fatalf("selection disturbed block: %+v", agent)
	}
}

func TestOneAgentPerPaneAndANewSessionReplacesIt(t *testing.T) {
	tracker := newTracker()
	if observation := tracker.Observe(agents.Event{Agent: claude.Kind, Session: "s1", Pane: "%1", Event: "SessionStart", Detail: "startup"}); observation != agents.ReportCreated {
		t.Fatalf("observation=%v", observation)
	}
	if observation := tracker.Observe(agents.Event{Agent: claude.Kind, Session: "s1", Pane: "%1", Event: "UserPromptSubmit", Turn: "p1"}); observation == agents.ReportCreated {
		t.Fatal("the same agent was made again")
	}
	tracker.Observe(agents.Event{Agent: codex.Kind, Session: "c1", Pane: "%2", Event: "UserPromptSubmit", Turn: "t1"})
	tracker.Observe(agents.Event{Agent: pi.Kind, Session: "x", Pane: "%1", Event: "session_start"})
	listed := tracker.Agents()
	if len(listed) != 2 || listed[0].ID != "a2" || listed[1].ID != "a3" || listed[1].Kind != pi.Kind || listed[0].State != agents.Working {
		t.Fatalf("agents=%+v", listed)
	}
}

func TestReconcileForgetsGonePanesExitsDeadProcessesAndReadsClaudesScreen(t *testing.T) {
	tracker := newTracker()
	tracker.Observe(agents.Event{Agent: claude.Kind, Session: "s1", Pane: "%1", PID: 100, Event: "UserPromptSubmit", Turn: "p1"})
	tracker.Observe(agents.Event{Agent: codex.Kind, Session: "c1", Pane: "%2", PID: 200, Event: "UserPromptSubmit", Turn: "t1"})
	tracker.Observe(agents.Event{Agent: pi.Kind, Session: "x", Pane: "%3", PID: 300, Event: "agent_start", Turn: "1"})
	checks := agents.Checks{
		Panes:  map[mux.PaneID]bool{"%1": true, "%2": true},
		Read:   at,
		Alive:  func(pid int) bool { return pid != 200 },
		Screen: func(mux.PaneID) (string, bool) { return "esc to interrupt\n" + claude.InterruptNotice, true },
	}
	if !tracker.Reconcile(checks) {
		t.Fatal("nothing changed")
	}
	states := map[mux.PaneID]agents.Agent{}
	for _, agent := range tracker.Agents() {
		states[agent.Pane] = agent
	}
	if len(states) != 2 || states["%2"].State != agents.Exited || states["%2"].Source != agents.Liveness {
		t.Fatalf("agents=%+v", states)
	}
	if claude := states["%1"]; claude.State != agents.Settled || claude.Outcome != agents.Aborted || claude.Source != agents.ScreenSource {
		t.Fatalf("claude=%+v", claude)
	}
	if tracker.Reconcile(checks) {
		t.Fatal("a second pass changed something")
	}
}

func TestDeadPaneBeforeFirstReportExitsOnlyItsLaunch(t *testing.T) {
	tracker := newTracker()
	id := tracker.Reserve()
	tracker.Spawned(id, pi.Kind, "%2")
	checks := agents.Checks{Read: at.Add(-time.Second), Panes: map[mux.PaneID]bool{"%2": true}, Dead: map[mux.PaneID]bool{"%2": true}}
	if tracker.Reconcile(checks) {
		t.Fatal("a stale pane read exited a new launch")
	}
	checks.Read = at
	if !tracker.Reconcile(checks) {
		t.Fatal("the pane died without a PID report")
	}
	if run, ok := tracker.Get(id); !ok || run.State != agents.Exited || run.Source != agents.Liveness {
		t.Fatalf("run=%+v", run)
	}
	if tracker.Reconcile(checks) {
		t.Fatal("duplicate exit")
	}
}

func TestUnmanagedReopenStartsAFreshRunInTheSamePane(t *testing.T) {
	tracker := newTracker()
	event := agents.Event{Agent: pi.Kind, Pane: "%1", Session: "saved", PID: 11, Event: "session_start"}
	tracker.Observe(event)
	before := stateOf(t, tracker)
	tracker.Observe(agents.Event{Agent: pi.Kind, Pane: "%1", Session: "saved", PID: 11, Event: agents.ResourceEvent,
		Selection: agents.Tuning{Model: "old"}, Resources: agents.ResourceReport{Compacted: true}})
	event.Event = "session_shutdown"
	tracker.Observe(event)
	event.Event, event.PID = "session_start", 12
	if tracker.Observe(event) != agents.ReportCreated {
		t.Fatal("reopened conversation reused the exited run")
	}
	after := stateOf(t, tracker)
	if after.ID == before.ID || after.Selection.Model != "" || !after.Resources.CompactedAt.IsZero() || after.Settles != 1 {
		t.Fatalf("reopened: %+v", after)
	}
}

func TestObservationsDoNotInvalidateScreenChecks(t *testing.T) {
	tracker := newTracker()
	event := agents.Event{Agent: claude.Kind, Pane: "%1", Session: "s", Event: "UserPromptSubmit", Turn: "first"}
	tracker.Observe(event)
	event.Event, event.Selection.Model = agents.SelectionEvent, "one"
	tracker.Reconcile(agents.Checks{
		Panes: map[mux.PaneID]bool{"%1": true},
		Read:  at,
		Screen: func(mux.PaneID) (string, bool) {
			tracker.Observe(event)
			return claude.InterruptNotice, true
		},
	})
	if got := stateOf(t, tracker); got.Outcome != agents.Aborted || got.Selection.Model != "one" {
		t.Fatalf("lost a concurrent observation or interrupt: %+v", got)
	}
	snapshot, _ := tracker.Unsaved()
	tracker.Saved(snapshot)
	tracker.Observe(event)
	if _, changed := tracker.Unsaved(); changed {
		t.Fatal("an identical selection dirtied the saved state")
	}
}

func TestAnOldScreenCannotSettleANewTurn(t *testing.T) {
	tracker := newTracker()
	event := agents.Event{Agent: claude.Kind, Session: "s1", Pane: "%1", Event: "UserPromptSubmit", Turn: "first"}
	tracker.Observe(event)
	tracker.Reconcile(agents.Checks{
		Panes: map[mux.PaneID]bool{"%1": true},
		Read:  at,
		Screen: func(mux.PaneID) (string, bool) {
			event.Event = "Stop"
			tracker.Observe(event)
			event.Event, event.Turn = "UserPromptSubmit", "second"
			tracker.Observe(event)
			return claude.InterruptNotice, true
		},
	})
	if got := stateOf(t, tracker); got.State != agents.Working || len(got.Turns) != 1 || got.Turns[0] != "second" {
		t.Fatalf("the old screen changed the second turn: %+v", got)
	}
}

func TestAnOldPIDCheckCannotExitAnAgentThatReportedANewPID(t *testing.T) {
	tracker := newTracker()
	event := agents.Event{Agent: claude.Kind, Session: "s1", Pane: "%1", PID: 100, Event: "UserPromptSubmit", Turn: "first"}
	tracker.Observe(event)
	tracker.Reconcile(agents.Checks{
		Panes: map[mux.PaneID]bool{"%1": true},
		Read:  at,
		Alive: func(int) bool {
			event.PID, event.Event = 200, "PreToolUse"
			tracker.Observe(event)
			return false
		},
	})
	if got := stateOf(t, tracker); got.PID != 200 || got.State != agents.Working {
		t.Fatalf("the old PID check exited the current process: %+v", got)
	}
}

func TestSavedAgentsComeBackRestoredUntilTheyReport(t *testing.T) {
	tracker := newTracker()
	tracker.Observe(agents.Event{Agent: claude.Kind, Session: "s1", Pane: "%1", Event: "UserPromptSubmit", Turn: "p1"})
	snapshot, ok := tracker.Unsaved()
	if !ok || snapshot.Next != 1 || len(snapshot.Agents) != 1 {
		t.Fatalf("snapshot=%+v ok=%v", snapshot, ok)
	}
	if _, again := tracker.Unsaved(); !again {
		t.Fatal("a snapshot never saved was not offered again")
	}
	snapshot.Agents["a1"].Turns[0] = "changed"
	if tracker.Agents()[0].Turns[0] != "p1" {
		t.Fatal("a snapshot shares its turns with the tracker")
	}
	tracker.Saved(snapshot)
	if _, again := tracker.Unsaved(); again {
		t.Fatal("offered again after it was saved")
	}
	snapshot.Agents["a1"] = agents.Agent{Kind: claude.Kind, Pane: "%1", Session: "s1", State: agents.Working, Turns: []string{"p1"}}
	resumed := agents.NewTracker(kinds.All(), snapshot.Agents, snapshot.Next, func() time.Time { return at })
	if agent := resumed.Agents()[0]; !agent.Restored || agent.State != agents.Working || agent.ID != "a1" {
		t.Fatalf("restored=%+v", agent)
	}
	if observation := resumed.Observe(agents.Event{Agent: claude.Kind, Session: "s1", Pane: "%1", Event: "PreToolUse", Turn: "p1", Tool: "Bash"}); observation != agents.ReportChanged {
		t.Fatal("confirming a restored agent changed nothing visible")
	}
	resumed.Observe(agents.Event{Agent: claude.Kind, Session: "s1", Pane: "%1", Event: "Stop", Turn: "p1"})
	if agent := resumed.Agents()[0]; agent.Restored || agent.State != agents.Settled {
		t.Fatalf("after a report=%+v", agent)
	}
	if err := agents.Validate("a9", agents.Agent{Kind: claude.Kind, Pane: "%1"}, 1); err == nil {
		t.Fatal("an id past the counter was accepted")
	}
}

func TestAReportFromAnUnknownProgramChangesNothing(t *testing.T) {
	tracker := newTracker()
	if observation := tracker.Observe(agents.Event{Agent: "vim", Session: "s", Pane: "%1", Event: "Stop"}); observation != agents.ReportIgnored || len(tracker.Agents()) != 0 {
		t.Fatalf("observation=%v agents=%+v", observation, tracker.Agents())
	}
}

func TestAStartedAgentKeepsItsReservedIDWhenItFirstReports(t *testing.T) {
	tracker := newTracker()
	tracker.Observe(agents.Event{Agent: claude.Kind, Session: "s1", Pane: "%1", Event: "SessionStart", Detail: "startup"})
	id := tracker.Reserve()
	if id != "a2" {
		t.Fatalf("id=%q", id)
	}
	tracker.Spawned(id, codex.Kind, "%2")
	if agent, _ := tracker.Get(id); agent.State != agents.Unknown || agent.Source != agents.Started || agent.Session != "" {
		t.Fatalf("started=%+v", agent)
	}
	if observation := tracker.Observe(agents.Event{Agent: codex.Kind, Session: "c9", Pane: "%2", Event: "UserPromptSubmit", Turn: "t1"}); observation == agents.ReportCreated {
		t.Fatal("the first report made a new agent")
	}
	if agent, ok := tracker.Get(id); !ok || agent.Session != "c9" || agent.State != agents.Working || agent.Starts != 1 {
		t.Fatalf("after its first report=%+v", agent)
	}
	// Another program in that pane is another agent.
	if observation := tracker.Observe(agents.Event{Agent: pi.Kind, Session: "x", Pane: "%2", Event: "session_start"}); observation != agents.ReportCreated {
		t.Fatal("a different program took over the started agent's record")
	}
}

func TestATaggedOldReportCannotReplaceAnUnmanagedSuccessor(t *testing.T) {
	tracker := newTracker()
	id := tracker.Reserve()
	tracker.Spawned(id, claude.Kind, "%1")
	old := agents.Event{Agent: claude.Kind, Run: id, Session: "first", Pane: "%1", Event: "SessionStart", Detail: "startup"}
	tracker.Observe(old)
	tracker.Observe(agents.Event{Agent: pi.Kind, Session: "other", Pane: "%1", Event: "session_start"})
	old.Event = "Stop"
	if got := tracker.Observe(old); got != agents.ReportIgnored {
		t.Fatalf("old launch took back an unmanaged agent's pane: %+v", tracker.Agents())
	}
}

func TestAReportBeforeTheSpawnIsRecordedKeepsWhatItSaid(t *testing.T) {
	tracker := newTracker()
	id := tracker.Reserve()
	// The agent started and reported before Spawned ran.
	tracker.Observe(agents.Event{Agent: claude.Kind, Session: "s1", Pane: "%7", Event: "SessionStart", Detail: "startup"})
	tracker.Spawned(id, claude.Kind, "%7")
	list := tracker.Agents()
	if len(list) != 1 || list[0].ID != id || list[0].Session != "s1" || list[0].State != agents.Settled || list[0].Source != agents.Hook {
		t.Fatalf("agents=%+v", list)
	}
}

func TestReconcileKeepsAnAgentStartedAfterThePanesWereListed(t *testing.T) {
	now := at
	tracker := agents.NewTracker(kinds.All(), nil, 0, func() time.Time { return now })
	checks := agents.Checks{
		Panes:  map[mux.PaneID]bool{},
		Read:   at,
		Alive:  func(int) bool { return true },
		Screen: func(mux.PaneID) (string, bool) { return "", false },
	}
	now = at.Add(time.Second)
	id := tracker.Reserve()
	tracker.Spawned(id, claude.Kind, "%9")
	tracker.Reconcile(checks)
	if _, ok := tracker.Get(id); !ok {
		t.Fatal("an agent started after the panes were listed was forgotten")
	}
	checks.Read = now
	tracker.Reconcile(checks)
	if _, ok := tracker.Get(id); ok {
		t.Fatal("an agent whose pane a later list lacks was kept")
	}
}

// clocked is a tracker whose clock the test moves.
func clocked(saved map[string]agents.Agent, next uint64) (*agents.Tracker, *time.Time) {
	now := at
	return agents.NewTracker(kinds.All(), saved, next, func() time.Time { return now }), &now
}

func TestMarksAreSavedWithTheAgentAndGoWithItsRecord(t *testing.T) {
	tracker, now := clocked(nil, 0)
	tracker.Observe(agents.Event{Agent: claude.Kind, Session: "s1", Pane: "%1", Event: "SessionStart", Detail: "startup"})
	if first, ok := tracker.Unsaved(); ok {
		tracker.Saved(first)
	}
	*now = at.Add(time.Minute)
	marked, err := tracker.Mark("a1", agents.MarkPin, time.Time{}, time.Time{})
	if err != nil || !marked.Pinned {
		t.Fatalf("marked=%+v err=%v", marked, err)
	}
	snapshot, ok := tracker.Unsaved()
	if !ok || !snapshot.Agents["a1"].Pinned {
		t.Fatalf("a mark was not offered to be saved: ok=%v %+v", ok, snapshot.Agents)
	}
	tracker.Saved(snapshot)
	if _, ok := tracker.Unsaved(); ok {
		t.Fatal("nothing changed since the save")
	}

	resumed, _ := clocked(snapshot.Agents, snapshot.Next)
	if got, ok := resumed.Get("a1"); !ok || !got.Pinned {
		t.Fatalf("a restart lost the mark: %+v", got)
	}

	// A new session in the pane is a new record, and starts unmarked.
	tracker.Observe(agents.Event{Agent: claude.Kind, Session: "s2", Pane: "%1", Event: "SessionStart", Detail: "startup"})
	if _, err := tracker.Mark("a1", agents.MarkSeen, time.Time{}, time.Time{}); !errors.Is(err, agents.ErrNoSuchAgent) {
		t.Fatalf("the replaced agent: %v", err)
	}
	if got, ok := tracker.OnPane("%1"); !ok || got.Pinned || got.ID != "a2" {
		t.Fatalf("the new agent: %+v", got)
	}
	if _, err := tracker.Mark("a2", "archive", time.Time{}, time.Time{}); !errors.Is(err, agents.ErrBadMark) {
		t.Fatalf("a bad action: %v", err)
	}
}

func TestAnAgentMuxsyStartedKeepsItsMarksWhenItFirstReports(t *testing.T) {
	tracker, _ := clocked(nil, 0)
	id := tracker.Reserve()
	tracker.Spawned(id, claude.Kind, "%1")
	if _, err := tracker.Mark(id, agents.MarkPin, time.Time{}, time.Time{}); err != nil {
		t.Fatal(err)
	}
	tracker.Observe(agents.Event{Agent: claude.Kind, Session: "s1", Pane: "%1", Event: "SessionStart", Detail: "startup"})
	if got, ok := tracker.Get(id); !ok || !got.Pinned || got.Session != "s1" {
		t.Fatalf("the first report replaced the agent: %+v ok=%v", got, ok)
	}
}

func TestASwitchMarksSeenOnlyTheAgentsInItsPanes(t *testing.T) {
	tracker, now := clocked(nil, 0)
	for _, pane := range []mux.PaneID{"%1", "%2"} {
		tracker.Observe(agents.Event{Agent: claude.Kind, Session: "s" + string(pane), Pane: pane, Event: "UserPromptSubmit", Turn: "p1"})
		tracker.Observe(agents.Event{Agent: claude.Kind, Session: "s" + string(pane), Pane: pane, Event: "Stop", Turn: "p1"})
	}
	*now = at.Add(time.Minute)
	if !tracker.MarkSeen([]mux.PaneID{"%1"}) {
		t.Fatal("nothing was marked")
	}
	if tracker.MarkSeen([]mux.PaneID{"%1"}) {
		t.Fatal("a second look at the same moment changed something")
	}
	first, _ := tracker.OnPane("%1")
	second, _ := tracker.OnPane("%2")
	if got := first.Attention(*now); got.Status != agents.StatusIdle {
		t.Fatalf("the agent in the switched pane: %+v", got)
	}
	if got := second.Attention(*now); got.Status != agents.StatusUnread {
		t.Fatalf("an agent in another pane: %+v", got)
	}
}

// A run's first report can come before its launch is remembered: the run
// has its launch's origin from that report on, and an identity's origin, once
// it has one, wins.
func TestARunReportedBeforeItsLaunchHasItsOriginFromTheStart(t *testing.T) {
	tracker := newTracker()
	run := tracker.Reserve()
	lead := agents.Initiator{Kind: agents.ByAgent, ID: "g9"}
	tracker.Expect(run, lead, agents.Labels{"job": "x"})
	tracker.Observe(agents.Event{Run: run, Agent: claude.Kind, Session: "s1", Pane: "%1", Event: "SessionStart", Detail: "startup"})
	if got, _ := tracker.OnPane("%1"); got.Initiator != lead || got.Labels["job"] != "x" {
		t.Fatalf("after the first report: %+v", got)
	}
	tracker.Spawned(run, claude.Kind, "%1")
	if _, changed := tracker.Identify("%1", claude.Kind, "s1", agents.Identified{Identity: "g1"}); !changed {
		t.Fatal("the run took no identity")
	}
	tracker.RememberLaunch("%1", run, agents.LaunchPlan{Dir: "/w", Initiator: lead, Labels: agents.Labels{"job": "x"}})
	if got, _ := tracker.Get(run); got.Initiator != lead || got.Labels["job"] != "x" || got.Identity != "g1" {
		t.Fatalf("after the launch: %+v", got)
	}
	if _, changed := tracker.Identify("%1", claude.Kind, "s1", agents.Identified{Identity: "g1", Initiator: lead, Labels: agents.Labels{"job": "x"}}); changed {
		t.Fatal("the same origin counted as a change")
	}
	other := agents.Initiator{Kind: agents.ByPerson}
	if _, changed := tracker.Identify("%1", claude.Kind, "s1", agents.Identified{Identity: "g1", Initiator: other}); !changed {
		t.Fatal("the identity's origin did not reach its run")
	}
	if got, _ := tracker.Get(run); got.Initiator != other || got.Labels != nil {
		t.Fatalf("after the identity: %+v", got)
	}
}
