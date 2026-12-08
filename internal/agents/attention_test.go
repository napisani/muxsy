package agents_test

import (
	"errors"
	"testing"
	"time"

	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/claude"
)

var (
	t0 = time.Date(2026, 11, 29, 9, 0, 0, 0, time.UTC)
	t1 = t0.Add(time.Minute)
	t2 = t0.Add(2 * time.Minute)
	t3 = t0.Add(3 * time.Minute)
)

func agentAt(state agents.State, outcome agents.Outcome, since time.Time) agents.Agent {
	return agents.Agent{ID: "a1", Kind: claude.Kind, Pane: "%1", State: state, Outcome: outcome, Since: since}
}

func TestWhatAnAgentNeedsFromAPersonFollowsItsStateAndWhenItWasSeen(t *testing.T) {
	seen := func(a agents.Agent, at time.Time) agents.Agent { a.SeenAt = at; return a }
	started := agentAt(agents.Unknown, "", t0)
	started.Source = agents.Started
	for name, test := range map[string]struct {
		agent  agents.Agent
		status agents.Status
		reason agents.Reason
	}{
		"an approval":           {agentAt(agents.AwaitingApproval, "", t1), agents.StatusNeedsYou, agents.ReasonAsking},
		"a question":            {agentAt(agents.AwaitingInput, "", t1), agents.StatusNeedsYou, agents.ReasonAsking},
		"a dialog no report":    {agentAt(agents.Blocked, "", t1), agents.StatusNeedsYou, agents.ReasonAsking},
		"an asking seen":        {seen(agentAt(agents.AwaitingApproval, "", t1), t2), agents.StatusNeedsYou, agents.ReasonAsking},
		"a failed turn":         {agentAt(agents.Settled, agents.Errored, t1), agents.StatusNeedsYou, agents.ReasonFailed},
		"a failed turn seen":    {seen(agentAt(agents.Settled, agents.Errored, t1), t2), agents.StatusIdle, ""},
		"a finished turn":       {agentAt(agents.Settled, agents.OK, t1), agents.StatusUnread, agents.ReasonFinished},
		"a finished turn seen":  {seen(agentAt(agents.Settled, agents.OK, t1), t1), agents.StatusIdle, ""},
		"a turn after the look": {seen(agentAt(agents.Settled, agents.OK, t2), t1), agents.StatusUnread, agents.ReasonFinished},
		"an aborted turn":       {agentAt(agents.Settled, agents.Aborted, t1), agents.StatusIdle, ""},
		"an exit":               {agentAt(agents.Exited, "", t1), agents.StatusUnread, agents.ReasonExited},
		"an exit seen":          {seen(agentAt(agents.Exited, "", t1), t2), agents.StatusIdle, ""},
		"a turn running":        {agentAt(agents.Working, "", t1), agents.StatusWorking, ""},
		"an agent just started": {started, agents.StatusWorking, ""},
		"an agent ready":        {agentAt(agents.Settled, "", t1), agents.StatusIdle, ""},
		"an unknown agent":      {agentAt(agents.Unknown, "", t1), agents.StatusIdle, ""},
	} {
		t.Run(name, func(t *testing.T) {
			got := test.agent.Attention(t3)
			if got.Status != test.status || got.Reason != test.reason || !got.ReturnedAt.Equal(test.agent.Since) {
				t.Fatalf("status=%s reason=%s returned=%v, want %s %s", got.Status, got.Reason, got.ReturnedAt, test.status, test.reason)
			}
		})
	}
}

func TestASnoozeHidesAnAgentUntilItsTimeAndAskingAgainBringsItBack(t *testing.T) {
	snoozed := func(a agents.Agent, at, until time.Time) agents.Agent {
		a.SnoozedAt, a.SnoozedUntil = at, until
		return a
	}
	finished := agentAt(agents.Settled, agents.OK, t1)
	if got := snoozed(finished, t1, t3).Attention(t2); got.Status != agents.StatusSnoozed || got.Reason != agents.ReasonFinished {
		t.Fatalf("while snoozed: %+v", got)
	}
	if got := snoozed(finished, t1, t3).Attention(t3); got.Status != agents.StatusUnread {
		t.Fatalf("at its time the status returns by itself: %+v", got)
	}
	working := snoozed(agentAt(agents.Working, "", t1), t1, t3)
	if got := working.Attention(t2); got.Status != agents.StatusSnoozed {
		t.Fatalf("a snoozed agent at work: %+v", got)
	}
	// It was asking when the person snoozed it: it waits for the time.
	asking := snoozed(agentAt(agents.AwaitingApproval, "", t1), t2, t3)
	if got := asking.Attention(t2.Add(time.Second)); got.Status != agents.StatusSnoozed {
		t.Fatalf("an agent already asking: %+v", got)
	}
	if got := asking.Attention(t3); got.Status != agents.StatusNeedsYou {
		t.Fatalf("at the time it asks again: %+v", got)
	}
	// It asked after the snooze began, so it comes back before the time.
	later := snoozed(agentAt(agents.AwaitingApproval, "", t2), t1, t3)
	if got := later.Attention(t2.Add(time.Second)); got.Status != agents.StatusNeedsYou {
		t.Fatalf("an agent that asked after the snooze: %+v", got)
	}
	failed := snoozed(agentAt(agents.Settled, agents.Errored, t2), t1, t3)
	if got := failed.Attention(t2.Add(time.Second)); got.Status != agents.StatusNeedsYou || got.Reason != agents.ReasonFailed {
		t.Fatalf("a turn that failed after the snooze: %+v", got)
	}
}

