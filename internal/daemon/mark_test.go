package daemon_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
	"github.com/napisani/muxsy/internal/agents/delivery"
	"github.com/napisani/muxsy/internal/daemon/daemontest"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/mux/muxtest"
)

// attentionOf is agent id's Attention in the daemon's list.
func attentionOf(t *testing.T, client *apiclient.Client, id string) api.Attention {
	t.Helper()
	list, err := client.ListSessions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, agent := range list.Agents {
		if agent.ID == id {
			if agent.Attention == nil {
				t.Fatalf("agent %s has no Attention", id)
			}
			return *agent.Attention
		}
	}
	t.Fatalf("no agent %s in %+v", id, list.Agents)
	return api.Attention{}
}

// waitStatus waits for agent id to be want, as the daemon's next refresh
// shows it.
func waitStatus(t *testing.T, client *apiclient.Client, id string, want api.AttentionStatus) api.Attention {
	t.Helper()
	var got api.Attention
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if got = attentionOf(t, client, id); got.Status == want {
			return got
		}
	}
	t.Fatalf("agent %s is %+v, want %s", id, got, want)
	return got
}

// waitSeen waits for a mark that agent id was seen.
func waitSeen(t *testing.T, client *apiclient.Client, id string) api.Attention {
	t.Helper()
	var got api.Attention
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if got = attentionOf(t, client, id); !got.SeenAt.IsZero() {
			return got
		}
	}
	t.Fatalf("agent %s was not marked seen: %+v", id, got)
	return got
}

// finishedTurn is what a Claude in pane reports for a turn that ends well.
func finishedTurn(pane, turn string) []string {
	return []string{
		claudeLine(pane, "UserPromptSubmit", fmt.Sprintf(`,"turn":%q`, turn)),
		claudeLine(pane, "Stop", fmt.Sprintf(`,"turn":%q`, turn)),
	}
}

func markServer(t *testing.T) (*apiclient.Client, apiclient.Paths, *muxtest.Backend) {
	t.Helper()
	return markServerOn(t, agentBackend())
}

func markServerOn(t *testing.T, backend *muxtest.Backend) (*apiclient.Client, apiclient.Paths, *muxtest.Backend) {
	t.Helper()
	deps := daemontest.Deps(t, backend, nil)
	deps.PollInterval = func() time.Duration { return 20 * time.Millisecond }
	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, deps)
	return dial(t, paths), paths, backend
}

func TestAPersonMarksAnAgentAndTheListShowsWhatItNeeds(t *testing.T) {
	client, paths, _ := markServer(t)
	ctx := context.Background()
	report(t, paths, claudeLine("%$1", "SessionStart", `,"detail":"startup"`))
	waitStatus(t, client, "a1", api.AttentionIdle)

	report(t, paths, finishedTurn("%$1", "p1")...)
	finished := waitStatus(t, client, "a1", api.AttentionUnread)
	if finished.Reason != api.ReasonFinished || finished.ReturnedAt.IsZero() {
		t.Fatalf("finished=%+v", finished)
	}

	// A seen that covers only what the caller showed leaves a newer result unread.
	marked, err := client.Mark(ctx, api.MarkParams{Agent: "a1", Action: api.MarkSeen, Through: finished.ReturnedAt.Add(-time.Second)})
	if err != nil || marked.Agent.ID != "a1" || marked.Agent.Attention.Status != api.AttentionUnread {
		t.Fatalf("an earlier seen: %+v err=%v", marked, err)
	}
	marked, err = client.Mark(ctx, api.MarkParams{Agent: "a1", Action: api.MarkSeen, Through: finished.ReturnedAt})
	if err != nil || marked.Agent.Attention.Status != api.AttentionIdle {
		t.Fatalf("seen through its return: %+v err=%v", marked, err)
	}
	waitStatus(t, client, "a1", api.AttentionIdle)

	report(t, paths, finishedTurn("%$1", "p2")...)
	next := waitStatus(t, client, "a1", api.AttentionUnread)
	if _, err := client.Mark(ctx, api.MarkParams{Agent: "a1", Action: api.MarkSettle, Through: finished.ReturnedAt}); err == nil {
		t.Fatal("settled a turn that arrived after the person saw the list")
	}
	waitStatus(t, client, "a1", api.AttentionUnread)
	if _, err := client.Mark(ctx, api.MarkParams{Agent: "a1", Action: api.MarkPin}); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Mark(ctx, api.MarkParams{Agent: "a1", Action: api.MarkSettle, Through: next.ReturnedAt}); err != nil {
		t.Fatal(err)
	}
	settled := waitStatus(t, client, "a1", api.AttentionSettled)
	if !settled.Pinned || settled.SettledAt.IsZero() || settled.SeenAt.IsZero() {
		t.Fatalf("settled=%+v", settled)
	}
	if _, err := client.Mark(ctx, api.MarkParams{Agent: "a1", Action: api.MarkUnsettle}); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, client, "a1", api.AttentionIdle)
}

