package core_test

import (
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/ui/picker/core"
	"github.com/napisani/muxsy/internal/ui/picker/core/coretest"
	"github.com/napisani/muxsy/internal/ui/present"
)

var returned = time.Date(2026, 11, 29, 9, 0, 0, 0, time.UTC)

// inboxOf is the core's first inbox row, for agents the test describes.
func inboxCore(fake *coretest.Fake, host string, attention *api.Attention) (*core.Core, present.InboxRow) {
	session, agents := agentsIn(host, []string{"%1", "%2"}, "%1", "%2")
	for index := range agents {
		agents[index].Attention = attention
	}
	c := openWith(fake, session, agents)
	return c, c.Inbox()[0]
}

func TestTheInboxGroupsEveryHostsAgentsByWhatTheyNeed(t *testing.T) {
	session, agents := agentsIn(api.LocalHost, []string{"%1", "%2"}, "%1", "%2")
	agents[0].Attention = &api.Attention{Status: api.AttentionUnread, ReturnedAt: returned}
	agents[1].Attention = &api.Attention{Status: api.AttentionNeedsYou, ReturnedAt: returned.Add(-time.Hour)}
	rows := openWith(&coretest.Fake{}, session, agents).Inbox()
	if len(rows) != 2 || rows[0].Agent.ID != "a%2" || rows[1].Agent.ID != "a%1" {
		t.Fatalf("rows=%+v", rows)
	}
	if rows[0].Session == nil || rows[0].Session.Name != "web" {
		t.Fatalf("an agent's session: %+v", rows[0].Session)
	}
	if core.InboxAddress(rows[0]) != "a%2" {
		t.Fatalf("address %q", core.InboxAddress(rows[0]))
	}
	remote, remoteAgents := agentsIn("beta", []string{"%1"}, "%1")
	remoteAgents[0].Attention = &api.Attention{Status: api.AttentionIdle}
	if got := core.InboxAddress(openWith(&coretest.Fake{}, remote, remoteAgents).Inbox()[0]); got != "beta/a%1" {
		t.Fatalf("another host's agent is named %q", got)
	}
}

func TestAnInboxRowStandsForTheWindowThatHoldsItsAgent(t *testing.T) {
	_, row := inboxCore(&coretest.Fake{}, api.LocalHost, &api.Attention{Status: api.AttentionIdle})
	entry, ok := core.InboxEntry(row)
	if !ok || entry.Window == nil || entry.Window.ID != "@"+row.Agent.Pane {
		t.Fatalf("entry=%+v ok=%v", entry, ok)
	}
	if _, ok := core.InboxEntry(present.InboxRow{Agent: row.Agent}); ok {
		t.Fatal("an agent no session shows has an entry")
	}
}

func TestBulkMarksOnlyCoverEligibleResultsAsShown(t *testing.T) {
	var fixture struct {
		Bulk []struct {
			Status api.AttentionStatus
			Reason api.AttentionReason
			Seen   bool
			Settle bool
		}
	}
	data, err := os.ReadFile("testdata/marks.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	for _, sample := range fixture.Bulk {
		for action, want := range map[core.Action]bool{core.InboxSeenAll: sample.Seen, core.InboxSettleAll: sample.Settle} {
			fake := &coretest.Fake{}
			c, row := inboxCore(fake, "beta", &api.Attention{Status: sample.Status, Reason: sample.Reason, ReturnedAt: returned})
			task, err := c.MarkAgent(action, row)
			if err != nil || (task != nil) != want {
				t.Fatalf("%v %s: scheduled=%v err=%v", sample, action, task != nil, err)
			}
			if task == nil {
				continue
			}
			c.Apply(task())
			params := fake.Marks[0]
			if params.Agent != core.InboxAddress(row) || !params.Through.Equal(returned) {
				t.Fatalf("%s: %+v", action, params)
			}
		}
	}
}

