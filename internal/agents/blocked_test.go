package agents_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/claude"
	"github.com/napisani/muxsy/internal/agents/codex"
	"github.com/napisani/muxsy/internal/agents/kinds"
	"github.com/napisani/muxsy/internal/agents/pi"
	"github.com/napisani/muxsy/internal/mux"
)

// clock is a tracker's time, which a test moves.
type clock struct{ now time.Time }

func (c *clock) at() time.Time { return c.now }

func (c *clock) pass(d time.Duration) { c.now = c.now.Add(d) }

// recorded is a screen the agent of kind was recorded drawing.
func recorded(t *testing.T, kind agents.Kind, name string) mux.View {
	t.Helper()
	screen, err := os.ReadFile(filepath.Join(string(kind), "testdata", name+".txt"))
	if err != nil {
		t.Fatal(err)
	}
	cursor, err := os.ReadFile(filepath.Join(string(kind), "testdata", name+".cursor"))
	if err != nil {
		t.Fatal(err)
	}
	var x, y int
	if _, err := fmt.Sscan(string(cursor), &x, &y); err != nil {
		t.Fatal(err)
	}
	return mux.ParseView(string(screen), x, y)
}

// screens is a pane showing view, which a test replaces.
type screens struct{ view mux.View }

func (s *screens) checks(pane mux.PaneID) agents.Checks {
	return agents.Checks{
		Pane:   panes(pane),
		Alive:  func(int) bool { return true },
		Screen: func(mux.PaneID) (string, bool) { return s.view.Screen, true },
		View:   func(mux.PaneID) (mux.View, bool) { return s.view, true },
	}
}

// panes are open, and every other pane has left.
func panes(open ...mux.PaneID) func(mux.PaneID, time.Time) mux.Presence {
	return func(pane mux.PaneID, _ time.Time) mux.Presence {
		if slices.Contains(open, pane) {
			return mux.PaneOpen
		}
		return mux.PaneLeft
	}
}

var agentsAt = time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)

func watched(t *testing.T) (*agents.Tracker, *clock, *screens) {
	t.Helper()
	clock := &clock{now: agentsAt}
	return agents.NewTracker(kinds.All(), nil, 0, clock.at), clock, &screens{}
}

func stateOf(t *testing.T, tracker *agents.Tracker) agents.Agent {
	t.Helper()
	listed := tracker.Agents()
	if len(listed) != 1 {
		t.Fatalf("agents=%+v", listed)
	}
	return listed[0]
}

// A turn whose screen stands still is waiting on something no report named:
// the agent blocks, which agent.asked reports, and goes back to work once
// its screen moves by itself.
func TestAWorkingAgentWhoseScreenStandsStillBlocks(t *testing.T) {
	tracker, clock, pane := watched(t)
	tracker.Observe(agents.Event{Agent: claude.Kind, Session: "s1", Pane: "%1", Event: "UserPromptSubmit", Turn: "p1"})
	tracker.Changes()
	pane.view = mux.ParseView("a plugin asks: proceed? [y/n]", 0, 0)
	for range 2 {
		tracker.Reconcile(pane.checks("%1"))
		clock.pass(agents.BlockedAfter / 2)
	}
	if agent := stateOf(t, tracker); agent.State != agents.Working {
		t.Fatalf("blocked before the screen stood still long enough: %+v", agent)
	}
	clock.pass(time.Second)
	if !tracker.Reconcile(pane.checks("%1")) || stateOf(t, tracker).State != agents.Blocked {
		t.Fatalf("agent=%+v", stateOf(t, tracker))
	}
	if changes := tracker.Changes(); len(changes) != 1 || changes[0].Kind != agents.AskedChange || changes[0].Agent.State != agents.Blocked {
		t.Fatalf("changes=%+v", changes)
	}
	pane.view = mux.ParseView("proceeding\n✻ Working…", 0, 1)
	clock.pass(time.Second)
	if !tracker.Reconcile(pane.checks("%1")) || stateOf(t, tracker).State != agents.Working {
		t.Fatalf("agent=%+v", stateOf(t, tracker))
	}
}