func TestASnoozeEndsOnItsOwnAndAskingAgainBringsAnAgentBackEarly(t *testing.T) {
	client, paths, _ := markServer(t)
	ctx := context.Background()
	report(t, paths, claudeLine("%$1", "SessionStart", `,"detail":"startup"`))
	report(t, paths, finishedTurn("%$1", "p1")...)
	waitStatus(t, client, "a1", api.AttentionUnread)

	until := time.Now().Add(time.Second)
	if _, err := client.Mark(ctx, api.MarkParams{Agent: "a1", Action: api.MarkSnooze, Until: until}); err != nil {
		t.Fatal(err)
	}
	snoozed := waitStatus(t, client, "a1", api.AttentionSnoozed)
	if !snoozed.SnoozedUntil.Equal(until) {
		t.Fatalf("snoozed=%+v", snoozed)
	}
	// No event reports the end of the snooze: the daemon's next poll derives it.
	back := waitStatus(t, client, "a1", api.AttentionUnread)
	if time.Now().Before(until) || back.Reason != api.ReasonFinished {
		t.Fatalf("it came back at %v, before its time %v: %+v", time.Now(), until, back)
	}

	if _, err := client.Mark(ctx, api.MarkParams{Agent: "a1", Action: api.MarkSnooze, Until: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, client, "a1", api.AttentionSnoozed)
	report(t, paths, claudeLine("%$1", "UserPromptSubmit", `,"turn":"p2"`), claudeLine("%$1", "PermissionRequest", `,"tool":"Bash"`))
	asking := waitStatus(t, client, "a1", api.AttentionNeedsYou)
	if asking.Reason != api.ReasonAsking {
		t.Fatalf("asking=%+v", asking)
	}
}

func TestOnlyAPersonMarksAnAgent(t *testing.T) {
	client, paths, _ := markServer(t)
	ctx := context.Background()
	// The test's own process is agent a1, so its calls are a1's.
	report(t, paths,
		claudeLine("%$1", "SessionStart", fmt.Sprintf(`,"detail":"startup","pid":%d`, os.Getpid())),
		claudeLine("%$2", "SessionStart", fmt.Sprintf(`,"detail":"startup","pid":%d`, otherProcess(t))))
	waitStatus(t, client, "a2", api.AttentionIdle)
	if _, err := client.Mark(ctx, api.MarkParams{Agent: "a2", Action: api.MarkPin}); !errors.Is(err, api.ErrAgentCaller) {
		t.Fatalf("an agent marked another: %v", err)
	}
	// A forwarded call names its agent and is refused as well.
	if _, err := client.Mark(ctx, api.MarkParams{Agent: "a2", Action: api.MarkPin, From: &api.Sender{ID: "a9", Kind: "pi"}}); !errors.Is(err, api.ErrAgentCaller) {
		t.Fatalf("a call forwarded for an agent: %v", err)
	}
	if got := attentionOf(t, client, "a2"); got.Pinned {
		t.Fatalf("a refused call marked the agent: %+v", got)
	}

	// Once a1 is gone, the same process is a person.
	report(t, paths, claudeLine("%$1", "SessionEnd", ""))
	if _, err := client.Mark(ctx, api.MarkParams{Agent: "a2", Action: api.MarkPin}); err != nil {
		t.Fatal(err)
	}
}

func TestAMarkTheAgentDoesNotTakeIsRefusedAndChangesNothing(t *testing.T) {
	client, paths, _ := markServer(t)
	ctx := context.Background()
	report(t, paths, claudeLine("%$1", "SessionStart", `,"detail":"startup"`))
	waitStatus(t, client, "a1", api.AttentionIdle)
	for name, params := range map[string]api.MarkParams{
		"no such agent":          {Agent: "a9", Action: api.MarkPin},
		"an action nobody knows": {Agent: "a1", Action: "archive"},
		"a snooze with no end":   {Agent: "a1", Action: api.MarkSnooze},
		"a snooze that has ended": {
			Agent:  "a1",
			Action: api.MarkSnooze,
			Until:  time.Now().Add(-time.Minute),
		},
		"a snooze of a year": {
			Agent:  "a1",
			Action: api.MarkSnooze,
			Until:  time.Now().Add(365 * 24 * time.Hour),
		},
	} {
		var refusal *api.Error
		if _, err := client.Mark(ctx, params); !errors.As(err, &refusal) || refusal.Code != api.CodeInvalidParams {
			t.Errorf("%s: %v", name, err)
		}
	}
	if got := attentionOf(t, client, "a1"); got.Status != api.AttentionIdle || got.Pinned || !got.SnoozedUntil.IsZero() {
		t.Fatalf("a refused mark changed the agent: %+v", got)
	}
}

func TestAPersonsSwitchAndSendMarkAnAgentSeen(t *testing.T) {
	client, paths, backend := markServer(t)
	// startsTurns reports turn p1, so the finished turns here have other ids.
	startsTurns(backend, paths)
	backend.SetClients(mux.Client{ID: "/dev/ttys001", PID: 1, Session: "$2"})
	ctx := context.Background()
	report(t, paths, claudeLine("%$1", "SessionStart", `,"detail":"startup"`), claudeLine("%$2", "SessionStart", `,"detail":"startup"`))
	report(t, paths, finishedTurn("%$1", "x1")...)
	report(t, paths, finishedTurn("%$2", "x1")...)
	waitStatus(t, client, "a1", api.AttentionUnread)
	waitStatus(t, client, "a2", api.AttentionUnread)

	if err := client.SwitchSession(ctx, api.SessionSwitchParams{Session: "$1", Caller: api.Caller{Client: "/dev/ttys001"}}); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, client, "a1", api.AttentionIdle)
	if got := attentionOf(t, client, "a2"); got.Status != api.AttentionUnread {
		t.Fatalf("a switch to another session marked a2: %+v", got)
	}

	sent, err := client.Send(ctx, api.SendParams{Agent: "a2", Text: "and now the tests"})
	if err != nil {
		t.Fatal(err)
	}
	// The message starts a turn, so the agent is working by now: what shows
	// is that the person's send is a look.
	waitSeen(t, client, "a2")
	status(t, client, sent.ID, delivery.Submitted)
}

