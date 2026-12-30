package picker

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/ui/picker/core"
	"github.com/napisani/muxsy/internal/ui/picker/theme"
)

// webSession has an editor window and, shown, an agent window.
func webSession() Row {
	return Row{Host: api.LocalHost, ID: "$1", Name: "web", Windows: []api.Window{
		{ID: "@1", Index: 0, Name: "editor", Panes: []api.Pane{{ID: "%1"}}},
		{ID: "@2", Index: 1, Name: "agent", Active: true, Panes: []api.Pane{{ID: "%2"}}},
	}}
}

// keys sends keys in order and returns the model and the last command.
func keys(t *testing.T, model Model, pressed ...tea.KeyPressMsg) (Model, tea.Cmd) {
	t.Helper()
	var cmd tea.Cmd
	for _, key := range pressed {
		var updated tea.Model
		updated, cmd = model.Update(key)
		model = asModel(t, updated)
	}
	return model, cmd
}

// settle runs cmd and every command its messages lead to, as the program
// would, but no ticks, which wait.
func settle(t *testing.T, model Model, cmd tea.Cmd) Model {
	t.Helper()
	queue := []tea.Cmd{cmd}
	for len(queue) > 0 {
		next := queue[0]
		queue = queue[1:]
		if next == nil {
			continue
		}
		switch msg := next().(type) {
		case tea.BatchMsg:
			queue = append(queue, msg...)
		case nil, previewTicked, footerExpired:
		default:
			updated, more := model.Update(msg)
			model = asModel(t, updated)
			queue = append(queue, more)
		}
	}
	return model
}

func TestTabListsASessionsWindowsAndEnterOnOneSwitchesToIt(t *testing.T) {
	fake := &fakeActions{}
	model := newModel([]Row{webSession(), {Host: api.LocalHost, ID: "$2", Name: "solo"}}, fake)
	model.width, model.height = 100, 30
	if content := plain(model.View().Content); !strings.Contains(content, "web ▸2") || strings.Contains(content, "editor") {
		t.Fatalf("folded:\n%s", content)
	}
	model, _ = keys(t, model, special(tea.KeyTab))
	content := plain(model.View().Content)
	for _, want := range []string{"web ▾2", "├─ 0:editor", "└─ 1:agent *"} {
		if !strings.Contains(content, want) {
			t.Fatalf("unfolded misses %q:\n%s", want, content)
		}
	}
	model, _ = keys(t, model, special(tea.KeyDown), key("x"))
	if model.core.Mode() == core.ModeConfirm || len(model.core.Removing()) != 0 || !strings.Contains(model.footer, "session's own row") {
		t.Fatalf("a window row started a removal: footer=%q", model.footer)
	}
	_, cmd := keys(t, model, special(tea.KeyEnter))
	if cmd == nil {
		t.Fatal("enter on a window row switched nowhere")
	}
	cmd()
	if fake.LastSwitch().ID != "$1" || !slices.Equal(fake.Windows, []string{"@1"}) {
		t.Fatalf("switched=%v windows=%v", fake.Switched, fake.Windows)
	}

	model, _ = keys(t, model, special(tea.KeyTab))
	if model.selected != (core.EntryKey{Ref: local("$1")}) || strings.Contains(plain(model.View().Content), "editor") {
		t.Fatalf("tab on a window row left selected=%+v", model.selected)
	}
	model, _ = keys(t, model, key("w"))
	if !strings.Contains(plain(model.View().Content), "0:editor") {
		t.Fatal("ctrl-w did not list every session's windows")
	}
}

