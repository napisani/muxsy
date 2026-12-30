package picker

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/ui/picker/core"
)

// lastLines are a view's status line and key line, as a person reads them.
func lastLines(t *testing.T, model Model) (status, keyLine string) {
	t.Helper()
	lines := strings.Split(plain(model.View().Content), "\n")
	return lines[len(lines)-2], lines[len(lines)-1]
}

func TestAnErrorStaysAboveTheKeysAndTheHelpKeepsIt(t *testing.T) {
	fake := &fakeActions{SwitchErr: fmt.Errorf("switch: %w", api.ErrNoClient)}
	model := newModel([]Row{{Host: api.LocalHost, ID: "$1", Name: "web"}}, fake)
	model.width, model.height = 100, 20
	model, cmd := keys(t, model, special(tea.KeyEnter))
	model = settle(t, model, cmd)
	status, keyLine := lastLines(t, model)
	if status != "✗ Could not switch: no terminal shows this picker; open it from a key binding in your multiplexer" || !strings.HasPrefix(keyLine, "⏎ switch") {
		t.Fatalf("status=%q keys=%q", status, keyLine)
	}
	model, _ = keys(t, model, key("s"))
	if status, _ := lastLines(t, model); !strings.HasPrefix(status, "✗ Could not switch") {
		t.Fatalf("a later key cleared the error: %q", status)
	}
	model.height = 130
	model, _ = keys(t, model, key("?"))
	if content := plain(model.View().Content); !strings.Contains(content, "Messages") || !strings.Contains(content, "✗ Could not switch") {
		t.Fatalf("help without the error:\n%s", content)
	}
}

func TestADoneMessageClearsItself(t *testing.T) {
	model := newModel([]Row{{Host: api.LocalHost, ID: "$1", Name: "web"}}, &fakeActions{})
	model.width, model.height = 100, 20
	updated, clear := model.Update(core.ReviewOpened{})
	model = asModel(t, updated)
	if model.footer == "" || clear == nil {
		t.Fatalf("footer=%q clear=%v", model.footer, clear != nil)
	}
	updated, _ = model.Update(clear())
	if model = asModel(t, updated); model.footer != "" {
		t.Fatalf("done message stayed: %q", model.footer)
	}
	if status, _ := lastLines(t, model); status != "" {
		t.Fatalf("status=%q", status)
	}
}

func TestTheHelpListsEveryKeyAndWhatTheMarksMean(t *testing.T) {
	model := newModel([]Row{{Host: api.LocalHost, ID: "$1", Name: "web"}}, &fakeActions{})
	model.width, model.height = 100, 130
	model, _ = keys(t, model, key("?"))
	content := plain(model.View().Content)
	for _, want := range []string{"Move", "Session", "Agent", "Preview and picker", "r", "reply", "w", "every session's windows",
		"In the search", "esc", "normal mode", "While replying", "⌥⏎", "While answering", "^]", "stop answering",
		"Marks", "💬", "an agent asking a question", "⏸", "an agent waiting on something on its screen", "its checks passed, failed, still running", "No warnings or errors this launch"} {
		if !strings.Contains(content, want) {
			t.Fatalf("help misses %q:\n%s", want, content)
		}
	}
	if _, keyLine := lastLines(t, model); keyLine != "↑/↓ k/j scroll  esc close" {
		t.Fatalf("help keys=%q", keyLine)
	}
	model, _ = keys(t, model, key("q"))
	if model.core.Mode() == core.ModeHelp || model.query != "" {
		t.Fatalf("q did not close the help: mode=%s query=%q", model.core.Mode(), model.query)
	}
	model.height = 10
	model, _ = keys(t, model, key("?"), special(tea.KeyDown), special(tea.KeyDown))
	if !strings.Contains(plain(model.View().Content), "Session") || model.helpOffset != 2 {
		t.Fatalf("help did not scroll: offset=%d", model.helpOffset)
	}
}

