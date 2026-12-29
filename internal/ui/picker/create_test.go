package picker

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/ui/picker/core"
)

// linked are the states of links to the named hosts.
func linked(names ...string) []api.HostState {
	states := make([]api.HostState, 0, len(names))
	for _, name := range names {
		states = append(states, api.HostState{Name: name, Freshness: api.Live})
	}
	return states
}

func typeText(t *testing.T, model Model, text string) Model {
	t.Helper()
	for _, r := range text {
		updated, _ := model.Update(key(string(r)))
		model = asModel(t, updated)
	}
	return model
}

// openForm presses Ctrl-A and delivers the hosts' repos.
func openForm(t *testing.T, model Model) Model {
	t.Helper()
	updated, load := model.Update(key("c"))
	model = asModel(t, updated)
	if load == nil {
		t.Fatal("the form loads no repos")
	}
	return deliver(t, model, load)
}

// formOf is the core's open form, the zero form when none is.
func formOf(model Model) core.CreateForm {
	form, _ := model.core.CreateForm()
	return form
}

func formOpen(model Model) bool {
	_, open := model.core.CreateForm()
	return open
}

// deliver runs cmd, and each command of a batch, feeding the results back.
func deliver(t *testing.T, model Model, cmd tea.Cmd) Model {
	t.Helper()
	message := cmd()
	if batch, ok := message.(tea.BatchMsg); ok {
		for _, each := range batch {
			model = deliver(t, model, each)
		}
		return model
	}
	updated, _ := model.Update(message)
	return asModel(t, updated)
}

// press sends keys, running what each starts, until the picker quits.
func press(t *testing.T, model Model, keys ...tea.KeyPressMsg) (Model, bool) {
	t.Helper()
	for _, pressed := range keys {
		updated, cmd := model.Update(pressed)
		model = asModel(t, updated)
		for cmd != nil {
			message := cmd()
			if _, quit := message.(tea.QuitMsg); quit {
				return model, true
			}
			updated, cmd = model.Update(message)
			model = asModel(t, updated)
		}
	}
	return model, false
}

func withRepos() *fakeActions {
	return &fakeActions{
		HostRepos: map[string][]api.Repo{
			api.LocalHost: {{Name: "monorepo", Root: "/code/monorepo", ReviewNoun: "pull request"}},
			"supermicro":  {{Name: "monorepo", Root: "/srv/monorepo"}},
		},
		HostAgents: map[string]api.AgentKinds{
			api.LocalHost: {Default: "pi", Installed: []string{"claude", "pi"}},
			"supermicro":  {Default: "codex", Installed: []string{"codex"}},
		},
	}
}

// onRow is a picker over a local session in monorepo and supermicro.
func onRow(actions *fakeActions) Model {
	row := Row{Host: api.LocalHost, ID: "$1", Name: "monorepo"}
	row.Metadata.Project = "monorepo"
	return newModelFromSnapshot(api.SessionList{All: []Row{row}, HostStates: linked("supermicro")}, actions)
}

func tab(n int) []tea.KeyPressMsg {
	keys := make([]tea.KeyPressMsg, n)
	for index := range keys {
		keys[index] = special(tea.KeyTab)
	}
	return keys
}

func TestCtrlAOpensTheFormOnTheSelectedRowsHostAndRepoWithThePromptFocused(t *testing.T) {
	model := openForm(t, onRow(withRepos()))
	form := formOf(model)
	if options, chosen := form.Choices(core.FieldRepo); form.Host().Host != api.LocalHost || options[chosen] != "monorepo" || form.Focus() != core.FieldPrompt {
		t.Fatalf("host=%s repo=%v/%d focus=%s", form.Host().Host, options, chosen, form.Focus())
	}
}

func TestTheFormMakesAPlainSessionInARepoRoot(t *testing.T) {
	actions := withRepos()
	if _, quit := press(t, openForm(t, onRow(actions)), special(tea.KeyEnter)); !quit || !reflect.DeepEqual(actions.Created, []string{"local/monorepo /code/monorepo unique"}) {
		t.Fatalf("created=%v quit=%v", actions.Created, quit)
	}
}

func TestAPromptStartsTheHostsDefaultAgent(t *testing.T) {
	actions := withRepos()
	model := typeText(t, openForm(t, onRow(actions)), "fix the test")
	if _, quit := press(t, model, special(tea.KeyEnter)); !quit || !reflect.DeepEqual(actions.Created, []string{"local/monorepo /code/monorepo unique pi: fix the test"}) {
		t.Fatalf("created=%v quit=%v", actions.Created, quit)
	}
}