// A report while blocked returns the agent to what it was doing first, so a
// turn ending counts once, as any turn's end does.
func TestAReportUnblocksTheAgentBeforeItIsRead(t *testing.T) {
	tracker, clock, pane := watched(t)
	tracker.Observe(agents.Event{Agent: claude.Kind, Session: "s1", Pane: "%1", Event: "UserPromptSubmit", Turn: "p1"})
	tracker.Changes()
	pane.view = mux.ParseView("still", 0, 0)
	tracker.Reconcile(pane.checks("%1"))
	clock.pass(agents.BlockedAfter)
	tracker.Reconcile(pane.checks("%1"))
	tracker.Changes()
	tracker.Observe(agents.Event{Agent: claude.Kind, Session: "s1", Pane: "%1", Event: "Stop", Turn: "p1"})
	agent := stateOf(t, tracker)
	if agent.State != agents.Settled || agent.Outcome != agents.OK || agent.Settles != 1 || agent.Unblocked != "" {
		t.Fatalf("agent=%+v", agent)
	}
	if changes := tracker.Changes(); len(changes) != 1 || changes[0].Kind != agents.SettledChange {
		t.Fatalf("changes=%+v", changes)
	}
	// Its screen must stand still afresh before it blocks again.
	tracker.Observe(agents.Event{Agent: claude.Kind, Session: "s1", Pane: "%1", Event: "UserPromptSubmit", Turn: "p2"})
	tracker.Reconcile(pane.checks("%1"))
	if agent := stateOf(t, tracker); agent.State != agents.Working {
		t.Fatalf("agent=%+v", agent)
	}
}

// Between turns a screen stands still as a rule: only a dialog where the
// composer was blocks. An agent still starting draws no composer, and is
// left alone.
func TestBetweenTurnsOnlyADialogBlocks(t *testing.T) {
	for _, test := range []struct {
		name   string
		event  string
		screen string
		want   agents.State
	}{
		{"an idle composer", "SessionStart", "idle", agents.Settled},
		{"the trust question, after a report", "SessionStart", "trust", agents.Blocked},
		{"the trust question, before any report", "", "trust", agents.Blocked},
		{"no composer yet, before any report", "", "", agents.Unknown},
	} {
		t.Run(test.name, func(t *testing.T) {
			tracker, clock, pane := watched(t)
			if test.event != "" {
				tracker.Observe(agents.Event{Agent: claude.Kind, Session: "s1", Pane: "%1", Event: test.event, Detail: "startup"})
			} else {
				tracker.Spawned(tracker.Reserve(), claude.Kind, "%1")
			}
			if test.screen != "" {
				pane.view = recorded(t, claude.Kind, test.screen)
			}
			tracker.Reconcile(pane.checks("%1"))
			clock.pass(agents.BlockedAfter)
			tracker.Reconcile(pane.checks("%1"))
			if agent := stateOf(t, tracker); agent.State != test.want {
				t.Fatalf("state=%s, want %s", agent.State, test.want)
			}
		})
	}
}

// An agent that reported its own wait is never blocked over it: its report
// says more than its screen.
func TestAReportedWaitIsNotReadFromTheScreen(t *testing.T) {
	tracker, clock, pane := watched(t)
	tracker.Observe(agents.Event{Agent: claude.Kind, Session: "s1", Pane: "%1", Event: "UserPromptSubmit", Turn: "p1"})
	tracker.Observe(agents.Event{Agent: claude.Kind, Session: "s1", Pane: "%1", Event: "PermissionRequest", Tool: "AskUserQuestion"})
	pane.view = mux.ParseView("Which file?\n❯ 1. probe.txt", 0, 1)
	tracker.Reconcile(pane.checks("%1"))
	clock.pass(2 * agents.BlockedAfter)
	tracker.Reconcile(pane.checks("%1"))
	if agent := stateOf(t, tracker); agent.State != agents.AwaitingInput {
		t.Fatalf("agent=%+v", agent)
	}
}

