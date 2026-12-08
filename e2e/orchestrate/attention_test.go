package orchestrate_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/e2e/agents"
	"github.com/napisani/muxsy/e2e/sandbox"
)

// attention is the daemon's view of what the agent with id needs from a person.
func attention(t *testing.T, s *sandbox.Sandbox, id string) api.Attention {
	t.Helper()
	found := agent(t, s, id)
	if found.Attention == nil {
		t.Fatalf("agent %s has no attention: %+v", id, found)
	}
	return *found.Attention
}

// becomes waits until the agent's status is want.
func becomes(t *testing.T, s *sandbox.Sandbox, id string, want api.AttentionStatus) api.Attention {
	t.Helper()
	var got api.Attention
	s.Eventually(20*time.Second, func() (bool, string) {
		if found := agent(t, s, id); found.Attention != nil {
			got = *found.Attention
		}
		return got.Status == want, fmt.Sprintf("agent %s is %s, want %s", id, got.Status, want)
	})
	return got
}

func TestWhatAnAgentNeedsFromYouFollowsItsTurnsAndYourMarks(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, s *sandbox.Sandbox, fake agents.Agent) {
		id, first := spawn(t, s, fake, "hello there")
		if got := wait(t, s, first); got != "reached" {
			t.Fatalf("waiting on the first prompt: %q", got)
		}
		finished := becomes(t, s, id, api.AttentionUnread)
		if finished.Reason != api.ReasonFinished {
			t.Fatalf("a finished turn: %+v", finished)
		}

		// A seen that covers only what was shown before the turn ended leaves it unread.
		earlier := finished.ReturnedAt.Add(-time.Hour).Format(time.RFC3339)
		if got := muxsy(t, s, "agent", "mark", "--through", earlier, id, "seen"); got != id+" unread" {
			t.Fatalf("an earlier seen printed %q", got)
		}
		// A person's mark leaves it idle until its next turn.
		if got := muxsy(t, s, "agent", "mark", id, "seen"); got != id+" idle" {
			t.Fatalf("seen printed %q", got)
		}
		becomes(t, s, id, api.AttentionIdle)
		second := strings.Fields(muxsy(t, s, "agent", "send", id, "and again"))[0]
		if got := wait(t, s, second); got != "reached" {
			t.Fatalf("waiting on the second message: %q", got)
		}
		becomes(t, s, id, api.AttentionUnread)

		// A snooze hides it, and unsnooze undoes it.
		muxsy(t, s, "agent", "mark", "--until", "1h", id, "snooze")
		becomes(t, s, id, api.AttentionSnoozed)
		muxsy(t, s, "agent", "mark", id, "unsnooze")
		becomes(t, s, id, api.AttentionUnread)

		// A snooze ends by itself.
		if got := muxsy(t, s, "agent", "mark", "--until", "3s", id, "snooze"); !strings.HasPrefix(got, id+" snoozed until ") {
			t.Fatalf("snooze printed %q", got)
		}
		becomes(t, s, id, api.AttentionSnoozed)
		becomes(t, s, id, api.AttentionUnread)

		// Pinned and settled, then settled no more.
		muxsy(t, s, "agent", "mark", id, "pin")
		if got := muxsy(t, s, "agent", "mark", id, "settle"); got != id+" settled (pinned)" {
			t.Fatalf("settle printed %q", got)
		}
		if settled := becomes(t, s, id, api.AttentionSettled); !settled.Pinned {
			t.Fatalf("settled=%+v", settled)
		}
		muxsy(t, s, "agent", "mark", id, "unsettle")
		becomes(t, s, id, api.AttentionIdle)

		var unpinned api.Agent
		if err := json.Unmarshal([]byte(muxsy(t, s, "agent", "mark", "--json", id, "unpin")), &unpinned); err != nil {
			t.Fatal(err)
		}
		if unpinned.ID != id || unpinned.Attention == nil || unpinned.Attention.Pinned || unpinned.Attention.Status != api.AttentionIdle {
			t.Fatalf("unpin as JSON: %+v", unpinned)
		}
	})
}

