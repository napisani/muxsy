package core_test

import (
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"slices"
	"testing"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/ui/picker/core"
	"github.com/napisani/muxsy/internal/ui/picker/core/coretest"
)

var (
	localChoices = core.HostChoices{
		Host: api.LocalHost, ReposLoaded: true, AgentsLoaded: true,
		Repos:  []api.Repo{{Name: "monorepo", Root: "/code/monorepo"}, {Name: "loancrate", Root: "/code/loancrate"}},
		Agents: api.AgentKinds{Default: "pi", Installed: []string{"claude", "pi"}},
	}
	remoteChoices = core.HostChoices{
		Host: "supermicro", ReposLoaded: true, AgentsLoaded: true,
		Repos:  []api.Repo{{Name: "kube-home-lab", Root: "/srv/kube-home-lab"}},
		Agents: api.AgentKinds{Default: "codex", Installed: []string{"codex"}},
	}
)

// loaded is the form opened on host's project, with both hosts' choices in.
func loaded(host, project string) core.CreateForm {
	return core.NewCreateForm([]string{api.LocalHost, "supermicro"}, host, project).WithChoices(localChoices).WithChoices(remoteChoices)
}

// focused is form with the focus moved to field by Tab.
func focused(t *testing.T, form core.CreateForm, field core.Field) core.CreateForm {
	t.Helper()
	for range form.Fields() {
		if form.Focus() == field {
			return form
		}
		form = form.Next()
	}
	t.Fatalf("%s is not shown: %v", field, form.Fields())
	return form
}

func typed(form core.CreateForm, text string) core.CreateForm {
	for _, r := range text {
		form = form.Type(string(r))
	}
	return form
}

func TestTheFieldsFollowTheAnswers(t *testing.T) {
	form := loaded(api.LocalHost, "")
	if got := form.Fields(); !slices.Equal(got, []core.Field{core.FieldHost, core.FieldRepo, core.FieldName, core.FieldPrompt}) {
		t.Fatalf("home: %v", got)
	}
	form = focused(t, form, core.FieldRepo).Choose(1)
	if got := form.Fields(); !slices.Equal(got, []core.Field{core.FieldHost, core.FieldRepo, core.FieldStart, core.FieldWorktree, core.FieldName, core.FieldPrompt}) {
		t.Fatalf("repo: %v", got)
	}
	form = focused(t, form, core.FieldWorktree).Choose(1)
	form = typed(focused(t, form, core.FieldPrompt), "fix it")
	want := []core.Field{core.FieldHost, core.FieldRepo, core.FieldStart, core.FieldWorktree, core.FieldName, core.FieldPrompt, core.FieldAgent, core.FieldModel}
	if got := form.Fields(); !slices.Equal(got, want) {
		t.Fatalf("worktree with a prompt: %v", got)
	}
}

// fixtureAnswers are a create form's answers in the shared fixture.
type fixtureAnswers struct {
	Repo      bool   `json:"repo"`
	Worktree  bool   `json:"worktree"`
	StartFrom string `json:"startFrom"`
	Source    string `json:"source"`
	Name      string `json:"name"`
	Prompt    string `json:"prompt"`
}