// What an input changes on screen is the person's doing, not the agent
// moving on: a look begun before the input recorded its screen is stale,
// and the screen it left keeps the agent blocked.
func TestAnInputsScreenKeepsTheAgentBlocked(t *testing.T) {
	tracker, clock, pane := watched(t)
	tracker.Observe(agents.Event{Agent: claude.Kind, Session: "s1", Pane: "%1", Event: "UserPromptSubmit", Turn: "p1"})
	pane.view = mux.ParseView("pick one\n> red\n  blue", 0, 1)
	tracker.Reconcile(pane.checks("%1"))
	clock.pass(agents.BlockedAfter)
	tracker.Reconcile(pane.checks("%1"))
	if stateOf(t, tracker).State != agents.Blocked {
		t.Fatal("not blocked")
	}
	moved := mux.ParseView("pick one\n  red\n> blue", 0, 2)
	id := stateOf(t, tracker).ID
	// The keys land and the look reads their screen while the input still
	// waits for it to settle.
	tracker.Typing(id)
	pane.view = moved
	clock.pass(time.Second)
	tracker.Reconcile(pane.checks("%1"))
	if agent := stateOf(t, tracker); agent.State != agents.Blocked {
		t.Fatalf("a look during the input unblocked it: %+v", agent)
	}
	// A look that began before the input ended reads its screen too late.
	slow := pane.checks("%1")
	slow.View = func(mux.PaneID) (mux.View, bool) {
		clock.pass(time.Millisecond)
		tracker.Typed(id, moved.Hash())
		return mux.ParseView("pick one\n> red\n  blue", 3, 3), true
	}
	clock.pass(time.Second)
	tracker.Reconcile(slow)
	if agent := stateOf(t, tracker); agent.State != agents.Blocked {
		t.Fatalf("a stale look unblocked it: %+v", agent)
	}
	clock.pass(time.Second)
	tracker.Reconcile(pane.checks("%1"))
	if agent := stateOf(t, tracker); agent.State != agents.Blocked || !strings.Contains(string(agent.Unblocked), "working") {
		t.Fatalf("agent=%+v", agent)
	}
}

// A dialog between turns holds the agent until it is gone, whatever its
// screen does meanwhile: an answer may leave an idle screen that never moves
// again, and a resize moves one that still asks.
func TestADialogBetweenTurnsHoldsUntilItIsGone(t *testing.T) {
	tracker, clock, pane := watched(t)
	id := tracker.Reserve()
	tracker.Spawned(id, claude.Kind, "%1")
	pane.view = recorded(t, claude.Kind, "trust")
	tracker.Reconcile(pane.checks("%1"))
	clock.pass(agents.BlockedAfter)
	tracker.Reconcile(pane.checks("%1"))
	if changes := tracker.Changes(); len(changes) != 1 || changes[0].Kind != agents.AskedChange {
		t.Fatalf("changes=%+v", changes)
	}
	resized := pane.view
	resized.X++
	pane.view = resized
	clock.pass(time.Second)
	tracker.Reconcile(pane.checks("%1"))
	if agent := stateOf(t, tracker); agent.State != agents.Blocked || len(tracker.Changes()) != 0 {
		t.Fatalf("a resize under the dialog: %+v", agent)
	}
	idle := recorded(t, claude.Kind, "idle")
	tracker.Typing(id)
	pane.view = idle
	tracker.Typed(id, idle.Hash())
	clock.pass(time.Second)
	tracker.Reconcile(pane.checks("%1"))
	if agent := stateOf(t, tracker); agent.State != agents.Unknown {
		t.Fatalf("the answered dialog left it %s", agent.State)
	}
}