func TestASettleHidesAnAgentUntilItChangesStateAndNeverHidesOneThatAsks(t *testing.T) {
	settled := func(a agents.Agent, at time.Time) agents.Agent { a.SettledAt = at; return a }
	finished := agentAt(agents.Settled, agents.OK, t1)
	if got := settled(finished, t2).Attention(t3); got.Status != agents.StatusSettled || got.Reason != agents.ReasonFinished {
		t.Fatalf("settled: %+v", got)
	}
	if got := settled(agentAt(agents.Working, "", t3), t2).Attention(t3); got.Status != agents.StatusWorking {
		t.Fatalf("a state change after the settle lifts it: %+v", got)
	}
	if got := settled(agentAt(agents.AwaitingInput, "", t1), t2).Attention(t3); got.Status != agents.StatusNeedsYou {
		t.Fatalf("an agent that asks is never settled: %+v", got)
	}
	both := settled(finished, t2)
	both.SnoozedAt, both.SnoozedUntil = t1, t3.Add(time.Hour)
	if got := both.Attention(t3); got.Status != agents.StatusSettled {
		t.Fatalf("settled beats snoozed: %+v", got)
	}
	both.Pinned = true
	if got := both.Attention(t3); !got.Pinned || got.SettledAt != t2 {
		t.Fatalf("the marks are carried: %+v", got)
	}
}

func TestMarksTakeTheLaterSeenBoundASnoozeAndRepeatHarmlessly(t *testing.T) {
	var agent agents.Agent
	if err := agent.Mark(agents.MarkSeen, t2, time.Time{}, t1); err != nil || !agent.SeenAt.Equal(t1) {
		t.Fatalf("seen through t1: %v %v", agent.SeenAt, err)
	}
	if err := agent.Mark(agents.MarkSeen, t2, time.Time{}, t0); err != nil || !agent.SeenAt.Equal(t1) {
		t.Fatalf("an earlier seen moved the mark back: %v %v", agent.SeenAt, err)
	}
	if err := agent.Mark(agents.MarkSeen, t2, time.Time{}, t3); err != nil || !agent.SeenAt.Equal(t2) {
		t.Fatalf("a seen in the future is now: %v %v", agent.SeenAt, err)
	}
	if err := agent.Mark(agents.MarkSeen, t3, time.Time{}, time.Time{}); err != nil || !agent.SeenAt.Equal(t3) {
		t.Fatalf("seen with no time is now: %v %v", agent.SeenAt, err)
	}

	for name, until := range map[string]time.Time{"none": {}, "now": t0, "past": t0.Add(-time.Hour), "too far": t0.Add(agents.MaxSnooze + time.Second)} {
		if err := agent.Mark(agents.MarkSnooze, t0, until, time.Time{}); !errors.Is(err, agents.ErrBadMark) {
			t.Errorf("a snooze until %s: %v", name, err)
		}
	}
	if err := agent.Mark(agents.MarkSnooze, t0, t0.Add(agents.MaxSnooze), time.Time{}); err != nil || !agent.SnoozedAt.Equal(t0) || !agent.SnoozedUntil.Equal(t0.Add(agents.MaxSnooze)) {
		t.Fatalf("the longest snooze: %+v %v", agent.Marks, err)
	}
	if err := agent.Mark(agents.MarkUnsnooze, t1, time.Time{}, time.Time{}); err != nil || !agent.SnoozedUntil.IsZero() || !agent.SnoozedAt.IsZero() {
		t.Fatalf("unsnooze: %+v %v", agent.Marks, err)
	}

	fresh := agents.Agent{}
	if err := fresh.Mark(agents.MarkSettle, t2, time.Time{}, time.Time{}); err != nil || !fresh.SettledAt.Equal(t2) || !fresh.SeenAt.Equal(t2) {
		t.Fatalf("a settle is also a look: %+v %v", fresh.Marks, err)
	}
	if err := fresh.Mark(agents.MarkUnsettle, t3, time.Time{}, time.Time{}); err != nil || !fresh.SettledAt.IsZero() || !fresh.SeenAt.Equal(t2) {
		t.Fatalf("unsettle: %+v %v", fresh.Marks, err)
	}
	for _, action := range []agents.MarkAction{agents.MarkPin, agents.MarkPin} {
		if err := fresh.Mark(action, t3, time.Time{}, time.Time{}); err != nil || !fresh.Pinned {
			t.Fatalf("pin: %v %v", fresh.Pinned, err)
		}
	}
	if err := fresh.Mark(agents.MarkUnpin, t3, time.Time{}, time.Time{}); err != nil || fresh.Pinned {
		t.Fatalf("unpin: %v %v", fresh.Pinned, err)
	}
	before := fresh.Marks
	if err := fresh.Mark("archive", t3, time.Time{}, time.Time{}); !errors.Is(err, agents.ErrBadMark) || fresh.Marks != before {
		t.Fatalf("an unknown action: %v, marks=%+v", err, fresh.Marks)
	}
}