func TestThePreviewShowsTheSelectedRowsScreenWithOnlyItsColors(t *testing.T) {
	fake := &fakeActions{
		Remembered: map[string]string{core.SettingPreview: "on"},
		Screens: map[string]string{
			"$1":   "$ make\n\x1b[31mFAIL\x1b[0m\x1b]0;stolen title\x07\n\n",
			"$1@1": "editing",
			"$2":   "solo shell",
		},
		Replies: map[string]string{"a2": "All tests pass."},
	}
	claude := api.Agent{ID: "a2", Kind: "claude", Pane: "%2", State: api.AgentSettled, Outcome: api.OutcomeOK}
	model := newModelFromSnapshot(api.SessionList{All: []Row{webSession(), {Host: api.LocalHost, ID: "$2", Name: "solo"}}, Agents: []api.Agent{claude}}, fake)
	model.width, model.height = 80, 30
	model = settle(t, model, model.loadPreview())
	content := plain(model.View().Content)
	if !strings.Contains(content, "╭─ web › claude finished · terminal") || !strings.Contains(model.View().Content, "\x1b[31mFAIL") || strings.Contains(model.View().Content, "stolen title") {
		t.Fatalf("terminal preview:\n%s", content)
	}

	model, cmd := keys(t, model, special(tea.KeyDown))
	model = settle(t, model, cmd)
	if content := plain(model.View().Content); !strings.Contains(content, "solo shell") || !strings.Contains(content, "solo · terminal") {
		t.Fatalf("the preview did not follow the selection:\n%s", content)
	}

	model, cmd = keys(t, model, special(tea.KeyUp), key("t"))
	model = settle(t, model, cmd)
	if content := plain(model.View().Content); !strings.Contains(content, "web › claude finished") || !strings.Contains(content, "· conversation") || !strings.Contains(content, "All tests pass.") {
		t.Fatalf("agent preview:\n%s", content)
	}
	model, cmd = keys(t, model, special(tea.KeyTab), special(tea.KeyDown))
	model = settle(t, model, cmd)
	if content := plain(model.View().Content); !strings.Contains(content, "No agent runs in web; showing the terminal") || !strings.Contains(content, "editing") {
		t.Fatalf("a window without an agent:\n%s", content)
	}

	model, cmd = keys(t, model, key("v"))
	model = settle(t, model, cmd)
	if content := plain(model.View().Content); strings.Contains(content, "╭─") {
		t.Fatalf("hidden preview:\n%s", content)
	}
	if !slices.Equal(fake.Writes(core.SettingPreviewText), []string{"agent"}) || !slices.Equal(fake.Writes(core.SettingPreview), []string{"off"}) {
		t.Fatalf("writes text=%v preview=%v", fake.Writes(core.SettingPreviewText), fake.Writes(core.SettingPreview))
	}
}

func TestReplyPreviewUsesPickerColors(t *testing.T) {
	row, agent := withAgent(Row{Host: api.LocalHost, ID: "$1", Name: "web"}, "%1", api.AgentSettled, api.OutcomeOK)
	fake := &fakeActions{
		Remembered: map[string]string{core.SettingPreview: "on", core.SettingPreviewText: "agent"},
		Replies: map[string]string{agent.ID: "[docs](https://example.com)\n\n" +
			"`inlineCode`\n\n---\n\n```go\nvar result = 42\n```"},
	}
	custom := theme.CatppuccinMocha()
	custom.Key, custom.Filter = "#12ab34", "#56cd78"
	model := newModelWithAgents([]Row{row}, []api.Agent{agent}, fake).WithStyles(custom.Styles())
	model.width, model.height = 100, 40
	model = settle(t, model, model.loadPreview())
	output := model.View().Content

	for _, line := range strings.Split(output, "\n") {
		switch visible := stripANSI(line); {
		case strings.Contains(visible, "docs"):
			if !hexSequence(t, custom.Key, "38").MatchString(line) {
				t.Errorf("link did not use the picker accent: %q", line)
			}
		case strings.Contains(visible, "inlineCode"):
			if !hexSequence(t, custom.Filter, "38").MatchString(line) || strings.Contains(line, "48;5;236") {
				t.Errorf("inline code did not use the picker color without the preset background: %q", line)
			}
		case strings.Contains(visible, "var result"):
			if !hexSequence(t, "#f38ba8", "38").MatchString(line) {
				t.Errorf("code block did not use the Mocha keyword color: %q", line)
			}
		}
	}
	if visible := stripANSI(output); !strings.Contains(visible, "docs") || !strings.Contains(visible, "inlineCode") || !strings.Contains(visible, "var result") {
		t.Fatalf("reply was not rendered in full:\n%s", visible)
	}
}