func TestAnAgentsMessageDoesNotMarkItsTargetSeen(t *testing.T) {
	client, paths, backend := markServer(t)
	startsTurns(backend, paths)
	ctx := context.Background()
	// The test's own process is agent a1, so its sends are a1's.
	report(t, paths,
		claudeLine("%$1", "SessionStart", fmt.Sprintf(`,"detail":"startup","pid":%d`, os.Getpid())),
		claudeLine("%$2", "SessionStart", fmt.Sprintf(`,"detail":"startup","pid":%d`, otherProcess(t))))
	report(t, paths, finishedTurn("%$2", "p1")...)
	waitStatus(t, client, "a2", api.AttentionUnread)
	sent, err := client.Send(ctx, api.SendParams{Agent: "a2", Text: "please review"})
	if err != nil {
		t.Fatal(err)
	}
	// Once the message is in, the target is at work on it; what matters is
	// that nobody looked.
	status(t, client, sent.ID, delivery.Submitted)
	if got := attentionOf(t, client, "a2"); !got.SeenAt.IsZero() {
		t.Fatalf("an agent's message marked its target seen: %+v", got)
	}
}

func TestAPersonsInputMarksTheAnsweredAgentSeen(t *testing.T) {
	client, paths, backend := markServer(t)
	ctx := context.Background()
	report(t, paths, claudeLine("%$1", "SessionStart", `,"detail":"startup"`), claudeLine("%$1", "UserPromptSubmit", `,"turn":"p1"`),
		claudeLine("%$1", "PermissionRequest", `,"tool":"Bash"`))
	backend.SetScreen("%$1", permission, 1, 1)
	asking := waitStatus(t, client, "a1", api.AttentionNeedsYou)
	if !asking.SeenAt.IsZero() {
		t.Fatalf("asking=%+v", asking)
	}
	read, err := client.Read(ctx, api.ReadParams{Agent: "a1"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Input(ctx, api.InputParams{Agent: "a1", ScreenHash: read.ScreenHash, Keys: []string{"Down"}}); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if !attentionOf(t, client, "a1").SeenAt.IsZero() {
			return
		}
	}
	t.Fatal("an answer did not mark the agent seen")
}

func TestASwitchMarksSeenOnlyTheAgentsInTheWindowItShows(t *testing.T) {
	backend := agentBackend()
	alpha := muxtest.Session("$1", "alpha")
	alpha.Windows = append(alpha.Windows, mux.Window{ID: "@w2", Panes: []mux.Pane{{ID: "%$w2"}}})
	backend.SetSessions(alpha, muxtest.Session("$2", "beta"))
	backend.SetClients(mux.Client{ID: "/dev/ttys001", PID: 1, Session: "$2"})
	client, paths, _ := markServerOn(t, backend)
	ctx := context.Background()
	report(t, paths, claudeLine("%$1", "SessionStart", `,"detail":"startup"`), claudeLine("%$w2", "SessionStart", `,"detail":"startup"`))
	report(t, paths, finishedTurn("%$1", "p1")...)
	report(t, paths, finishedTurn("%$w2", "p1")...)
	waitStatus(t, client, "a1", api.AttentionUnread)
	waitStatus(t, client, "a2", api.AttentionUnread)

	if err := client.SwitchSession(ctx, api.SessionSwitchParams{Session: "$1", Caller: api.Caller{Client: "/dev/ttys001"}}); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, client, "a1", api.AttentionIdle)
	if got := attentionOf(t, client, "a2"); got.Status != api.AttentionUnread {
		t.Fatalf("an agent in a window the switch did not show: %+v", got)
	}
	if err := client.SwitchSession(ctx, api.SessionSwitchParams{Session: "$1", Window: "@w2", Caller: api.Caller{Client: "/dev/ttys001"}}); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, client, "a2", api.AttentionIdle)
}

