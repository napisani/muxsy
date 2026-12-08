package agents_test

import (
	"testing"
	"time"

	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/claude"
	"github.com/napisani/muxsy/internal/agents/kinds"
	"github.com/napisani/muxsy/internal/mux"
)

func kindsOf(changes []agents.Change) []agents.ChangeKind {
	listed := make([]agents.ChangeKind, len(changes))
	for index, change := range changes {
		listed[index] = change.Kind
	}
	return listed
}

func TestChangesReportATurnEndingOnceAndNotAFreshSession(t *testing.T) {
	tracker := newTracker()
	tracker.Observe(agents.Event{Agent: claude.Kind, Session: "s1", Pane: "%1", Event: "SessionStart", Detail: "startup"})
	if changes := tracker.Changes(); len(changes) != 0 {
		t.Fatalf("a fresh session reported %v", kindsOf(changes))
	}
	tracker.Observe(agents.Event{Agent: claude.Kind, Session: "s1", Pane: "%1", Event: "UserPromptSubmit", Turn: "p1"})
	tracker.Observe(agents.Event{Agent: claude.Kind, Session: "s1", Pane: "%1", Event: "Stop", Turn: "p1"})
	changes := tracker.Changes()
	if len(changes) != 1 || changes[0].Kind != agents.SettledChange || changes[0].Agent.Outcome != agents.OK || changes[0].Agent.Pane != "%1" {
		t.Fatalf("changes=%+v", changes)
	}
	if again := tracker.Changes(); len(again) != 0 {
		t.Fatalf("reported twice: %v", kindsOf(again))
	}
}

func TestChangesReportEachTurnEvenWhenTwoEndBetweenCalls(t *testing.T) {
	tracker := newTracker()
	for _, turn := range []string{"p1", "p2"} {
		tracker.Observe(agents.Event{Agent: claude.Kind, Session: "s1", Pane: "%1", Event: "UserPromptSubmit", Turn: turn})
		tracker.Observe(agents.Event{Agent: claude.Kind, Session: "s1", Pane: "%1", Event: "Stop", Turn: turn})
	}
	if changes := tracker.Changes(); len(changes) != 1 || changes[0].Kind != agents.SettledChange {
		t.Fatalf("changes=%v", kindsOf(changes))
	}
}

func TestChangesReportAQuestionOncePerWait(t *testing.T) {
	tracker := newTracker()
	tracker.Observe(agents.Event{Agent: claude.Kind, Session: "s1", Pane: "%1", Event: "UserPromptSubmit", Turn: "p1"})
	tracker.Changes()
	tracker.Observe(agents.Event{Agent: claude.Kind, Session: "s1", Pane: "%1", Event: "PermissionRequest", Tool: "Bash"})
	if changes := tracker.Changes(); len(changes) != 1 || changes[0].Kind != agents.AskedChange || changes[0].Agent.State != agents.AwaitingApproval {
		t.Fatalf("changes=%+v", changes)
	}
	tracker.Observe(agents.Event{Agent: claude.Kind, Session: "s1", Pane: "%1", Event: "Notification", Detail: "permission_prompt"})
	if changes := tracker.Changes(); len(changes) != 0 {
		t.Fatalf("the same wait reported again: %v", kindsOf(changes))
	}
	tracker.Observe(agents.Event{Agent: claude.Kind, Session: "s1", Pane: "%1", Event: "PostToolUse", Tool: "Bash"})
	tracker.Changes()
	tracker.Observe(agents.Event{Agent: claude.Kind, Session: "s1", Pane: "%1", Event: "PermissionRequest", Tool: "Bash"})
	if changes := tracker.Changes(); len(changes) != 1 || changes[0].Kind != agents.AskedChange {
		t.Fatalf("a second wait: %v", kindsOf(changes))
	}
}

func TestChangesReportAnExitAndAnAgentWhosePaneIsGone(t *testing.T) {
	tracker := newTracker()
	tracker.Observe(agents.Event{Agent: claude.Kind, Session: "s1", Pane: "%1", PID: 100, Event: "UserPromptSubmit", Turn: "p1"})
	tracker.Observe(agents.Event{Agent: claude.Kind, Session: "s2", Pane: "%2", PID: 200, Event: "UserPromptSubmit", Turn: "p1"})
	tracker.Changes()
	tracker.Reconcile(agents.Checks{
		Panes:  map[mux.PaneID]bool{"%1": true},
		Read:   at,
		Alive:  func(pid int) bool { return pid != 100 },
		Screen: func(mux.PaneID) (string, bool) { return "", false },
	})
	changes := tracker.Changes()
	if len(changes) != 2 || changes[0].Kind != agents.ExitedChange || changes[1].Kind != agents.ExitedChange {
		t.Fatalf("changes=%+v", changes)
	}
	if gone := changes[1].Agent; gone.ID != "a2" || gone.Kind != claude.Kind || gone.Pane != "%2" {
		t.Fatalf("the gone agent is not named: %+v", gone)
	}
	if again := tracker.Changes(); len(again) != 0 {
		t.Fatalf("reported twice: %v", kindsOf(again))
	}
}

func TestChangesSayNothingOfWhatRestoredAgentsDidBeforeARestart(t *testing.T) {
	saved := map[string]agents.Agent{
		"a1": {Kind: claude.Kind, Session: "s1", Pane: "%1", State: agents.Settled, Outcome: agents.OK, Settles: 3},
		"a2": {Kind: claude.Kind, Session: "s2", Pane: "%2", State: agents.AwaitingInput},
	}
	tracker := agents.NewTracker(kinds.All(), saved, 2, func() time.Time { return at })
	if changes := tracker.Changes(); len(changes) != 0 {
		t.Fatalf("changes=%v", kindsOf(changes))
	}
}

func TestChangesFollowAStartedAgentUnderItsReservedID(t *testing.T) {
	tracker := newTracker()
	id := tracker.Reserve()
	tracker.Observe(agents.Event{Agent: claude.Kind, Session: "s1", Pane: "%1", Event: "SessionStart", Detail: "startup"})
	tracker.Changes()
	tracker.Spawned(id, claude.Kind, "%1")
	if changes := tracker.Changes(); len(changes) != 0 {
		t.Fatalf("a renamed agent was reported: %+v", changes)
	}
}

func TestChangesReportATurnThatEndedThoughTheNextHasBegun(t *testing.T) {
	tracker := newTracker()
	tracker.Observe(agents.Event{Agent: claude.Kind, Session: "s1", Pane: "%1", Event: "SessionStart", Detail: "startup"})
	tracker.Changes()
	tracker.Observe(agents.Event{Agent: claude.Kind, Session: "s1", Pane: "%1", Event: "UserPromptSubmit", Turn: "p1"})
	tracker.Observe(agents.Event{Agent: claude.Kind, Session: "s1", Pane: "%1", Event: "Stop", Turn: "p1"})
	tracker.Observe(agents.Event{Agent: claude.Kind, Session: "s1", Pane: "%1", Event: "UserPromptSubmit", Turn: "p2"})
	changes := tracker.Changes()
	if len(changes) != 1 || changes[0].Kind != agents.SettledChange || changes[0].Agent.Outcome != agents.OK {
		t.Fatalf("changes=%+v", changes)
	}
}