func TestALongReplyShowsItsEndAndHowMuchCameBefore(t *testing.T) {
	lines := make([]string, 40)
	for index := range lines {
		lines[index] = "line " + string(rune('a'+index%26))
	}
	lines[len(lines)-1] = "the question?"
	fake := &fakeActions{
		Remembered: map[string]string{core.SettingPreview: "on", core.SettingPreviewText: "agent"},
		Replies:    map[string]string{"a%1": strings.Join(lines, "\n\n")},
	}
	web, agent := withAgent(Row{Host: api.LocalHost, ID: "$1", Name: "web"}, "%1", api.AgentSettled, api.OutcomeOK)
	model := newModelFromSnapshot(api.SessionList{All: []Row{web}, Agents: []api.Agent{agent}}, fake)
	model.width, model.height = 60, 24
	model = settle(t, model, model.loadPreview())
	content := plain(model.View().Content)
	if !strings.Contains(content, "the question?") || !strings.Contains(content, " more ─╮") {
		t.Fatalf("long reply:\n%s", content)
	}
	if got := len(strings.Split(content, "\n")); got != model.height {
		t.Fatalf("the view is %d rows, want %d:\n%s", got, model.height, content)
	}
}

// The preview names who started the agent and its labels after its state.
func TestThePreviewTitleShowsWhoStartedTheAgentAndItsLabels(t *testing.T) {
	fake := &fakeActions{Remembered: map[string]string{core.SettingPreview: "on"}, Screens: map[string]string{"$1": "$ make"}}
	claude := api.Agent{
		ID: "a2", Kind: "claude", Pane: "%2", State: api.AgentSettled, Outcome: api.OutcomeOK,
		Initiator: &api.Initiator{Kind: api.InitiatorAgent, ID: "g4"}, Labels: map[string]string{"job": "x"},
	}
	model := newModelFromSnapshot(api.SessionList{All: []Row{webSession()}, Agents: []api.Agent{claude}}, fake)
	model.width, model.height = 100, 30
	model = settle(t, model, model.loadPreview())
	if content := plain(model.View().Content); !strings.Contains(content, "web › claude finished · by g4 · job=x · terminal") {
		t.Fatalf("preview:\n%s", content)
	}
}

func TestAShortPopupHasNoRoomForThePreview(t *testing.T) {
	fake := &fakeActions{Remembered: map[string]string{core.SettingPreview: "on"}}
	model := newModelFromSnapshot(api.SessionList{All: []Row{{Host: api.LocalHost, ID: "$1", Name: "web"}}}, fake)
	model.width, model.height = 60, 15
	if content := plain(model.View().Content); strings.Contains(content, "╭─") {
		t.Fatalf("a preview with no room:\n%s", content)
	}
}

func TestAScreensBlankRunsShrinkToOneLine(t *testing.T) {
	got := compact([]string{"header", "", "  ", "\x1b[0m", "reply", "", "", "composer"})
	if want := []string{"header", "", "reply", "", "composer"}; !slices.Equal(got, want) {
		t.Fatalf("compact = %q, want %q", got, want)
	}
}