// A turn whose screen moves and stands still again under a dialog blocks
// again, but it asked once.
func TestATurnThatBlocksAgainAsksOnce(t *testing.T) {
	tracker, clock, pane := watched(t)
	tracker.Observe(agents.Event{Agent: claude.Kind, Session: "s1", Pane: "%1", Event: "UserPromptSubmit", Turn: "p1"})
	tracker.Changes()
	block := func(screen string) {
		clock.pass(time.Second)
		pane.view = mux.ParseView(screen, 0, 0)
		tracker.Reconcile(pane.checks("%1"))
		clock.pass(agents.BlockedAfter)
		tracker.Reconcile(pane.checks("%1"))
		if agent := stateOf(t, tracker); agent.State != agents.Blocked {
			t.Fatalf("agent=%+v", agent)
		}
	}
	block("proceed? [y/n]")
	if changes := tracker.Changes(); len(changes) != 1 {
		t.Fatalf("changes=%+v", changes)
	}
	block("proceed? [y/n]  (still waiting)")
	if changes := tracker.Changes(); len(changes) != 0 {
		t.Fatalf("it asked again in the same turn: %+v", changes)
	}
}

// Between turns, each program's composer reader decides whether its screen
// is a dialog: its idle screen never blocks, a dialog it recognizes does, and
// once it has reported, so does no composer at all.
func TestEachProgramsIdleScreenStaysAndItsDialogsBlock(t *testing.T) {
	for _, test := range []struct {
		kind   agents.Kind
		ready  string
		screen string
		view   *mux.View
		want   agents.State
	}{
		{
			kind:   claude.Kind,
			screen: "idle",
			want:   agents.Unknown,
		},
		{
			kind:   claude.Kind,
			screen: "trust",
			want:   agents.Blocked,
		},
		{
			kind:   codex.Kind,
			screen: "idle",
			want:   agents.Unknown,
		},
		{
			kind:   codex.Kind,
			screen: "model-dialog",
			want:   agents.Blocked,
		},
		{
			kind:   pi.Kind,
			screen: "idle",
			want:   agents.Unknown,
		},
		{
			kind:   pi.Kind,
			ready:  "session_start",
			screen: "idle",
			want:   agents.Settled,
		},
		// Pi draws an extension's dialog where its editor was.
		{
			kind:  pi.Kind,
			ready: "session_start",
			view:  &mux.View{Screen: " Deploy: where to?\n → 1. staging\n   2. production", X: 1, Y: 1},
			want:  agents.Blocked,
		},
	} {
		name := string(test.kind) + " " + test.screen + test.ready
		t.Run(name, func(t *testing.T) {
			tracker, clock, pane := watched(t)
			if test.ready != "" {
				tracker.Observe(agents.Event{Agent: test.kind, Session: "s1", Pane: "%1", Event: test.ready})
			} else {
				tracker.Spawned(tracker.Reserve(), test.kind, "%1")
			}
			if test.view != nil {
				pane.view = *test.view
			} else {
				pane.view = recorded(t, test.kind, test.screen)
			}
			tracker.Reconcile(pane.checks("%1"))
			clock.pass(agents.BlockedAfter)
			tracker.Reconcile(pane.checks("%1"))
			if agent := stateOf(t, tracker); agent.State != test.want {
				t.Fatalf("state=%s, want %s", agent.State, test.want)
			}
		})
	}
}

// An agent still starting can show a still screen with no composer for
// longer than BlockedAfter; its first report, landing just before it draws
// its composer, is not a dialog: the screen must stand still afresh.
func TestAReportStartsTheStillnessAfresh(t *testing.T) {
	tracker, clock, pane := watched(t)
	tracker.Spawned(tracker.Reserve(), claude.Kind, "%1")
	pane.view = mux.ParseView("", 0, 0)
	tracker.Reconcile(pane.checks("%1"))
	clock.pass(2 * agents.BlockedAfter)
	tracker.Reconcile(pane.checks("%1"))
	tracker.Observe(agents.Event{Agent: claude.Kind, Session: "s1", Pane: "%1", Event: "SessionStart", Detail: "startup"})
	clock.pass(time.Second)
	tracker.Reconcile(pane.checks("%1"))
	if agent := stateOf(t, tracker); agent.State != agents.Settled {
		t.Fatalf("blocked on its first report: %+v", agent)
	}
}