func TestRemovingAsksFirstAndNamesWhatGoes(t *testing.T) {
	web, agent := withAgent(Row{Host: "box", ID: "$1", Name: "web"}, "%1", api.AgentSettled, api.OutcomeOK)
	web.Windows = append(web.Windows, api.Window{ID: "@2", Panes: []api.Pane{{ID: "%2"}}})
	agent.Kind, agent.Host = "claude", "box"
	fake := &fakeActions{}
	model := newModelFromSnapshot(api.SessionList{All: []Row{web}, Agents: []api.Agent{agent}, HostStates: linked("box")}, fake)
	model.width, model.height = 100, 20
	model, cmd := keys(t, model, key("x"))
	status, keyLine := lastLines(t, model)
	if cmd != nil || status != "Remove web on box? It ends its 2 windows and claude (box/a%1)." || keyLine != "⏎/x remove  esc keep" {
		t.Fatalf("status=%q keys=%q", status, keyLine)
	}
	model, _ = keys(t, model, key("z"), special(tea.KeyEscape))
	if model.core.Mode() == core.ModeConfirm || len(model.core.Removing()) != 0 || model.query != "" {
		t.Fatalf("escape removed or typed: confirming=%v query=%q", model.core.Mode() == core.ModeConfirm, model.query)
	}
	model, _ = keys(t, model, key("x"))
	model, cmd = keys(t, model, special(tea.KeyEnter))
	if cmd == nil || len(model.core.Removing()) != 1 {
		t.Fatalf("enter did not remove: %v", model.core.Removing())
	}
}

func TestAConfirmationEndsWhenItsSessionGoes(t *testing.T) {
	fake := &fakeActions{}
	model := newModel([]Row{{Host: api.LocalHost, ID: "$1", Name: "web"}, {Host: api.LocalHost, ID: "$2", Name: "api"}}, fake)
	model, _ = keys(t, model, key("x"))
	updated, _ := model.Update(core.SnapshotChanged{Current: api.SessionList{All: []Row{{Host: api.LocalHost, ID: "$2", Name: "api"}}}})
	if model = asModel(t, updated); model.core.Mode() == core.ModeConfirm || !strings.Contains(model.footer, "web is gone") {
		t.Fatalf("confirming=%v footer=%q", model.core.Mode() == core.ModeConfirm, model.footer)
	}
}

func TestTheKeyLineOffersOnlyWhatTheRowCanDo(t *testing.T) {
	web, agent := withAgent(Row{Host: api.LocalHost, ID: "$1", Name: "web", Metadata: api.Metadata{Review: api.LineReview{ID: "7", Label: "#7"}}}, "%1", api.AgentSettled, api.OutcomeOK)
	web.Windows = append(web.Windows, api.Window{ID: "@2", Index: 1, Panes: []api.Pane{{ID: "%2"}}})
	agent.Kind = "claude"
	model := newModelFromSnapshot(api.SessionList{All: []Row{web, {Host: api.LocalHost, ID: "$2", Name: "solo"}}, Agents: []api.Agent{agent}}, &fakeActions{})
	model.width, model.height = 200, 20
	for _, test := range []struct {
		keys []tea.KeyPressMsg
		has  []string
		lack []string
	}{
		{nil, []string{"r reply", "tab windows", "x remove", "o review"}, []string{"t conversation/terminal"}},
		{[]tea.KeyPressMsg{special(tea.KeyTab), special(tea.KeyDown)}, []string{"r reply", "tab windows", "o review"}, []string{"x remove"}},
		{[]tea.KeyPressMsg{special(tea.KeyDown), special(tea.KeyDown)}, []string{"x remove"}, []string{"r reply", "tab", "o review"}},
	} {
		model, _ = keys(t, model, test.keys...)
		_, keyLine := lastLines(t, model)
		for _, want := range test.has {
			if !strings.Contains(keyLine, want) {
				t.Errorf("%q lacks %q", keyLine, want)
			}
		}
		for _, unwanted := range test.lack {
			if strings.Contains(keyLine, unwanted) {
				t.Errorf("%q has %q", keyLine, unwanted)
			}
		}
	}
}

func TestTheHeaderSaysWhoWaitsAndWhichHostsAreDown(t *testing.T) {
	web, waiting := withAgent(Row{Host: api.LocalHost, ID: "$1", Name: "web"}, "%1", api.AgentAwaitingApproval, "")
	_, done := withAgent(Row{}, "%2", api.AgentSettled, api.OutcomeOK)
	web.Windows = append(web.Windows, api.Window{ID: "@2", Panes: []api.Pane{{ID: "%2"}}})
	model := newModelFromSnapshot(api.SessionList{All: []Row{web}, Agents: []api.Agent{waiting, done}, HostStates: []api.HostState{
		{Name: "box", Freshness: api.Stale, ScannedAt: time.Now().Add(-3 * time.Minute)}, {Name: "lab", Err: "ssh: no route"},
	}}, &fakeActions{})
	model.width, model.height = 120, 20
	if header := strings.Split(plain(model.View().Content), "\n")[0]; !strings.HasPrefix(header, "muxsy · 1 session · 2 agents, 1 waiting · box stale 3m · lab unreachable") {
		t.Fatalf("header=%q", header)
	}
}

