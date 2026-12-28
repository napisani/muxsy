package core_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/facets/facetstest"
	"github.com/napisani/muxsy/internal/ui/picker/core"
	"github.com/napisani/muxsy/internal/ui/picker/core/coretest"
)

// agentsIn is session web with a window per pane, the last one shown, and a
// claude in each pane named.
func agentsIn(host string, panes []string, running ...string) (api.Session, []api.Agent) {
	session := api.Session{Host: host, ID: "$1", Name: "web"}
	var agents []api.Agent
	for index, pane := range panes {
		session.Windows = append(session.Windows, api.Window{ID: "@" + pane, Index: index, Active: index == len(panes)-1, Panes: []api.Pane{{ID: pane}}})
		if slices.Contains(running, pane) {
			agent := api.Agent{ID: "a" + pane, Kind: "claude", Pane: pane, State: api.AgentSettled}
			if host != api.LocalHost {
				agent.Host = host
			}
			agents = append(agents, agent)
		}
	}
	return session, agents
}

func openWith(fake *coretest.Fake, session api.Session, agents []api.Agent) *core.Core {
	return fake.NewCore(facetstest.List(api.SessionList{All: []api.Session{session}, Agents: agents}))
}

func TestAReplyGoesToTheRowsOnlyAgentOrTheOneItShows(t *testing.T) {
	for _, test := range []struct {
		name    string
		panes   []string
		running []string
		window  int
		want    string
		several bool
	}{
		{"the session's only agent", []string{"%1", "%2"}, []string{"%1"}, -1, "a%1", false},
		{"the shown window's of several", []string{"%1", "%2"}, []string{"%1", "%2"}, -1, "a%2", false},
		{"a window's own", []string{"%1", "%2"}, []string{"%1", "%2"}, 0, "a%1", false},
		{"none", []string{"%1"}, nil, -1, "", false},
		{"none in that window", []string{"%1", "%2"}, []string{"%2"}, 0, "", false},
		{"several, none shown", []string{"%1", "%2", "%3"}, []string{"%1", "%2"}, -1, "", true},
	} {
		session, agents := agentsIn(api.LocalHost, test.panes, test.running...)
		c := openWith(&coretest.Fake{}, session, agents)
		entry := core.Entry{Session: session}
		if test.window >= 0 {
			entry.Window = &session.Windows[test.window]
		}
		agent, err := c.ReplyTarget(entry)
		var none *core.NoTargetError
		if agent.ID != test.want || (err == nil) != (test.want != "") || (err != nil && (!errors.As(err, &none) || none.Several != test.several)) {
			t.Errorf("%s: agent=%q err=%v", test.name, agent.ID, err)
		}
	}
}

func TestSeveralAgentsInTheShownWindowAskForOne(t *testing.T) {
	session, agents := agentsIn(api.LocalHost, []string{"%1"}, "%1")
	session.Windows[0].Panes = append(session.Windows[0].Panes, api.Pane{ID: "%9"})
	agents = append(agents, api.Agent{ID: "a9", Kind: "pi", Pane: "%9", State: api.AgentSettled}, api.Agent{ID: "a8", Kind: "pi", Pane: "%7", State: api.AgentExited})
	c := openWith(&coretest.Fake{}, session, agents)
	if _, err := c.ReplyTarget(core.Entry{Session: session}); err == nil {
		t.Fatal("two agents in one window had a target")
	}
}

func TestAReplyIsTypedThenSentToTheAgentOnItsHost(t *testing.T) {
	session, agents := agentsIn("box", []string{"%1"}, "%1")
	fake := &coretest.Fake{Delivered: api.Send{State: api.SendSubmitted}}
	c := openWith(fake, session, agents)
	entry := core.Entry{Session: session}
	if err := c.OpenReply(entry); err != nil {
		t.Fatal(err)
	}
	for _, key := range []struct {
		action core.Action
		text   string
	}{{"", "fix it"}, {"", "é"}, {core.ReplyBackspace, ""}, {core.ReplyNewline, ""}, {"", "then test"}} {
		if task, err := c.ReplyInput(key.action, key.text, entry); task != nil || err != nil {
			t.Fatalf("%+v: task=%v err=%v", key, task != nil, err)
		}
	}
	if draft, open := c.Draft(); !open || draft != "fix it\nthen test" {
		t.Fatalf("draft=%q open=%v", draft, open)
	}
	task, err := c.ReplyInput(core.ReplySend, "", entry)
	if err != nil || task == nil {
		t.Fatalf("send: err=%v", err)
	}
	if _, open := c.Draft(); open {
		t.Fatal("the bar stayed open after sending")
	}
	sent := eventAs[core.ReplySent](t, task())
	if sent.Err != nil || sent.Send.State != api.SendSubmitted || sent.Kind != "claude" || sent.Session != "web" {
		t.Fatalf("sent=%+v", sent)
	}
	if want := []api.SendParams{{Agent: "box/a%1", Text: "fix it\nthen test"}}; !slices.Equal(fake.Sends, want) {
		t.Fatalf("sends=%+v", fake.Sends)
	}
}