// On a wide popup the preview sits beside the list, from the column headings
// down, and every line keeps within the popup; a narrow one keeps it under.
func TestAWidePopupPutsThePreviewBesideTheList(t *testing.T) {
	fake := &fakeActions{Remembered: map[string]string{core.SettingPreview: "on"}, Screens: map[string]string{"$1": "$ make\nbuilt", "$2": "solo shell"}}
	model := newModelFromSnapshot(api.SessionList{All: []Row{webSession(), {Host: api.LocalHost, ID: "$2", Name: "solo"}}}, fake)
	model.width, model.height = 200, 30
	model = settle(t, model, model.loadPreview())
	lines := strings.Split(plain(model.View().Content), "\n")
	if len(lines) < 4 || !strings.Contains(lines[2], "SESSION") || !strings.Contains(lines[2], "╭─") {
		t.Fatalf("the box does not start beside the column headings:\n%s", strings.Join(lines, "\n"))
	}
	beside := false
	for _, line := range lines {
		beside = beside || strings.Contains(line, " solo ") && strings.Contains(line, "│")
	}
	if !beside {
		t.Fatalf("the solo row is not beside the box:\n%s", strings.Join(lines, "\n"))
	}
	for _, line := range lines {
		if width := ansi.StringWidth(line); width > model.width {
			t.Fatalf("a line is %d wide in a %d-wide popup: %q", width, model.width, line)
		}
	}

	model.width = 100
	for _, line := range strings.Split(plain(model.View().Content), "\n") {
		if strings.Contains(line, "SESSION") && strings.Contains(line, "╭─") {
			t.Fatalf("a narrow popup put the box beside the list: %q", line)
		}
	}
}

// A window tmux named after Pi's runtime is listed by the agent in it.
func TestAWindowNamedAfterItsAgentsRuntimeShowsTheAgent(t *testing.T) {
	row := Row{Host: api.LocalHost, ID: "$1", Name: "work", Windows: []api.Window{
		{ID: "@1", Index: 0, Name: "zsh", Active: true, Panes: []api.Pane{{ID: "%1", Active: true, Program: "zsh"}}},
		{ID: "@2", Index: 1, Name: "node", Panes: []api.Pane{{ID: "%2", Active: true, Program: "node"}}},
	}}
	pi := api.Agent{ID: "a2", Kind: "pi", Pane: "%2", State: api.AgentWorking}
	model := newModelWithAgents([]Row{row}, []api.Agent{pi}, &fakeActions{})
	model.width, model.height = 100, 20
	model, _ = keys(t, model, special(tea.KeyTab))
	content := plain(model.View().Content)
	if !strings.Contains(content, "1:pi") || strings.Contains(content, "1:node") {
		t.Fatalf("the window is not named for its agent:\n%s", content)
	}
}

func TestThePreviewShowsTheConversation(t *testing.T) {
	agent := api.Agent{ID: "a2", Kind: "claude", Pane: "%2", State: api.AgentSettled}
	fake := &fakeActions{
		Remembered:    map[string]string{core.SettingPreview: "on", core.SettingPreviewText: "agent"},
		Conversations: map[string][]api.Turn{"a2": {{Prompt: "Is it fixed?", Answer: "It is.", StepCount: 3}, {Prompt: "And the docs?", Answer: "Those too."}}},
	}
	model := newModelFromSnapshot(api.SessionList{All: []Row{webSession()}, Agents: []api.Agent{agent}}, fake)
	model.width, model.height = 80, 30
	model = settle(t, model, model.loadPreview())
	content := plain(model.View().Content)
	for _, want := range []string{"Is it fixed?", "Worked · 3 steps", "It is.", "And the docs?", "Those too."} {
		if !strings.Contains(content, want) {
			t.Errorf("%q is not in the preview:\n%s", want, content)
		}
	}
}

func TestAPreviewWithNoConversationSaysWhy(t *testing.T) {
	agent := api.Agent{ID: "a2", Kind: "claude", Pane: "%2", State: api.AgentSettled}
	fake := &fakeActions{
		Remembered: map[string]string{core.SettingPreview: "on", core.SettingPreviewText: "agent"},
		Replies:    map[string]string{"a2": "It is."},
	}
	model := newModelFromSnapshot(api.SessionList{All: []Row{webSession()}, Agents: []api.Agent{agent}}, fake)
	model.width, model.height = 80, 30
	model = settle(t, model, model.loadPreview())
	if content := plain(model.View().Content); !strings.Contains(content, "It is.") || !strings.Contains(content, "Only the last reply: the fake has no conversation") {
		t.Fatalf("preview:\n%s", content)
	}
}