func TestTheSelectionShowsAsABarWithoutColor(t *testing.T) {
	model := newModel([]Row{{Host: api.LocalHost, ID: "$1", Name: "web"}, {Host: api.LocalHost, ID: "$2", Name: "api"}}, &fakeActions{})
	lines := strings.Split(plain(model.View().Content), "\n")
	if !strings.HasPrefix(lines[3], "▌") || strings.HasPrefix(lines[4], "▌") {
		t.Fatalf("rows:\n%s\n%s", lines[3], lines[4])
	}
}

func TestARepliesMarkdownRendersAndPagesBack(t *testing.T) {
	var reply strings.Builder
	reply.WriteString("# Plan\n\nI fixed the **cache key** in `pricing.go`, see [the docs](https://example.com).\n\n")
	for index := range 30 {
		fmt.Fprintf(&reply, "- step %d\n", index)
	}
	reply.WriteString("\nShould I go on?")
	fake := &fakeActions{
		Remembered: map[string]string{core.SettingPreview: "on", core.SettingPreviewText: "agent"},
		Replies:    map[string]string{"a%1": reply.String()},
	}
	web, agent := withAgent(Row{Host: api.LocalHost, ID: "$1", Name: "web"}, "%1", api.AgentSettled, api.OutcomeOK)
	agent.Activity.LastActivity = time.Now()
	agent.Resources.Failure = "rate_limit"
	model := newModelFromSnapshot(api.SessionList{All: []Row{web}, Agents: []api.Agent{agent}}, fake)
	model.width, model.height = 80, 24
	model = settle(t, model, model.loadPreview())
	content := model.View().Content
	if strings.Contains(content, "\x1b]8") || strings.Contains(content, "**") || !strings.Contains(plain(content), "Should I go on?") {
		t.Fatalf("rendered:\n%s", content)
	}
	if strings.Contains(plain(content), "cache key") || !strings.Contains(plain(content), "more ─╮") {
		t.Fatalf("the reply's end is not what shows:\n%s", plain(content))
	}
	model, _ = keys(t, model, special(tea.KeyPgUp), special(tea.KeyPgUp), special(tea.KeyPgUp), special(tea.KeyPgUp))
	paged := plain(model.View().Content)
	if !strings.Contains(paged, "Plan") || !strings.Contains(paged, "cache key") || !strings.Contains(paged, "newer ─╮") || strings.Contains(paged, "Should I go on?") {
		t.Fatalf("paged back:\n%s", paged)
	}
	model, _ = keys(t, model, special(tea.KeyPgDown), special(tea.KeyPgDown), special(tea.KeyPgDown), special(tea.KeyPgDown))
	if model.previewScroll != 0 {
		t.Fatalf("paging forward stopped at %d", model.previewScroll)
	}
}

func TestAFailureSaysWhatToDo(t *testing.T) {
	for err, want := range map[error]string{
		fmt.Errorf("x: %w", api.ErrSessionGone): "Could not switch: the session is gone",
		errors.New("plain"):                     "Could not switch: plain",
	} {
		if got := failure("switch", err); got != want {
			t.Errorf("%v: %q", err, got)
		}
	}
}

// A session showing its editor, with its agent in another window: the title
// and the reply both come from that agent.
func TestTheReplyAndItsTitleNameTheSameAgent(t *testing.T) {
	web := webSession()
	web.Windows[0].Active, web.Windows[1].Active = true, false
	claude := api.Agent{ID: "a2", Kind: "claude", Pane: "%2", State: api.AgentWorking}
	fake := &fakeActions{
		Remembered: map[string]string{core.SettingPreview: "on", core.SettingPreviewText: "agent"},
		Replies:    map[string]string{"a2": "Halfway there."},
	}
	model := newModelFromSnapshot(api.SessionList{All: []Row{web}, Agents: []api.Agent{claude}}, fake)
	model.width, model.height = 80, 24
	model = settle(t, model, model.loadPreview())
	if content := plain(model.View().Content); !strings.Contains(content, "web › claude working") || !strings.Contains(content, "Halfway there.") || strings.Contains(content, "No agent") {
		t.Fatalf("title and body disagree:\n%s", content)
	}
}