func TestAnEmptyOrUnaddressedReplyStaysOpen(t *testing.T) {
	session, agents := agentsIn(api.LocalHost, []string{"%1"}, "%1")
	fake := &coretest.Fake{SendErr: errors.New("daemon down")}
	c := openWith(fake, session, agents)
	entry := core.Entry{Session: session}
	if err := c.OpenReply(core.Entry{Session: api.Session{Host: api.LocalHost, ID: "$2", Name: "solo"}}); err == nil {
		t.Fatal("a reply opened on a row without an agent")
	}
	c.OpenReply(entry)
	if _, err := c.ReplyInput(core.ReplySend, "", entry); err == nil {
		t.Fatal("an empty reply was sent")
	}
	c.ReplyInput("", "hello", entry)
	if _, err := c.ReplyInput(core.ReplySend, "", core.Entry{Session: api.Session{Name: "solo"}}); err == nil {
		t.Fatal("a reply was sent to a row without an agent")
	}
	if draft, open := c.Draft(); !open || draft != "hello" {
		t.Fatalf("a refused send lost the draft: %q open=%v", draft, open)
	}
	task, _ := c.ReplyInput(core.ReplySend, "", entry)
	if sent := eventAs[core.ReplySent](t, task()); sent.Err == nil {
		t.Fatalf("a refused send: %+v", sent)
	}
	c.OpenReply(entry)
	c.ReplyInput(core.ReplyCancel, "", entry)
	if _, open := c.Draft(); open {
		t.Fatal("cancel left the bar open")
	}
}

func TestAReplyThatFailsToSendComesBackOnTheNextCtrlE(t *testing.T) {
	session, agents := agentsIn(api.LocalHost, []string{"%1"}, "%1")
	c := openWith(&coretest.Fake{SendErr: errors.New("daemon down")}, session, agents)
	entry := core.Entry{Session: session}
	c.OpenReply(entry)
	c.ReplyInput("", "fix it", entry)
	task, _ := c.ReplyInput(core.ReplySend, "", entry)
	if !c.Apply(task()) {
		t.Fatal("the failed send was refused")
	}
	if _, open := c.Draft(); open {
		t.Fatal("the bar reopened by itself")
	}
	c.OpenReply(entry)
	if draft, _ := c.Draft(); draft != "fix it" {
		t.Fatalf("draft=%q", draft)
	}
	c.ReplyInput(core.ReplyCancel, "", entry)
	c.OpenReply(entry)
	if draft, _ := c.Draft(); draft != "" {
		t.Fatalf("a cancelled draft came back: %q", draft)
	}
}

func TestAnOpenReplyCannotBeSentToAReplacementAgent(t *testing.T) {
	session, agents := agentsIn(api.LocalHost, []string{"%1"}, "%1")
	c := openWith(&coretest.Fake{}, session, agents)
	entry := core.Entry{Session: session}
	if err := c.OpenReply(entry); err != nil {
		t.Fatal(err)
	}
	c.ReplyInput("", "for the first agent", entry)
	replacement := agents[0]
	replacement.ID = "a9"
	c.Apply(core.SnapshotChanged{Current: api.SessionList{All: []api.Session{session}, Agents: []api.Agent{replacement}}})
	if task, err := c.ReplyInput(core.ReplySend, "", entry); err == nil || task != nil {
		t.Fatalf("draft redirected to the replacement agent: task=%v err=%v", task != nil, err)
	}
	if draft, open := c.Draft(); !open || draft != "for the first agent" {
		t.Fatalf("the refusal lost the draft: %q open=%v", draft, open)
	}
}

func TestALateFailedReplyDoesNotFillAnotherAgentsEditor(t *testing.T) {
	session, agents := agentsIn(api.LocalHost, []string{"%1", "%2"}, "%1", "%2")
	c := openWith(&coretest.Fake{SendErr: errors.New("daemon down")}, session, agents)
	first := core.Entry{Session: session, Window: &session.Windows[0]}
	second := core.Entry{Session: session, Window: &session.Windows[1]}
	if err := c.OpenReply(first); err != nil {
		t.Fatal(err)
	}
	c.ReplyInput("", "for the first agent", first)
	send, err := c.ReplyInput(core.ReplySend, "", first)
	if err != nil || send == nil {
		t.Fatalf("send: task=%v err=%v", send != nil, err)
	}
	if err := c.OpenReply(second); err != nil {
		t.Fatal(err)
	}
	c.Apply(send())
	if draft, _ := c.Draft(); draft != "" {
		t.Errorf("the failed reply appeared in another agent's editor: %q", draft)
	}
	c.ReplyInput(core.ReplyCancel, "", second)
	if err := c.OpenReply(first); err != nil {
		t.Fatal(err)
	}
	if draft, _ := c.Draft(); draft != "for the first agent" {
		t.Errorf("the first agent's failed draft was lost: %q", draft)
	}
}

func TestASendWhoseDeliveryCannotBeFollowedSaysSo(t *testing.T) {
	session, agents := agentsIn(api.LocalHost, []string{"%1"}, "%1")
	c := openWith(&coretest.Fake{StatusErr: errors.New("status gone")}, session, agents)
	entry := core.Entry{Session: session}
	c.OpenReply(entry)
	c.ReplyInput("", "fix it", entry)
	task, _ := c.ReplyInput(core.ReplySend, "", entry)
	if sent := eventAs[core.ReplySent](t, task()); sent.Err != nil || sent.Following == nil || sent.Send.ID == "" {
		t.Fatalf("sent=%+v", sent)
	}
}