func TestTheFormMakesAWorktreeOnAnotherHostWithAChosenAgent(t *testing.T) {
	actions := withRepos()
	model := typeText(t, openForm(t, onRow(actions)), "bump it")
	// prompt -> agent -> model -> host: supermicro, whose monorepo is chosen by letter.
	model, _ = press(t, model, append(tab(3), special(tea.KeyRight), special(tea.KeyTab))...)
	model = typeText(t, model, "m")
	model, _ = press(t, model, special(tea.KeyTab), special(tea.KeyTab), special(tea.KeyRight), special(tea.KeyTab))
	model = typeText(t, model, "feat")
	if _, quit := press(t, model, special(tea.KeyEnter)); !quit || !reflect.DeepEqual(actions.Created, []string{"supermicro:/srv/monorepo@feat codex: bump it"}) {
		t.Fatalf("created=%v quit=%v form=%+v", actions.Created, quit, formOf(model))
	}
}

func TestSourceWarningsStayVisibleUntilTheUserSwitches(t *testing.T) {
	actions := withRepos()
	actions.OpenWarnings = []string{"Review the fork, then run muxsy worktree setup --files pr-9"}
	model := openForm(t, onRow(actions))
	model.width, model.height = 90, 16
	model, _ = press(t, model, append(tab(3), special(tea.KeyRight), special(tea.KeyRight), special(tea.KeyTab))...)
	model = typeText(t, model, "9")
	model, quit := press(t, model, special(tea.KeyEnter))
	if quit || len(actions.Switched) > 0 || !strings.Contains(plain(model.View().Content), "muxsy worktree setup --files pr-9") {
		t.Fatalf("quit=%v switched=%v\n%s", quit, actions.Switched, plain(model.View().Content))
	}
	if _, quit := press(t, model, special(tea.KeyEnter)); !quit || len(actions.Created) != 1 || len(actions.Switched) != 1 || actions.Switched[0].ID != "$new" {
		t.Fatalf("quit=%v created=%v switched=%v", quit, actions.Created, actions.Switched)
	}
}

func TestAClosedFormsChoicesDoNotFillTheNextOne(t *testing.T) {
	actions := withRepos()
	model := onRow(actions)
	updated, stale := model.Update(key("c"))
	model, _ = press(t, asModel(t, updated), special(tea.KeyEscape))
	updated, load := model.Update(key("c"))
	model = deliver(t, deliver(t, asModel(t, updated), stale), load)
	if options, _ := formOf(model).Choices(core.FieldRepo); len(options) != 2 {
		t.Fatalf("repo options=%v", options)
	}
}

func TestAHomeSessionNeedsANameAndKeepsTheFormOnError(t *testing.T) {
	actions := withRepos()
	actions.CreateErr = errors.New("duplicate session: main")
	model := newModel([]Row{{Host: api.LocalHost, ID: "$1", Name: "main"}}, actions)
	model, _ = press(t, openForm(t, model), special(tea.KeyEnter))
	if model.footer != "Type a session name" || len(actions.Created) != 0 {
		t.Fatalf("footer=%q created=%v", model.footer, actions.Created)
	}
	model, _ = press(t, model, tab(3)...)
	model = typeText(t, model, "main")
	model, quit := press(t, model, special(tea.KeyEnter))
	if quit || !formOpen(model) || formOf(model).Text(core.FieldName) != "main" || model.footer != "Could not create the session: duplicate session: main" || model.footerTone != footerError {
		t.Fatalf("form=%+v footer=%q quit=%v", formOf(model), model.footer, quit)
	}
}

func TestEscClosesTheFormAndRemovalsBlockIt(t *testing.T) {
	model := openForm(t, onRow(withRepos()))
	model, quit := press(t, model, special(tea.KeyEscape))
	if formOpen(model) || quit {
		t.Fatalf("open=%v quit=%v", formOpen(model), quit)
	}
	model.core.Remove(model.core.Rows()[0])
	updated, _ := model.Update(key("c"))
	model = asModel(t, updated)
	if formOpen(model) || !strings.Contains(model.footer, "Wait for removals") {
		t.Fatalf("open=%v footer=%q", formOpen(model), model.footer)
	}
}