func TestAnAgentThatAsksNeedsYouAndASettleDoesNotHideIt(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, s *sandbox.Sandbox, fake agents.Agent) {
		id, send := spawn(t, s, fake, "write the file [ask]")
		if got := wait(t, s, send); got != "needs_input" {
			t.Fatalf("waiting on a turn that asks: %q", got)
		}
		if asking := becomes(t, s, id, api.AttentionNeedsYou); asking.Reason != api.ReasonAsking {
			t.Fatalf("asking=%+v", asking)
		}
		muxsy(t, s, "agent", "mark", id, "settle")
		if got := attention(t, s, id); got.Status != api.AttentionNeedsYou || got.SettledAt.IsZero() {
			t.Fatalf("a settle hid an agent that asks: %+v", got)
		}
	})
}

func TestAFailedTurnNeedsYouUntilItIsSeen(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, s *sandbox.Sandbox, fake agents.Agent) {
		if !fake.ReportsFailure() {
			t.Skip(fake.Program().Name + " reports no failed turn")
		}
		id, send := spawn(t, s, fake, "break it [fail]")
		wait(t, s, send)
		if failed := becomes(t, s, id, api.AttentionNeedsYou); failed.Reason != api.ReasonFailed {
			t.Fatalf("failed=%+v", failed)
		}
		muxsy(t, s, "agent", "mark", id, "seen")
		becomes(t, s, id, api.AttentionIdle)
	})
}

// An agent may not mark another agent, even through the command line its
// shell runs, so an orchestrator cannot silence the inbox of the person who
// has to read its workers.
func TestAnAgentMayNotMarkAnotherAgent(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, s *sandbox.Sandbox, fake agents.Agent) {
		worker, done := spawn(t, s, fake, "do the work")
		if got := wait(t, s, done); got != "reached" {
			t.Fatalf("waiting on the worker: %q", got)
		}
		var started api.Spawned
		command := fmt.Sprintf("muxsy agent mark %s pin 2>&1", worker)
		if err := json.Unmarshal([]byte(muxsy(t, s, "agent", "spawn", "--json", "--name", "boss", fake.Program().Name, "pin it [shell "+command+"]")), &started); err != nil {
			t.Fatal(err)
		}
		if got := wait(t, s, started.Send); got != "reached" {
			t.Fatalf("waiting on the orchestrator: %q", got)
		}
		if reply := muxsy(t, s, "agent", "read", "--last-reply", started.Agent); !strings.Contains(reply, "only a person marks an agent") {
			t.Fatalf("the orchestrator's reply %q", reply)
		}
		if got := attention(t, s, worker); got.Pinned || got.Status != api.AttentionUnread {
			t.Fatalf("an agent's call marked the worker: %+v", got)
		}
	})
}

func TestMarksSurviveADaemonRestart(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, s *sandbox.Sandbox, fake agents.Agent) {
		id, first := spawn(t, s, fake, "hello there")
		wait(t, s, first)
		becomes(t, s, id, api.AttentionUnread)
		muxsy(t, s, "agent", "mark", id, "pin")
		muxsy(t, s, "agent", "mark", id, "seen")
		before := attention(t, s, id)
		muxsy(t, s, "daemon", "stop")

		// The next command starts a daemon, which reads the agents back.
		s.Eventually(20*time.Second, func() (bool, string) {
			list, err := s.Client().ListSessions(context.Background())
			if err != nil {
				return false, err.Error()
			}
			for _, found := range list.Agents {
				if found.ID == id && found.Attention != nil {
					return found.Attention.Pinned && found.Attention.Status == api.AttentionIdle && found.Attention.SeenAt.Equal(before.SeenAt), fmt.Sprintf("agent %s: %+v", id, found.Attention)
				}
			}
			return false, "agent " + id + " is not listed"
		})
	})
}
