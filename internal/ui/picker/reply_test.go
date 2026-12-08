package picker

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/ui/picker/core"
)

// agentRows are web, running a claude that has finished its turn, and solo,
// running none.
func agentRows() api.SessionList {
	web, agent := withAgent(Row{Host: api.LocalHost, ID: "$1", Name: "web"}, "%1", api.AgentSettled, api.OutcomeOK)
	agent.Kind = "claude"
	return api.SessionList{All: []Row{web, {Host: api.LocalHost, ID: "$2", Name: "solo"}}, Agents: []api.Agent{agent}}
}

func TestCtrlEOpensAReplyToTheSelectedAgentAndEnterSendsIt(t *testing.T) {
	fake := &fakeActions{Delivered: api.Send{State: api.SendSubmitted}}
	model := newModelFromSnapshot(agentRows(), fake)
	model.width, model.height = 120, 30
	model, _ = keys(t, model, key("r"), key("f"), key("i"), key("x"))
	updated, _ := model.Update(tea.PasteMsg{Content: " it\nnow"})
	model = asModel(t, updated)
	content := plain(model.View().Content)
	if !strings.Contains(content, "Reply to claude in web: fix it\n") || !strings.Contains(content, "                        now▌") || !strings.Contains(content, "⏎ send") {
		t.Fatalf("reply bar:\n%s", content)
	}
	if model.query != "" {
		t.Fatalf("the reply was typed into the filter: %q", model.query)
	}
	model, cmd := keys(t, model, special(tea.KeyEnter))
	model = settle(t, model, cmd)
	if want := []api.SendParams{{Agent: "a%1", Text: "fix it\nnow"}}; !slices.Equal(fake.Sends, want) {
		t.Fatalf("sends=%+v", fake.Sends)
	}
	if model.footer != "Sent to claude in web" || strings.Contains(plain(model.View().Content), "Reply to") {
		t.Fatalf("after sending: footer=%q", model.footer)
	}
}

func TestTheReplyFollowsTheSelectionAndEscapeOnlyClosesIt(t *testing.T) {
	fake := &fakeActions{}
	model := newModelFromSnapshot(agentRows(), fake)
	model.width, model.height = 120, 30
	model, _ = keys(t, model, key("r"), key("h"), key("i"), special(tea.KeyDown))
	if content := plain(model.View().Content); !strings.Contains(content, "Reply (no agent runs in solo): hi▌") {
		t.Fatalf("the target did not follow the selection:\n%s", content)
	}
	model, _ = keys(t, model, special(tea.KeyEnter))
	if len(fake.Sends) != 0 || !strings.Contains(plain(model.View().Content), "no agent runs in solo") {
		t.Fatalf("a reply went to a row without an agent: %+v", fake.Sends)
	}
	model, cmd := keys(t, model, special(tea.KeyEscape))
	if cmd != nil || strings.Contains(plain(model.View().Content), "Reply") {
		t.Fatalf("escape did more than close the reply: cmd=%v", cmd != nil)
	}
	model, _ = keys(t, model, key("r"))
	if !strings.Contains(model.footer, "Cannot reply: no agent runs in solo") {
		t.Fatalf("footer=%q", model.footer)
	}
}

func TestAHeldReplySaysWhyAndThatItWillGoIn(t *testing.T) {
	footer, tone := replyOutcome(core.ReplySent{Kind: "claude", Session: "web", Send: api.Send{State: api.SendHeld, Reason: "the agent is busy"}})
	if footer != "Queued for claude in web (the agent is busy); it goes in once it can" || tone != footerWarning {
		t.Fatalf("held: %q tone=%d", footer, tone)
	}
}

func TestALongReplyWrapsAtWordsAndTheListMakesRoomForIt(t *testing.T) {
	model := newModelFromSnapshot(agentRows(), &fakeActions{})
	model.width, model.height = 60, 30
	model, _ = keys(t, model, key("r"))
	updated, _ := model.Update(tea.PasteMsg{Content: "please look at the failing pricing test and tell me whether the cache key is to blame before changing anything"})
	model = asModel(t, updated)
	lines := strings.Split(plain(model.View().Content), "\n")
	if len(lines) != model.height {
		t.Fatalf("the view is %d rows tall, not %d", len(lines), model.height)
	}
	var reply []string
	for _, line := range lines {
		if strings.HasPrefix(line, "Reply to claude in web: ") || (len(reply) > 0 && strings.HasPrefix(line, strings.Repeat(" ", 24)) && strings.TrimSpace(line) != "") {
			reply = append(reply, line)
		}
	}
	if len(reply) < 3 {
		t.Fatalf("the reply did not wrap:\n%s", strings.Join(lines, "\n"))
	}
	for _, line := range reply {
		if len([]rune(line)) > model.width {
			t.Errorf("row wider than the screen: %q", line)
		}
		if strings.HasSuffix(strings.TrimSpace(line), "bl") || strings.HasPrefix(strings.TrimSpace(line), "ame") {
			t.Errorf("a word was cut: %q", line)
		}
	}
	if !strings.HasSuffix(strings.TrimSpace(reply[len(reply)-1]), "▌") {
		t.Fatalf("the cursor is not at the end: %q", reply[len(reply)-1])
	}
	if !strings.HasPrefix(lines[len(lines)-1], "⏎ send") {
		t.Fatalf("the keys moved: %q", lines[len(lines)-1])
	}
}
