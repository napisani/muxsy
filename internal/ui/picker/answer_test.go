package picker

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/ui/picker/core"
)

// askingRows are web, running a claude that asks a question, and solo,
// running none.
func askingRows(state api.AgentState) api.SessionList {
	web, agent := withAgent(Row{Host: api.LocalHost, ID: "$1", Name: "web"}, "%1", state, "")
	agent.Kind = "claude"
	return api.SessionList{All: []Row{web, {Host: api.LocalHost, ID: "$2", Name: "solo"}}, Agents: []api.Agent{agent}}
}

func answeringModel(t *testing.T, fake *fakeActions) Model {
	t.Helper()
	fake.AgentScreens = map[string]string{"a%1": "Which file?\n❯ 1. probe.txt\n  2. other.txt"}
	model := newModelFromSnapshot(askingRows(api.AgentAwaitingInput), fake)
	model.width, model.height = 100, 30
	model, cmd := keys(t, model, key("r"))
	return settle(t, model, cmd)
}

// typeAhead presses keys one after another, as a person typing faster than
// the agent answers, then runs what they started.
func typeAhead(t *testing.T, model Model, pressed ...tea.KeyPressMsg) Model {
	t.Helper()
	var cmds []tea.Cmd
	for _, key := range pressed {
		var cmd tea.Cmd
		model, cmd = keys(t, model, key)
		cmds = append(cmds, cmd)
	}
	return settle(t, model, tea.Batch(cmds...))
}

// sent are the inputs as "keys@screen", in order.
func sent(fake *fakeActions) []string {
	var inputs []string
	for _, input := range fake.Inputs {
		inputs = append(inputs, strings.Join(input.Keys, " ")+input.Text+"@"+input.ScreenHash)
	}
	return inputs
}

// r on an agent that waits shows its screen and passes keys to it, each
// naming the screen the one before it left.
func TestROnAWaitingAgentAnswersItKeyByKey(t *testing.T) {
	fake := &fakeActions{}
	model := answeringModel(t, fake)
	content := plain(model.View().Content)
	for _, want := range []string{"answering web › claude asking a question", "❯ 1. probe.txt", "Answering a%1 (claude) in web", "^] stop answering"} {
		if !strings.Contains(content, want) {
			t.Fatalf("answer mode misses %q:\n%s", want, content)
		}
	}
	// The second key waits for the first's screen.
	model = typeAhead(t, model, special(tea.KeyDown), key("q"))
	model = typeAhead(t, model, special(tea.KeyEnter))
	if want := []string{"Down@h0", "q@h1", "Enter@h2"}; !slices.Equal(sent(fake), want) {
		t.Fatalf("inputs=%q, want %q", sent(fake), want)
	}
	if model.query != "" || !strings.Contains(plain(model.View().Content), "after 3") {
		t.Fatalf("query=%q:\n%s", model.query, plain(model.View().Content))
	}
	updated, pasted := model.Update(tea.PasteMsg{Content: "use staging"})
	model = settle(t, asModel(t, updated), pasted)
	model, _ = keys(t, model, ctrl(']'))
	if model.answering() {
		t.Fatal("^] left answer mode open")
	}
	model, _ = keys(t, model, key("j"))
	if inputs := sent(fake); len(inputs) != 4 || inputs[3] != "use staging@h3" {
		t.Fatalf("inputs=%q", inputs)
	}
	if model.answering() || model.footer != "" && !strings.Contains(model.footer, "Stopped answering") {
		t.Fatalf("after ^]: answering=%v footer=%q", model.answering(), model.footer)
	}
}