// Whatever an agent's state and the marks a person set, an asking agent is
// never settled away, nor snoozed once it asks again after the snooze; a
// snooze ends at its time; and marking twice is marking once, changing no
// state.
func FuzzAttentionKeepsAnAskingAgentInView(f *testing.F) {
	f.Add(uint8(1), uint8(0), int8(5), int8(1), int8(9), int8(2), int8(30), int8(10), uint8(3))
	f.Add(uint8(3), uint8(2), int8(-5), int8(-9), int8(0), int8(-20), int8(1), int8(0), uint8(4))
	f.Fuzz(func(t *testing.T, state, outcome uint8, since, seen, settled, snoozedAt, snoozedUntil, now int8, action uint8) {
		states := []agents.State{agents.Working, agents.AwaitingApproval, agents.AwaitingInput, agents.Blocked, agents.Settled, agents.Exited, agents.Unknown}
		outcomes := []agents.Outcome{"", agents.OK, agents.Errored, agents.Aborted}
		at := func(minutes int8) time.Time { return t0.Add(time.Duration(minutes) * time.Minute) }
		agent := agents.Agent{ID: "a1", Kind: claude.Kind, State: states[int(state)%len(states)], Outcome: outcomes[int(outcome)%len(outcomes)], Since: at(since)}
		agent.SeenAt, agent.SettledAt = at(seen), at(settled)
		agent.SnoozedAt, agent.SnoozedUntil = at(snoozedAt), at(snoozedUntil)
		got := agent.Attention(at(now))
		asking := agent.State.Asking()
		switch {
		case asking && got.Status == agents.StatusSettled:
			t.Fatalf("an asking agent was settled away: %+v", got)
		case asking && agent.Since.After(agent.SnoozedAt) && got.Status == agents.StatusSnoozed:
			t.Fatalf("an agent that asked after its snooze stayed snoozed: %+v", got)
		case !at(now).Before(agent.SnoozedUntil) && got.Status == agents.StatusSnoozed:
			t.Fatalf("a snooze outlived its time: %+v", got)
		}
		actions := []agents.MarkAction{agents.MarkSeen, agents.MarkSnooze, agents.MarkUnsnooze, agents.MarkSettle, agents.MarkUnsettle, agents.MarkPin, agents.MarkUnpin}
		mark := actions[int(action)%len(actions)]
		once, twice := agent, agent
		errOnce := once.Mark(mark, at(now), at(now).Add(time.Hour), time.Time{})
		_ = twice.Mark(mark, at(now), at(now).Add(time.Hour), time.Time{})
		errTwice := twice.Mark(mark, at(now), at(now).Add(time.Hour), time.Time{})
		if (errOnce == nil) != (errTwice == nil) || once.Marks != twice.Marks {
			t.Fatalf("%s twice differs from once: %+v then %+v", mark, once.Marks, twice.Marks)
		}
		type turn struct {
			State agents.State
			Since time.Time
		}
		if (turn{once.State, once.Since}) != (turn{agent.State, agent.Since}) {
			t.Fatalf("%s changed the agent's state: %+v", mark, once)
		}
	})
}