// The web page makes the same marks from the same fixture
// (web/model/marks.test.ts), so the two clients cannot drift apart.
func TestAMarkIsUndoneByTheSameKeyToldFromTheMarksAndSeenCoversOnlyWhatWasShown(t *testing.T) {
	var fixture struct {
		Cases []struct {
			Name      string         `json:"name"`
			Key       string         `json:"key"`
			Attention api.Attention  `json:"attention"`
			Want      api.MarkAction `json:"want"`
		} `json:"cases"`
	}
	data, err := os.ReadFile("testdata/marks.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	keys := map[string]core.Action{"seen": core.InboxSeen, "settle": core.InboxSettle, "snooze": core.InboxSnooze, "pin": core.InboxPin}
	for _, sample := range fixture.Cases {
		test := struct {
			name      string
			action    core.Action
			attention api.Attention
			want      api.MarkAction
		}{sample.Name, keys[sample.Key], sample.Attention, sample.Want}
		t.Run(test.name, func(t *testing.T) {
			fake := &coretest.Fake{}
			c, row := inboxCore(fake, api.LocalHost, &test.attention)
			before := time.Now()
			task, err := c.MarkAgent(test.action, row)
			if err != nil || task == nil {
				t.Fatalf("task=%v err=%v", task != nil, err)
			}
			marked, _ := task().(core.AgentMarked)
			if marked.Err != nil || marked.Action != test.want || marked.Address != "a%2" && marked.Address != "a%1" {
				t.Fatalf("marked=%+v", marked)
			}
			if len(fake.Marks) != 1 || fake.Marks[0].Action != test.want || fake.Marks[0].Agent != marked.Address {
				t.Fatalf("marks=%+v", fake.Marks)
			}
			switch test.want {
			case api.MarkSeen:
				if !fake.Marks[0].Through.Equal(test.attention.ReturnedAt) {
					t.Fatalf("seen through %v, not what was shown", fake.Marks[0].Through)
				}
			case api.MarkSnooze:
				if until := fake.Marks[0].Until; until.Before(before.Add(59*time.Minute)) || until.After(before.Add(61*time.Minute)) {
					t.Fatalf("snoozed until %v", until)
				}
			}
		})
	}
}

func TestASecondMarkWaitsForTheFirstAndTheMarkedAttentionShowsAtOnce(t *testing.T) {
	fake := &coretest.Fake{MarkAttention: &api.Attention{Status: api.AttentionIdle, Pinned: true, ReturnedAt: returned}}
	c, row := inboxCore(fake, api.LocalHost, &api.Attention{Status: api.AttentionIdle, ReturnedAt: returned})
	task, err := c.MarkAgent(core.InboxPin, row)
	if err != nil {
		t.Fatal(err)
	}
	// Before the first answers, a second press is refused, not read from a list
	// that does not show the pin yet.
	if again, err := c.MarkAgent(core.InboxPin, row); again != nil || !errors.Is(err, core.ErrMarking) {
		t.Fatalf("a second mark: %v %v", again != nil, err)
	}
	other := c.Inbox()[1]
	if second, err := c.MarkAgent(core.InboxPin, other); err != nil || second == nil {
		t.Fatalf("another agent was refused: %v", err)
	}
	c.Apply(task())
	var shown api.Attention
	for _, found := range c.Inbox() {
		if core.InboxAddress(found) == core.InboxAddress(row) && found.Agent.Attention != nil {
			shown = *found.Agent.Attention
		}
	}
	if !shown.Pinned {
		t.Fatalf("the pin is not shown until the daemon's list arrives: %+v", shown)
	}
	// Answered, the agent can be marked again, now from what the pin made.
	fake.MarkAttention = &api.Attention{Status: api.AttentionIdle, ReturnedAt: returned}
	third, err := c.MarkAgent(core.InboxPin, c.Inbox()[0])
	if err != nil || third == nil {
		t.Fatalf("after the answer: %v", err)
	}
	if marked, _ := third().(core.AgentMarked); marked.Action != api.MarkUnpin {
		t.Fatalf("the second press after the first answered was %s, want unpin", marked.Action)
	}
}

func TestAnAgentWithNoAttentionCannotBeMarkedAndAFailedMarkIsReported(t *testing.T) {
	c, row := inboxCore(&coretest.Fake{}, api.LocalHost, nil)
	if task, err := c.MarkAgent(core.InboxPin, row); task != nil || !errors.Is(err, core.ErrNoAttention) {
		t.Fatalf("task=%v err=%v", task != nil, err)
	}
	refused := errors.New("refused")
	c, row = inboxCore(&coretest.Fake{MarkErr: refused}, api.LocalHost, &api.Attention{Status: api.AttentionIdle})
	task, _ := c.MarkAgent(core.InboxPin, row)
	if marked, _ := task().(core.AgentMarked); !errors.Is(marked.Err, refused) {
		t.Fatalf("marked=%+v", marked)
	}
	if task, err := c.MarkAgent(core.PreviewToggle, row); task != nil || err != nil {
		t.Fatalf("an action that is no mark did something: %v %v", task != nil, err)
	}
}

func TestOpeningAnAgentSwitchesToItsWindowAndMarksTheWindowsAgentsSeenOnlyOnAnotherHost(t *testing.T) {
	fake := &coretest.Fake{}
	c, row := inboxCore(fake, api.LocalHost, &api.Attention{Status: api.AttentionUnread, ReturnedAt: returned})
	task := c.OpenAgent(row)
	if finished, _ := task().(core.SwitchFinished); finished.Err != nil || finished.Warning != "" || fake.LastSwitch() != row.Session.Ref() {
		t.Fatalf("finished=%+v switched=%v", finished, fake.Switched)
	}
	if len(fake.Windows) != 1 || fake.Windows[0] != "@"+row.Agent.Pane {
		t.Fatalf("windows=%v", fake.Windows)
	}
	if len(fake.Marks) != 0 {
		t.Fatalf("the daemon marks a switch on its own host, and the picker did too: %+v", fake.Marks)
	}

	// On another host, every agent the window shows is marked, as the daemon
	// marks them on its own.
	remote, c := two("beta")
	rows := c.Inbox()
	if finished, _ := c.OpenAgent(rows[0])().(core.SwitchFinished); finished.Err != nil || finished.Warning != "" {
		t.Fatalf("finished=%+v", finished)
	}
	if len(remote.Marks) != 2 {
		t.Fatalf("marks=%+v, want both agents of the window", remote.Marks)
	}
	for _, mark := range remote.Marks {
		var want time.Time
		for _, row := range rows {
			if core.InboxAddress(row) == mark.Agent {
				want = row.Agent.Attention.ReturnedAt
			}
		}
		if mark.Action != api.MarkSeen || !mark.Through.Equal(want) || want.IsZero() {
			t.Fatalf("mark %+v, want seen through %v", mark, want)
		}
	}

	failing := &coretest.Fake{SwitchErr: errors.New("no client")}
	c, row = inboxCore(failing, "beta", &api.Attention{Status: api.AttentionUnread, ReturnedAt: returned})
	if finished, _ := c.OpenAgent(row)().(core.SwitchFinished); finished.Err == nil || len(failing.Marks) != 0 {
		t.Fatalf("a failed switch marked the agent seen: %+v %+v", finished, failing.Marks)
	}
	if c.OpenAgent(present.InboxRow{Agent: row.Agent}) != nil {
		t.Fatal("an agent no session shows was opened")
	}
}

func TestAFailedSeenMarkAfterARemoteSwitchIsAWarningNotACloseOrAnError(t *testing.T) {
	fake := &coretest.Fake{MarkErr: errors.New("host unreachable")}
	c, row := inboxCore(fake, "beta", &api.Attention{Status: api.AttentionUnread, ReturnedAt: returned})
	finished, _ := c.OpenAgent(row)().(core.SwitchFinished)
	if finished.Err != nil || finished.Warning == "" {
		t.Fatalf("finished=%+v", finished)
	}
	// A warning leaves the picker open, with nothing busy.
	c.Apply(finished)
	if c.Busy() {
		t.Fatal("the picker stays busy after a warning")
	}
}

// two is one window holding two agents, as a split window does.
func two(host string) (*coretest.Fake, *core.Core) {
	session := api.Session{Host: host, ID: "$1", Name: "web", Windows: []api.Window{{ID: "@1", Active: true, Panes: []api.Pane{{ID: "%1", Active: true}, {ID: "%2"}}}}}
	agents := []api.Agent{
		{ID: "a1", Kind: "claude", Pane: "%1", State: api.AgentSettled, Attention: &api.Attention{Status: api.AttentionUnread, ReturnedAt: returned}},
		{ID: "a2", Kind: "claude", Pane: "%2", State: api.AgentSettled, Attention: &api.Attention{Status: api.AttentionUnread, ReturnedAt: returned.Add(-time.Hour)}},
	}
	if host != api.LocalHost {
		agents[0].Host, agents[1].Host = host, host
	}
	fake := &coretest.Fake{}
	return fake, openWith(fake, session, agents)
}

func TestTwoAgentsInOneWindowAreEachAReplyAndPreviewTarget(t *testing.T) {
	fake, c := two(api.LocalHost)
	rows := c.Inbox()
	first, _ := core.InboxEntry(rows[0])
	second, _ := core.InboxEntry(rows[1])
	if first.Key() == second.Key() {
		t.Fatalf("the rows share a key: %+v", first.Key())
	}
	for index, entry := range []core.Entry{first, second} {
		agent, err := c.ReplyTarget(entry)
		if err != nil || agent.ID != rows[index].Agent.ID {
			t.Fatalf("row %d replies to %q: %v", index, agent.ID, err)
		}
	}
	// The session's own row still has two agents and no one to reply to.
	if _, err := c.ReplyTarget(core.Entry{Session: *rows[0].Session}); err == nil {
		t.Fatal("a session row with two agents had a reply target")
	}
	// The terminal preview of a row is its agent's own screen.
	fake.AgentScreens = map[string]string{"a2": "the second agent's screen"}
	if !c.PreviewShown() {
		c.TogglePreview()
	}
	task := c.LoadPreview(second)
	if task == nil {
		t.Fatal("no preview read")
	}
	c.Apply(task())
	preview, ok := c.PreviewOf(second)
	if !ok || preview.Screen != "the second agent's screen" {
		t.Fatalf("preview=%+v ok=%v", preview, ok)
	}
}