// The web page's form follows the same rules from the same fixture
// (web/pages/new/createForm.test.ts), so the two cannot drift apart.
func TestTheCreateFormMatchesTheSharedFixture(t *testing.T) {
	var fixture struct {
		Repos  []api.Repo     `json:"repos"`
		Agents api.AgentKinds `json:"agents"`
		Cases  []struct {
			Name    string         `json:"name"`
			Answers fixtureAnswers `json:"answers"`
			Fields  []core.Field   `json:"fields"`
			Default string         `json:"default"`
			Needs   string         `json:"needs"`
			Request struct {
				Name, Dir, Prompt, Kind string
				Worktree, Unique        bool
				Source                  *api.CheckoutSource
			} `json:"request"`
		} `json:"cases"`
	}
	data, err := os.ReadFile("testdata/createform.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	needs := map[error]string{core.ErrNameNeeded: "name", core.ErrWorktreeNameNeeded: "name", core.ErrNoAgent: "agent", core.ErrBranchNeeded: "source", core.ErrPRNeeded: "source"}
	for _, sample := range fixture.Cases {
		t.Run(sample.Name, func(t *testing.T) {
			form := core.NewCreateForm([]string{api.LocalHost}, api.LocalHost, "").WithChoices(core.HostChoices{
				Host: api.LocalHost, ReposLoaded: true, Repos: fixture.Repos, AgentsLoaded: true, Agents: fixture.Agents,
			})
			answers := sample.Answers
			if answers.Repo {
				form = focused(t, form, core.FieldRepo).Choose(1)
			}
			switch answers.StartFrom {
			case "branch":
				form = focused(t, form, core.FieldStart).Type("b")
			case "pull_request":
				form = focused(t, form, core.FieldStart).Type("p")
			}
			if answers.Source != "" {
				form = typed(focused(t, form, core.FieldSource), answers.Source)
			}
			if answers.Worktree {
				form = focused(t, form, core.FieldWorktree).Choose(1)
			}
			for field, text := range map[core.Field]string{core.FieldName: answers.Name, core.FieldPrompt: answers.Prompt} {
				if text != "" {
					form = typed(focused(t, form, field), text)
				}
			}
			if got := form.Fields(); !slices.Equal(got, sample.Fields) || form.NameDefault() != sample.Default {
				t.Fatalf("fields %v default %q, want %v %q", got, form.NameDefault(), sample.Fields, sample.Default)
			}
			request, err := form.Request()
			if sample.Needs != "" {
				if needs[errors.Unwrap(err)] != sample.Needs && needs[err] != sample.Needs {
					t.Fatalf("err=%v, want it to need %s", err, sample.Needs)
				}
				return
			}
			want := sample.Request
			if !reflect.DeepEqual(request.Source, want.Source) {
				t.Fatalf("source=%v, want %v", request.Source, want.Source)
			}
			if err != nil || request.Name != want.Name || request.Dir != want.Dir || request.Worktree != want.Worktree || request.Prompt != want.Prompt || request.Kind != want.Kind || request.Unique != want.Unique {
				t.Fatalf("request=%+v err=%v, want %+v", request, err, want)
			}
		})
	}
}

func TestTheFormOpensOnTheRowsRepoOnceItsHostListsIt(t *testing.T) {
	form := core.NewCreateForm([]string{api.LocalHost, "supermicro"}, "supermicro", "kube-home-lab")
	if _, chosen := form.Choices(core.FieldRepo); chosen != 0 || form.Focus() != core.FieldPrompt || form.Host().ReposLoaded {
		t.Fatalf("before the repos: chosen=%d focus=%s", chosen, form.Focus())
	}
	form = form.WithChoices(localChoices)
	if _, chosen := form.Choices(core.FieldRepo); chosen != 0 {
		t.Fatalf("another host's repos chose %d", chosen)
	}
	form = form.WithChoices(remoteChoices)
	if options, chosen := form.Choices(core.FieldRepo); options[chosen] != "kube-home-lab" || !form.Host().ReposLoaded {
		t.Fatalf("options=%v chosen=%d", options, chosen)
	}
}

func TestChoicesMoveByArrowsAndJumpByLetter(t *testing.T) {
	form := focused(t, loaded(api.LocalHost, ""), core.FieldHost).Choose(1)
	if options, chosen := form.Choices(core.FieldHost); options[chosen] != "supermicro" {
		t.Fatalf("host=%s", options[chosen])
	}
	form = form.Choose(1).Type("s")
	if options, chosen := form.Choices(core.FieldHost); options[chosen] != "supermicro" {
		t.Fatalf("host after s=%s", options[chosen])
	}
	form = focused(t, form, core.FieldRepo).Type("k")
	if options, chosen := form.Choices(core.FieldRepo); options[chosen] != "kube-home-lab" {
		t.Fatalf("repo after k=%s", options[chosen])
	}
	form = form.Type(" ")
	if options, chosen := form.Choices(core.FieldRepo); options[chosen] != core.Home {
		t.Fatalf("repo after space=%s", options[chosen])
	}
}

func TestEachAnswerMakesItsRequest(t *testing.T) {
	home := typed(focused(t, loaded(api.LocalHost, ""), core.FieldName), "notes")
	root := loaded(api.LocalHost, "monorepo")
	worktree := typed(focused(t, focused(t, root, core.FieldWorktree).Choose(1), core.FieldName), "feat/x")
	prompted := func(form core.CreateForm) core.CreateForm { return typed(focused(t, form, core.FieldPrompt), "fix it") }
	for name, test := range map[string]struct {
		form core.CreateForm
		want core.CreateRequest
	}{
		"home":                {home, core.CreateRequest{Host: api.LocalHost, Name: "notes", Dir: "~"}},
		"repo root":           {root, core.CreateRequest{Host: api.LocalHost, Name: "monorepo", Dir: "/code/monorepo", Unique: true}},
		"worktree":            {worktree, core.CreateRequest{Host: api.LocalHost, Name: "feat/x", Dir: "/code/monorepo", Worktree: true}},
		"home with a prompt":  {prompted(home), core.CreateRequest{Host: api.LocalHost, Name: "notes", Dir: "~", Prompt: "fix it", Kind: "pi"}},
		"root with a prompt":  {prompted(root), core.CreateRequest{Host: api.LocalHost, Name: "monorepo", Dir: "/code/monorepo", Unique: true, Prompt: "fix it", Kind: "pi"}},
		"worktree, an agent":  {focused(t, prompted(worktree), core.FieldAgent).Type("c"), core.CreateRequest{Host: api.LocalHost, Name: "feat/x", Dir: "/code/monorepo", Worktree: true, Prompt: "fix it", Kind: "claude"}},
		"another host's root": {prompted(loaded("supermicro", "kube-home-lab")), core.CreateRequest{Host: "supermicro", Name: "kube-home-lab", Dir: "/srv/kube-home-lab", Unique: true, Prompt: "fix it", Kind: "codex"}},
	} {
		if got, err := test.form.Request(); err != nil || got != test.want {
			t.Errorf("%s: got %+v err=%v", name, got, err)
		}
	}
}

func TestTheFormRefusesWhatItCannotMake(t *testing.T) {
	if _, err := loaded(api.LocalHost, "").Request(); !errors.Is(err, core.ErrNameNeeded) {
		t.Errorf("home without a name: %v", err)
	}
	worktree := focused(t, loaded(api.LocalHost, "monorepo"), core.FieldWorktree).Choose(1)
	if _, err := worktree.Request(); !errors.Is(err, core.ErrWorktreeNameNeeded) {
		t.Errorf("worktree without a name: %v", err)
	}
	none := core.NewCreateForm([]string{api.LocalHost}, api.LocalHost, "monorepo").
		WithChoices(core.HostChoices{Host: api.LocalHost, ReposLoaded: true, Repos: localChoices.Repos, AgentsLoaded: true, AgentProblem: "unreachable"})
	if _, err := typed(focused(t, none, core.FieldPrompt), "fix it").Request(); !errors.Is(err, core.ErrNoAgent) {
		t.Errorf("a prompt on a host without agents: %v", err)
	}
}

func TestChangingTheHostForgetsItsRepoAndAgent(t *testing.T) {
	form := focused(t, focused(t, loaded(api.LocalHost, "monorepo"), core.FieldWorktree).Choose(1), core.FieldHost).Choose(1)
	if _, chosen := form.Choices(core.FieldRepo); chosen != 0 || slices.Contains(form.Fields(), core.FieldWorktree) {
		t.Fatalf("repo chosen=%d fields=%v", chosen, form.Fields())
	}
}

// Once the user acts, the row's repo arriving later changes nothing: a home
// request being filled in stays one.
func TestReposArrivingAfterTheUserActsChangeNothing(t *testing.T) {
	form := core.NewCreateForm([]string{api.LocalHost}, api.LocalHost, "monorepo").Prev()
	form = typed(form, "notes").WithChoices(localChoices)
	if _, chosen := form.Choices(core.FieldRepo); chosen != 0 || form.Focus() != core.FieldName {
		t.Fatalf("repo=%d focus=%s", chosen, form.Focus())
	}
	if request, err := form.Request(); err != nil || request.Name != "notes" || request.Dir != "~" {
		t.Fatalf("request=%+v err=%v", request, err)
	}
}

// Choosing the host already chosen, as an arrow on a lone host does, keeps
// the repo and worktree chosen for it.
func TestChoosingTheChosenHostKeepsItsAnswers(t *testing.T) {
	form := core.NewCreateForm([]string{api.LocalHost}, api.LocalHost, "monorepo").WithChoices(localChoices)
	form = focused(t, focused(t, form, core.FieldWorktree).Choose(1), core.FieldHost).Choose(1).Type(" ").Type("l")
	if _, chosen := form.Choices(core.FieldRepo); chosen != 1 || !form.InWorktree() {
		t.Fatalf("repo=%d fields=%v", chosen, form.Fields())
	}
}

// A key that types nothing, such as an F-key, changes no choice.
func TestAKeyThatTypesNothingChangesNoChoice(t *testing.T) {
	form := focused(t, loaded(api.LocalHost, ""), core.FieldHost)
	if _, chosen := form.Type("").Choices(core.FieldHost); chosen != 0 {
		t.Fatalf("chosen=%d", chosen)
	}
}

// A host's repos and agents arrive on their own; the agents need not wait.
func TestAHostsAgentsArriveWithoutItsRepos(t *testing.T) {
	form := core.NewCreateForm([]string{api.LocalHost}, api.LocalHost, "").
		WithChoices(core.HostChoices{Host: api.LocalHost, AgentsLoaded: true, Agents: localChoices.Agents})
	if host := form.Host(); host.ReposLoaded || !host.AgentsLoaded || host.Agents.Default != "pi" {
		t.Fatalf("host=%+v", host)
	}
	form = form.WithChoices(core.HostChoices{Host: api.LocalHost, ReposLoaded: true, Repos: localChoices.Repos})
	if host := form.Host(); !host.ReposLoaded || host.Agents.Default != "pi" {
		t.Fatalf("the repos replaced the agents: %+v", host)
	}
}

func TestFixedModelNeedsNoModelFieldOrLookup(t *testing.T) {
	choices := localChoices
	choices.Agents.Options = []api.AgentOptions{{Kind: "pi", FixedModel: true}}
	form := core.NewCreateForm([]string{api.LocalHost}, api.LocalHost, "").WithChoices(choices)
	form = focused(t, form, core.FieldPrompt).Type("hello")
	if _, wanted := form.WantsModels(); wanted || slices.Contains(form.Fields(), core.FieldModel) {
		t.Fatalf("fixed model offered tuning: %v", form.Fields())
	}
}

// With a prompt, the form offers the agent's listed models to filter and
// choose, and the efforts the chosen one takes, else the agent's own.
func TestAPromptsAgentCanChooseAModelAndEffort(t *testing.T) {
	choices := localChoices
	choices.Agents.Options = []api.AgentOptions{{Kind: "pi", Efforts: []string{"off", "high"}, AgentTuning: api.AgentTuning{Model: "anthropic/opus"}}, {Kind: "claude"}}
	form := focused(t, core.NewCreateForm([]string{api.LocalHost}, api.LocalHost, "").WithChoices(choices), core.FieldName).Type("work")
	form = focused(t, form, core.FieldPrompt).Type("fix it")
	wanted, ok := form.WantsModels()
	if !ok || wanted != (core.ModelsFor{Host: api.LocalHost, Kind: "pi"}) {
		t.Fatalf("wants=%+v %v", wanted, ok)
	}
	form = form.WithModels(wanted, core.ModelChoices{Loaded: true, Models: []api.AgentModel{
		{ID: "anthropic/opus", Efforts: []string{"high"}}, {ID: "openai/gpt", Efforts: []string{"low", "ultra"}}, {ID: "openrouter/gpt-mini"},
	}})
	// Left on the default, Effort offers what init.lua's model takes.
	if efforts, _ := form.Choices(core.FieldEffort); !slices.Equal(efforts, []string{core.Default, "high"}) {
		t.Fatalf("the default model's efforts=%v", efforts)
	}
	if _, again := form.WantsModels(); again {
		t.Fatal("asked for the same models twice")
	}
	form = focused(t, form, core.FieldModel).Type("gpt")
	if suggestions, pick := form.Suggestions(); !slices.Equal(suggestions, []string{"openai/gpt", "openrouter/gpt-mini"}) || pick != -1 {
		t.Fatalf("suggestions=%v pick=%d", suggestions, pick)
	}
	form = form.Choose(1)
	if efforts, _ := form.Choices(core.FieldEffort); !slices.Equal(efforts, []string{core.Default, "low", "ultra"}) {
		t.Fatalf("openai/gpt's efforts=%v", efforts)
	}
	form = focused(t, form, core.FieldEffort).Choose(2)
	if request, err := form.Request(); err != nil || request.Kind != "pi" || request.Model != "openai/gpt" || request.Effort != "ultra" {
		t.Fatalf("request=%+v err=%v", request, err)
	}
	// A typed model none lists is the agent's to judge, with its own efforts.
	form = focused(t, form, core.FieldModel).Backspace().Backspace().Backspace().Type("x/custom")
	if efforts, _ := form.Choices(core.FieldEffort); !slices.Equal(efforts, []string{core.Default, "off", "high"}) {
		t.Fatalf("a typed model's efforts=%v", efforts)
	}
	if request, _ := form.Request(); request.Model != "x/custom" || request.Effort != "" {
		t.Fatalf("typed request=%+v", request)
	}
	// Another agent starts over, and claude, listing no efforts, has none to offer.
	form = focused(t, form, core.FieldAgent).Choose(-1)
	if request, _ := form.Request(); request.Kind != "claude" || request.Model != "" || slices.Contains(form.Fields(), core.FieldEffort) {
		t.Fatalf("after changing the agent: %+v fields=%v", request, form.Fields())
	}
}

// Answers to a form reopened since arrive late and change nothing; the
// reopened form takes its own, and a closed form takes none.
func TestTheCreateFlowTakesOnlyTheOpenFormsAnswers(t *testing.T) {
	fake := &coretest.Fake{
		HostRepos:  map[string][]api.Repo{api.LocalHost: {{Name: "monorepo", Root: "/code/monorepo"}}},
		HostAgents: map[string]api.AgentKinds{api.LocalHost: {Default: "pi", Installed: []string{"pi"}}},
	}
	c := open(fake)
	stale := c.OpenCreateForm(api.LocalHost, "")
	current := c.OpenCreateForm(api.LocalHost, "")
	for _, task := range stale {
		if c.Apply(task()) {
			t.Fatal("the first form's answer changed the reopened form")
		}
	}
	if form, _ := c.CreateForm(); len(form.Fields()) == 0 {
		t.Fatal("no form open")
	}
	for _, task := range current {
		if !c.Apply(task()) {
			t.Fatal("the open form refused its own answer")
		}
	}
	late := c.OpenCreateForm(api.LocalHost, "")
	if _, _, err := c.FormInput(core.FormCancel, ""); err != nil {
		t.Fatal(err)
	}
	for _, task := range late {
		if c.Apply(task()) {
			t.Fatal("a closed form took an answer")
		}
	}
}