// A screen that moved on refuses the key, and the keys pressed for the
// screen that went go with it; the next key names the screen now shown.
func TestAChangedScreenDropsTheKeysPressedForIt(t *testing.T) {
	fake := &fakeActions{}
	model := answeringModel(t, fake)
	fake.Answer = func(params api.InputParams) (api.InputResult, error) {
		if params.ScreenHash == "h0" {
			now, _ := json.Marshal(api.InputResult{Agent: params.Agent, Screen: "a new question", ScreenHash: "h9"})
			return api.InputResult{}, &api.Error{Code: api.CodeScreenChanged, Message: "changed", Data: now}
		}
		return api.InputResult{Agent: params.Agent, Screen: "answered", ScreenHash: "h10", Changed: true, State: api.AgentAwaitingInput}, nil
	}
	model = typeAhead(t, model, special(tea.KeyDown), key("1"))
	if want := []string{"Down@h0"}; !slices.Equal(sent(fake), want) {
		t.Fatalf("inputs=%q, want %q", sent(fake), want)
	}
	if !strings.Contains(model.footer, "screen changed; look again") || !strings.Contains(plain(model.View().Content), "a new question") {
		t.Fatalf("footer=%q:\n%s", model.footer, plain(model.View().Content))
	}
	typeAhead(t, model, key("2"))
	if inputs := sent(fake); len(inputs) != 2 || inputs[1] != "2@h9" {
		t.Fatalf("inputs=%q", inputs)
	}
}

// Once the list says the agent waits on nothing, the answer closes and keys
// are the picker's again.
func TestAnAnswerEndsWhenTheAgentStopsWaiting(t *testing.T) {
	fake := &fakeActions{}
	model := answeringModel(t, fake)
	updated, _ := model.Update(core.SnapshotChanged{Current: askingRows(api.AgentWorking)})
	model = asModel(t, updated)
	if model.answering() || model.footer != "a%1 no longer waits; stopped answering" {
		t.Fatalf("answering=%v footer=%q", model.answering(), model.footer)
	}
}

// An agent at rest is replied to, not answered.
func TestROnAnAgentAtRestOpensTheReply(t *testing.T) {
	fake := &fakeActions{}
	model := newModelFromSnapshot(askingRows(api.AgentSettled), fake)
	model, _ = keys(t, model, key("r"))
	if model.answering() || model.core.Mode() != core.ModeReply {
		t.Fatalf("mode=%s", model.core.Mode())
	}
}

func TestAKeyPressIsWhatTheAgentWouldGet(t *testing.T) {
	alt := func(code rune) tea.KeyPressMsg { return tea.KeyPressMsg(tea.Key{Code: code, Mod: tea.ModAlt}) }
	for _, test := range []struct {
		press tea.KeyPressMsg
		want  []string
	}{
		{special(tea.KeyEnter), []string{"Enter"}},
		{special(tea.KeyEscape), []string{"Escape"}},
		{special(tea.KeySpace), []string{"Space"}},
		{tea.KeyPressMsg(tea.Key{Code: tea.KeyTab, Mod: tea.ModShift}), []string{"BTab"}},
		{key("é"), []string{"é"}},
		{tea.KeyPressMsg(tea.Key{Code: 'a', ShiftedCode: 'A', Text: "A", Mod: tea.ModShift}), []string{"A"}},
		// tmux merges an Escape and the key after it into one Alt key.
		{alt('j'), []string{"Escape", "j"}},
		{ctrl('c'), nil},
	} {
		if got := answerKeys(test.press); !slices.Equal(got, test.want) {
			t.Errorf("%s: %q, want %q", test.press.String(), got, test.want)
		}
	}
}

// The picker passes on exactly the keys the daemon presses by name.
func TestThePickerPassesOnTheKeysTheDaemonPresses(t *testing.T) {
	var passed []string
	for _, name := range answerNames {
		passed = append(passed, name)
	}
	slices.Sort(passed)
	if want := slices.Sorted(slices.Values(api.InputKeys)); !slices.Equal(passed, want) {
		t.Fatalf("the picker passes %v; the daemon presses %v", passed, want)
	}
}

// A paste is typed on one line, so a trailing newline submits nothing.
func TestAPasteIsTypedWithoutItsNewlines(t *testing.T) {
	fake := &fakeActions{}
	model := answeringModel(t, fake)
	updated, cmd := model.Update(tea.PasteMsg{Content: "use\nstaging\r\n"})
	settle(t, asModel(t, updated), cmd)
	if inputs := sent(fake); len(inputs) != 1 || inputs[0] != "use staging@h0" {
		t.Fatalf("inputs=%q", inputs)
	}
}