func TestViewShowsTheFormsFieldsAndWhatEnterMakes(t *testing.T) {
	actions := withRepos()
	actions.AgentsErr = map[string]error{"maclab": errors.New("unreachable")}
	model := onRow(actions)
	model.width, model.height = 110, 16
	model = typeText(t, openForm(t, model), "fix it")
	content := plain(model.View().Content)
	for _, want := range []string{"New session", "Host", "Repo", "monorepo", "Start from", "Open as", "› ", "Prompt", "fix it▌", "Agent", "pi",
		"Creates a session running pi with the prompt in /code/monorepo, on local", "tab/⇧tab field", "type to fill or jump", "⏎ create and switch"} {
		if !strings.Contains(content, want) {
			t.Fatalf("view missing %q:\n%s", want, content)
		}
	}
	model, _ = press(t, model, tab(3)...)
	content = model.View().Content
	if !strings.Contains(content, " local ") || !strings.Contains(content, " supermicro ") {
		t.Fatalf("the focused host shows no choices:\n%s", content)
	}
}

// Without a prompt, a worktree's session is what its layout says, which may
// start an agent; the summary does not call it plain.
func TestAWorktreeWithoutAPromptIsLaidOutAsTheRepoSays(t *testing.T) {
	model := onRow(withRepos())
	model.width, model.height = 140, 16
	model = openForm(t, model)
	// prompt -> host -> repo -> start -> open as: new worktree, then its name.
	model, _ = press(t, model, append(tab(4), special(tea.KeyRight), special(tea.KeyTab))...)
	model = typeText(t, model, "feat/x")
	if content := model.View().Content; !strings.Contains(content, "Creates a session laid out as the repo says in a worktree, on local, named feat-x") {
		t.Fatalf("view:\n%s", content)
	}
}

// Another host's repo names, agents and errors reach the terminal without
// their control characters.
func TestTheFormPrintsNoControlCharactersFromAnotherHost(t *testing.T) {
	actions := withRepos()
	actions.HostRepos["supermicro"] = []api.Repo{{Name: "evil\x1b]0;owned\x07", Root: "/srv/evil"}}
	actions.ReposErr = map[string]error{}
	actions.AgentsErr = map[string]error{"supermicro": errors.New("down\x1b[2J")}
	model := onRow(actions)
	model.width, model.height = 140, 16
	model = typeText(t, openForm(t, model), "go")
	// prompt -> agent -> model -> host: supermicro, then its repo.
	model, _ = press(t, model, append(tab(3), special(tea.KeyRight), special(tea.KeyTab), special(tea.KeyRight))...)
	content := model.View().Content
	if strings.Contains(content, "\x1b]0;") || strings.Contains(content, "\x1b[2J") || !strings.Contains(content, "evil]0;owned") {
		t.Fatalf("view:\n%q", content)
	}
}

func TestThePromptWrapsAndTakesAPasteAndANewLine(t *testing.T) {
	model := onRow(withRepos())
	model.width, model.height = 60, 30
	model = openForm(t, model)
	updated, _ := model.Update(tea.PasteMsg{Content: "please look at the failing pricing test and tell me whether the cache key is to blame\nthen stop"})
	model = asModel(t, updated)
	model, _ = press(t, model, tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModAlt})
	model = typeText(t, model, "ok")
	if prompt := formOf(model).Text(core.FieldPrompt); !strings.HasSuffix(prompt, "then stop\nok") || !strings.HasPrefix(prompt, "please look") {
		t.Fatalf("prompt=%q", prompt)
	}
	content := plain(model.View().Content)
	var rows []string
	for _, line := range strings.Split(content, "\n") {
		if strings.Contains(line, "Prompt") || (len(rows) > 0 && strings.HasPrefix(line, strings.Repeat(" ", 13)) && strings.TrimSpace(line) != "" && !strings.Contains(line, "Creates")) {
			rows = append(rows, line)
		}
	}
	if len(rows) < 4 {
		t.Fatalf("the prompt did not wrap over rows:\n%s", content)
	}
	for _, row := range rows {
		if len([]rune(row)) > model.width {
			t.Errorf("row wider than the screen: %q", row)
		}
	}
	if !strings.HasSuffix(strings.TrimSpace(rows[len(rows)-1]), "ok▌") {
		t.Fatalf("the cursor is not at the end: %q", rows[len(rows)-1])
	}
}

func TestAPasteIntoAChoiceFieldDoesNothing(t *testing.T) {
	model := openForm(t, onRow(withRepos()))
	model, _ = press(t, model, special(tea.KeyTab))
	before := formOf(model)
	updated, _ := model.Update(tea.PasteMsg{Content: "supermicro"})
	model = asModel(t, updated)
	if after := formOf(model); after.Host().Host != before.Host().Host || after.Focus() != before.Focus() {
		t.Fatalf("a paste moved a choice: %v -> %v", before.Host().Host, after.Host().Host)
	}
}