func TestANewReplyOpensAtItsNewestLines(t *testing.T) {
	var reply strings.Builder
	for index := range 40 {
		fmt.Fprintf(&reply, "paragraph %d\n\n", index)
	}
	web, agent := withAgent(Row{Host: api.LocalHost, ID: "$1", Name: "web"}, "%1", api.AgentSettled, api.OutcomeOK)
	fake := &fakeActions{
		Remembered: map[string]string{core.SettingPreview: "on", core.SettingPreviewText: "agent"},
		Replies:    map[string]string{"a%1": reply.String()},
	}
	model := newModelFromSnapshot(api.SessionList{All: []Row{web}, Agents: []api.Agent{agent}}, fake)
	model.width, model.height = 80, 24
	model = settle(t, model, model.loadPreview())
	model, _ = keys(t, model, special(tea.KeyPgUp))
	if model.previewScroll == 0 {
		t.Fatal("paging back did nothing")
	}
	fake.Replies["a%1"] = "A new answer."
	model = settle(t, model, model.loadPreview())
	if model.previewScroll != 0 || !strings.Contains(plain(model.View().Content), "A new answer.") {
		t.Fatalf("scroll=%d after a new reply", model.previewScroll)
	}
}

// A reply shows plain, without the escapes it carries, until its rendering
// arrives off the input loop.
func TestAReplyShowsPlainUntilItRenders(t *testing.T) {
	web, agent := withAgent(Row{Host: api.LocalHost, ID: "$1", Name: "web"}, "%1", api.AgentSettled, api.OutcomeOK)
	fake := &fakeActions{
		Remembered: map[string]string{core.SettingPreview: "on", core.SettingPreviewText: "agent"},
		Replies:    map[string]string{"a%1": "**bold** \x1b]8;;https://x\x07link"},
	}
	model := newModelFromSnapshot(api.SessionList{All: []Row{web}, Agents: []api.Agent{agent}}, fake)
	model.width, model.height = 80, 24
	updated, render := model.Update(model.loadPreview()())
	model = asModel(t, updated)
	if content := model.View().Content; !strings.Contains(content, "**bold**") || strings.Contains(content, "\x1b]8") || render == nil {
		t.Fatalf("before rendering (render=%v):\n%s", render != nil, content)
	}
	model = settle(t, model, render)
	if content := plain(model.View().Content); strings.Contains(content, "**bold**") || !strings.Contains(content, "bold") {
		t.Fatalf("after rendering:\n%s", content)
	}
}

func TestARepeatedMessageGetsItsOwnClear(t *testing.T) {
	model := newModel([]Row{{Host: api.LocalHost, ID: "$1", Name: "web"}}, &fakeActions{})
	model.core.Apply(core.EnrichFinished{Ref: local("$1")})
	model, first := keys(t, model, key("o"))
	firstClear := first()
	model, _ = keys(t, model, key("o"))
	updated, _ := model.Update(firstClear)
	if model = asModel(t, updated); model.footer != "The session has no review" {
		t.Fatalf("the first message's clear cleared the second: %q", model.footer)
	}
}

func TestAReplysOutcomeSaysWhereItIs(t *testing.T) {
	for _, test := range []struct {
		sent core.ReplySent
		want string
		tone footerTone
	}{
		{core.ReplySent{Send: api.Send{ID: "m3", State: api.SendQueued}}, "Still delivering to claude in web; `muxsy agent wait m3` follows it", footerWarning},
		{core.ReplySent{Send: api.Send{ID: "m3", State: api.SendSubmitting}, Following: errors.New("gone")}, "Could not follow the reply to claude in web: gone; `muxsy agent wait m3` follows it", footerWarning},
		{core.ReplySent{Err: errors.New("refused")}, "Could not send the reply: refused; r brings it back", footerError},
		{core.ReplySent{Send: api.Send{State: api.SendSubmitted}}, "Sent to claude in web", footerSuccess},
	} {
		test.sent.Kind, test.sent.Session = "claude", "web"
		if text, tone := replyOutcome(test.sent); text != test.want || tone != test.tone {
			t.Errorf("%+v: %q tone=%d", test.sent.Send, text, tone)
		}
	}
}