func TestAnAgentsSwitchDoesNotMarkTheSessionsAgentsSeen(t *testing.T) {
	backend := agentBackend()
	backend.SetClients(mux.Client{ID: "/dev/ttys001", PID: 1, Session: "$1"})
	client, paths, _ := markServerOn(t, backend)
	// The test's own process is agent a1, so its calls are a1's.
	report(t, paths,
		claudeLine("%$1", "SessionStart", fmt.Sprintf(`,"detail":"startup","pid":%d`, os.Getpid())),
		claudeLine("%$2", "SessionStart", fmt.Sprintf(`,"detail":"startup","pid":%d`, otherProcess(t))))
	report(t, paths, finishedTurn("%$2", "p1")...)
	waitStatus(t, client, "a2", api.AttentionUnread)
	if err := client.SwitchSession(context.Background(), api.SessionSwitchParams{Session: "$2", Caller: api.Caller{Client: "/dev/ttys001"}}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	if got := attentionOf(t, client, "a2"); got.Status != api.AttentionUnread || !got.SeenAt.IsZero() {
		t.Fatalf("an agent's switch marked the session's agents seen: %+v", got)
	}
}

// An answer is seen as the agent stood when it was given: a turn that ends
// while the input waits for the screen to settle is a result nobody read.
func TestAnInputDoesNotMarkSeenAResultThatLandedDuringIt(t *testing.T) {
	backend := agentBackend()
	client, paths, _ := markServerOn(t, backend)
	report(t, paths, claudeLine("%$1", "SessionStart", `,"detail":"startup"`), claudeLine("%$1", "UserPromptSubmit", `,"turn":"p1"`),
		claudeLine("%$1", "PermissionRequest", `,"tool":"Bash"`))
	backend.SetScreen("%$1", permission, 1, 1)
	waitStatus(t, client, "a1", api.AttentionNeedsYou)
	read, err := client.Read(context.Background(), api.ReadParams{Agent: "a1"})
	if err != nil {
		t.Fatal(err)
	}
	screens := backend.Hook
	backend.Hook = func(operation string) {
		screens(operation)
		if operation == "keys %$1 Enter" {
			// Approving lets the turn run on and end before the screen settles.
			_, _ = post(paths, claudeLine("%$1", "Stop", `,"turn":"p1"`))
		}
	}
	if _, err := client.Input(context.Background(), api.InputParams{Agent: "a1", ScreenHash: read.ScreenHash, Keys: []string{"Enter"}}); err != nil {
		t.Fatal(err)
	}
	finished := waitStatus(t, client, "a1", api.AttentionUnread)
	if finished.SeenAt.IsZero() || !finished.SeenAt.Before(finished.ReturnedAt) {
		t.Fatalf("the answer marked a later result seen: %+v", finished)
	}
}

// What a client that keeps its own inbox sees: each mark and each end of a
// snooze is one list.changed, with no call for the list.
func TestMarksAndTheEndOfASnoozeArePublishedAsListChanges(t *testing.T) {
	client, paths, _ := markServer(t)
	ctx := context.Background()
	report(t, paths, claudeLine("%$1", "SessionStart", `,"detail":"startup"`))
	report(t, paths, finishedTurn("%$1", "p1")...)
	waitStatus(t, client, "a1", api.AttentionUnread)
	_, subscription, err := dial(t, paths).Subscribe(ctx, api.SubscribeParams{})
	if err != nil {
		t.Fatal(err)
	}
	until := func(what string, ok func(api.Attention) bool) {
		t.Helper()
		for range 40 {
			event := next(t, subscription)
			if event.Type != api.EventListChanged || event.List == nil {
				continue
			}
			for _, agent := range event.List.Agents {
				if agent.ID == "a1" && agent.Attention != nil && ok(*agent.Attention) {
					return
				}
			}
		}
		t.Fatalf("no list.changed showed %s", what)
	}

	if _, err := client.Mark(ctx, api.MarkParams{Agent: "a1", Action: api.MarkPin}); err != nil {
		t.Fatal(err)
	}
	until("a pin", func(a api.Attention) bool { return a.Pinned })
	if _, err := client.Mark(ctx, api.MarkParams{Agent: "a1", Action: api.MarkSnooze, Until: time.Now().Add(time.Second)}); err != nil {
		t.Fatal(err)
	}
	until("a snooze", func(a api.Attention) bool { return a.Status == api.AttentionSnoozed })
	until("the end of the snooze", func(a api.Attention) bool { return a.Status == api.AttentionUnread })
}
