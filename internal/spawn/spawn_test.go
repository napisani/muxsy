package spawn_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/agentstest"
	"github.com/napisani/muxsy/internal/agents/claude"
	"github.com/napisani/muxsy/internal/agents/codex"
	"github.com/napisani/muxsy/internal/agents/delivery"
	"github.com/napisani/muxsy/internal/agents/kinds"
	"github.com/napisani/muxsy/internal/agents/pi"
	"github.com/napisani/muxsy/internal/hook"
	"github.com/napisani/muxsy/internal/lifecycle"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/mux/muxtest"
	"github.com/napisani/muxsy/internal/spawn"
	"github.com/napisani/muxsy/internal/store"
	"github.com/napisani/muxsy/internal/worktrees"
)

// hooks answers each event as told and records which fired; vetoIn vetoes
// only a spawn into that session.
type hooks struct {
	veto, supply map[string]string
	vetoIn       string
	fired        []string
	// sessions are the sessions the fired events name, in order.
	sessions []hook.Value
}

func (h *hooks) Fire(spec hook.Spec, payloads []hook.Table) []hook.Result {
	h.fired = append(h.fired, spec.Name)
	h.sessions = append(h.sessions, payloads[0]["session"])
	veto := h.veto[spec.Name]
	if h.vetoIn != "" && payloads[0]["session"] == h.vetoIn {
		veto = "not in " + h.vetoIn
	}
	return []hook.Result{{Veto: veto, Supplied: h.supply[spec.Name]}}
}

type settings map[string]hook.Value

func (s settings) Setting(name string) (hook.Value, bool) {
	value, ok := s[name]
	return value, ok
}

type fixture struct {
	backend *muxtest.Backend
	tracker *agents.Tracker
	hooks   *hooks
	sent    []delivery.Send
	spawner spawn.Spawner
}

func newFixture() *fixture {
	f := &fixture{
		backend: muxtest.New(muxtest.Session("$1", "work")),
		tracker: agents.NewTracker(kinds.All(), nil, 0, time.Now),
		hooks:   &hooks{veto: map[string]string{}, supply: map[string]string{}},
	}
	f.spawner = spawn.Spawner{
		Backend: f.backend, Hooks: f.hooks, Programs: kinds.All(), Agents: f.tracker,
		Deliver: func(send delivery.Send) (delivery.Send, error) {
			send.ID = "m1"
			f.sent = append(f.sent, send)
			return send, nil
		},
	}
	return f
}

func TestAnAgentStartsInANewSessionWithItsIDAndFirstPromptQueued(t *testing.T) {
	f := newFixture()
	dir := t.TempDir()
	result, err := f.spawner.Spawn(context.Background(), spawn.Request{AgentRequest: worktrees.AgentRequest{Kind: claude.Kind, Prompt: "run the tests"}, Name: "fix", Dir: dir})
	if err != nil || result.Agent != "a1" || result.Send != "m1" || result.Dir != dir {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	created := f.backend.Created[0]
	if created.Name != "fix" || created.Dir != dir || !slices.Equal(created.Command, []string{"env", "--", "claude"}) || created.Env["MUXSY_AGENT"] != "a1" {
		t.Fatalf("created=%+v", created)
	}
	agent, ok := f.tracker.Get("a1")
	if !ok || agent.Pane != result.Pane || agent.State != agents.Unknown || agent.Kind != claude.Kind {
		t.Fatalf("agent=%+v", agent)
	}
	if len(f.sent) != 1 || f.sent[0].Agent != "a1" || f.sent[0].Pane != result.Pane || f.sent[0].Text != "run the tests" {
		t.Fatalf("sent=%+v", f.sent)
	}
	if !slices.Equal(f.hooks.fired, []string{"spawn.creating", "spawn.created"}) {
		t.Fatalf("fired=%v", f.hooks.fired)
	}
}

func TestAnAgentStartsInAWindowOfASessionWithItsConfiguredCommand(t *testing.T) {
	f := newFixture()
	f.spawner.Settings = settings{"agents": map[agents.Kind]spawn.AgentConfig{"claude": {Command: []string{"claude", "--model", "opus"}}}}
	result, err := f.spawner.Spawn(context.Background(), spawn.Request{AgentRequest: worktrees.AgentRequest{Kind: claude.Kind}, In: "$1", Dir: t.TempDir()})
	if err != nil || result.Session != "$1" || result.Send != "" {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	if spawned := f.backend.Spawned[0]; spawned.Session != "$1" || !slices.Equal(spawned.Command, []string{"claude", "--model", "opus"}) {
		t.Fatalf("spawned=%+v", spawned)
	}
	if len(f.backend.Created) != 0 {
		t.Fatal("a session was made")
	}
}

func TestAVetoedSpawnStartsNothing(t *testing.T) {
	f := newFixture()
	f.hooks.veto["spawn.creating"] = "not now"
	_, err := f.spawner.Spawn(context.Background(), spawn.Request{AgentRequest: worktrees.AgentRequest{Kind: claude.Kind}, Name: "fix", Dir: t.TempDir()})
	var veto *hook.VetoError
	if !errors.As(err, &veto) || veto.Reason != "not now" {
		t.Fatalf("err=%v", err)
	}
	if len(f.tracker.Agents()) != 0 || len(f.backend.Created) != 0 {
		t.Fatal("something started")
	}
}

// existing is one worktree, which records the sessions linked to it.
type existing struct {
	entry  worktrees.Entry
	linked []mux.SessionID
}

func (e *existing) Create(context.Context, worktrees.CreateRequest) (worktrees.Created, error) {
	return worktrees.Created{}, errors.New("not here")
}

func (e *existing) Find(_ context.Context, ref string) (worktrees.Entry, error) {
	if ref != e.entry.Name {
		return worktrees.Entry{}, worktrees.ErrNotFound
	}
	return e.entry, nil
}

func (e *existing) Link(_ context.Context, path string, session mux.SessionID) error {
	e.linked = append(e.linked, session)
	return nil
}

func TestAnAgentInAnExistingWorktreeStartsThereAndLinksItsSession(t *testing.T) {
	f := newFixture()
	path := t.TempDir()
	trees := &existing{entry: worktrees.Entry{Path: path, Worktree: store.Worktree{Name: "feat"}}}
	f.spawner.Worktrees = trees
	result, err := f.spawner.Spawn(context.Background(), spawn.Request{AgentRequest: worktrees.AgentRequest{Kind: claude.Kind}, Name: "fix", Dir: "/", Worktree: &spawn.Target{Existing: "feat"}})
	if err != nil || result.Dir != path || result.Worktree != path || f.backend.Created[0].Dir != path {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	if !slices.Equal(trees.linked, []mux.SessionID{result.Session}) {
		t.Fatalf("linked=%v", trees.linked)
	}
	if _, err := f.spawner.Spawn(context.Background(), spawn.Request{AgentRequest: worktrees.AgentRequest{Kind: claude.Kind}, Dir: "/", Worktree: &spawn.Target{Existing: "nope"}}); !errors.Is(err, worktrees.ErrNotFound) {
		t.Fatalf("a missing worktree: %v", err)
	}
}

func TestASpawnNeedsAKnownProgramAndAnAbsoluteDirectory(t *testing.T) {
	f := newFixture()
	if _, err := f.spawner.Spawn(context.Background(), spawn.Request{AgentRequest: worktrees.AgentRequest{Kind: "vim"}, Dir: "/"}); err == nil {
		t.Fatal("an unknown program started")
	}
	if _, err := f.spawner.Spawn(context.Background(), spawn.Request{AgentRequest: worktrees.AgentRequest{Kind: claude.Kind}, Dir: "relative"}); err == nil {
		t.Fatal("a relative directory was taken")
	}
}

func TestASessionThatCannotBeReadIsKilled(t *testing.T) {
	f := newFixture()
	f.backend.Errs = map[string]error{"snapshot": errors.New("tmux went away")}
	_, err := f.spawner.Spawn(context.Background(), spawn.Request{AgentRequest: worktrees.AgentRequest{Kind: claude.Kind}, Name: "fix", Dir: t.TempDir()})
	if err == nil || !slices.Contains(f.backend.Operations, "kill $100") {
		t.Fatalf("err=%v operations=%q", err, f.backend.Operations)
	}
}

func TestAFirstPromptThatCannotBeQueuedIsAWarning(t *testing.T) {
	f := newFixture()
	f.spawner.Deliver = func(delivery.Send) (delivery.Send, error) { return delivery.Send{}, errors.New("disk full") }
	result, err := f.spawner.Spawn(context.Background(), spawn.Request{AgentRequest: worktrees.AgentRequest{Kind: claude.Kind, Prompt: "go"}, Name: "fix", Dir: t.TempDir()})
	if err != nil || result.Agent != "a1" || result.Send != "" || len(result.Warnings) != 1 || !strings.Contains(result.Warnings[0], "disk full") {
		t.Fatalf("result=%+v err=%v", result, err)
	}
}

func TestAnAgentWhoseProgramTakesAnMCPServerPerRunGetsMuxsy(t *testing.T) {
	f := newFixture()
	f.spawner.MCP = spawn.MCP{Command: []string{"/bin/muxsy", "agent", "mcp"}}
	if _, err := f.spawner.Spawn(context.Background(), spawn.Request{AgentRequest: worktrees.AgentRequest{Kind: claude.Kind}, Name: "c", Dir: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.spawner.Spawn(context.Background(), spawn.Request{AgentRequest: worktrees.AgentRequest{Kind: pi.Kind}, Name: "p", Dir: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	if command := f.backend.Created[0].Command; len(command) != 3 || command[1] != "--mcp-config" {
		t.Fatalf("claude=%q", command)
	}
	if command := f.backend.Created[1].Command; !slices.Equal(command, []string{"env", "--", "pi"}) {
		t.Fatalf("pi=%q", command)
	}
}

// Two agents of one layout: each launch is made a pane in its order, and each
// agent is tracked in, and prompted through, its own pane.
func TestEveryAgentOfAStartGetsItsOwnPaneAndPrompt(t *testing.T) {
	f := newFixture()
	starts := []worktrees.AgentStart{
		{AgentRequest: worktrees.AgentRequest{Kind: claude.Kind, Prompt: "first"}, Session: "feat", Dir: "/w"},
		{AgentRequest: worktrees.AgentRequest{Kind: pi.Kind, Prompt: "second"}, Session: "feat", Dir: "/w"},
	}
	var made []agents.Kind
	started, _, err := f.spawner.Start(starts, func(launches []worktrees.Launch) ([]mux.PaneID, error) {
		for _, launch := range launches {
			made = append(made, launch.Kind)
		}
		return []mux.PaneID{"%5", "%6"}, nil
	})
	if err != nil || !slices.Equal(made, []agents.Kind{claude.Kind, pi.Kind}) {
		t.Fatalf("made=%v err=%v", made, err)
	}
	want := []worktrees.Started{{Agent: "a1", Pane: "%5", Send: "m1"}, {Agent: "a2", Pane: "%6", Send: "m1"}}
	if !slices.Equal(started, want) {
		t.Fatalf("started=%+v", started)
	}
	for index, agent := range []struct {
		id   string
		kind agents.Kind
	}{{"a1", claude.Kind}, {"a2", pi.Kind}} {
		tracked, ok := f.tracker.Get(agent.id)
		if !ok || tracked.Kind != agent.kind || tracked.Pane != want[index].Pane {
			t.Errorf("%s: tracked=%+v", agent.id, tracked)
		}
		if sent := f.sent[index]; sent.Agent != agent.id || sent.Pane != want[index].Pane || sent.Text != starts[index].Prompt {
			t.Errorf("%s: sent=%+v", agent.id, sent)
		}
	}
}

// A veto of any start stops them all before a pane exists.
func TestAVetoOfALaterStartMakesNoPane(t *testing.T) {
	f := newFixture()
	f.hooks.vetoIn = "second"
	starts := []worktrees.AgentStart{{AgentRequest: worktrees.AgentRequest{Kind: claude.Kind}, Session: "first", Dir: "/w"}, {AgentRequest: worktrees.AgentRequest{Kind: pi.Kind}, Session: "second", Dir: "/w"}}
	_, _, err := f.spawner.Start(starts, func([]worktrees.Launch) ([]mux.PaneID, error) {
		t.Fatal("panes were made")
		return nil, nil
	})
	var veto *hook.VetoError
	if !errors.As(err, &veto) || len(f.tracker.Agents()) != 0 || len(f.sent) != 0 {
		t.Fatalf("err=%v agents=%v sent=%v", err, f.tracker.Agents(), f.sent)
	}
}

func TestAPaneMakerThatMakesTooFewPanesStartsNoAgent(t *testing.T) {
	f := newFixture()
	starts := []worktrees.AgentStart{{AgentRequest: worktrees.AgentRequest{Kind: claude.Kind, Prompt: "hi"}}, {AgentRequest: worktrees.AgentRequest{Kind: pi.Kind, Prompt: "hi"}}}
	_, _, err := f.spawner.Start(starts, func([]worktrees.Launch) ([]mux.PaneID, error) {
		return []mux.PaneID{"%5"}, nil
	})
	if err == nil || len(f.tracker.Agents()) != 0 || len(f.sent) != 0 {
		t.Fatalf("err=%v agents=%v sent=%v", err, f.tracker.Agents(), f.sent)
	}
}

// installedOnly finds only programs, as a host whose PATH has just them.
func installedOnly(programs ...string) func(string) (string, error) {
	return func(name string) (string, error) {
		if slices.Contains(programs, name) {
			return "/bin/" + name, nil
		}
		return "", errors.New("not found")
	}
}

func TestTheDefaultAgentIsInitLuasElseTheFirstInstalled(t *testing.T) {
	f := newFixture()
	f.spawner.Find = installedOnly("pi", "codex")
	if installed, preferred := f.spawner.Kinds(); !slices.Equal(installed, []agents.Kind{"codex", "pi"}) || preferred != "codex" {
		t.Fatalf("installed=%v default=%v", installed, preferred)
	}
	f.spawner.Settings = settings{"default_agent": agents.Kind("pi")}
	if _, preferred := f.spawner.Kinds(); preferred != "pi" {
		t.Fatalf("default=%v", preferred)
	}
	// tmux starts the agent with its own PATH, which may have what the
	// daemon's lacks: a configured default counts as installed.
	f.spawner.Settings = settings{"default_agent": agents.Kind("claude")}
	if installed, preferred := f.spawner.Kinds(); !slices.Equal(installed, []agents.Kind{"claude", "codex", "pi"}) || preferred != "claude" {
		t.Fatalf("installed=%v default=%v", installed, preferred)
	}
	f.spawner.Settings = settings{"default_agent": agents.Kind("gemini")}
	if _, preferred := f.spawner.Kinds(); preferred != "codex" {
		t.Fatalf("an unknown default_agent chose %v", preferred)
	}
	f.spawner.Settings = settings{"agents": map[agents.Kind]spawn.AgentConfig{"claude": {Command: []string{"my-claude"}}}}
	f.spawner.Find = installedOnly("my-claude")
	if installed, _ := f.spawner.Kinds(); !slices.Equal(installed, []agents.Kind{"claude"}) {
		t.Fatalf("init.lua's command was not looked for: %v", installed)
	}
}

// A unique spawn takes the first free name, which its hooks and result see.
func TestAUniqueSpawnTakesTheFirstFreeName(t *testing.T) {
	f := newFixture()
	f.spawner.Names = lifecycle.NewNames(f.backend)
	result, err := f.spawner.Spawn(context.Background(), spawn.Request{AgentRequest: worktrees.AgentRequest{Kind: claude.Kind}, Name: "work", Dir: t.TempDir(), Unique: true})
	if err != nil || result.SessionName != "work-2" || f.backend.Created[0].Name != "work-2" {
		t.Fatalf("result=%+v created=%+v err=%v", result, f.backend.Created, err)
	}
	if len(f.hooks.sessions) == 0 || f.hooks.sessions[0] != "work-2" {
		t.Fatalf("spawn.creating saw %v", f.hooks.sessions)
	}
}

// storing keeps session names the way tmux does, with "." and ":" as "_".
type storing struct{ *muxtest.Backend }

func (s storing) CreateSession(ctx context.Context, spec mux.SessionSpec) (mux.SessionID, string, error) {
	spec.Name = strings.NewReplacer(".", "_", ":", "_").Replace(spec.Name)
	return s.Backend.CreateSession(ctx, spec)
}

// The new session is named as the multiplexer stored it, which a switch to it
// by name needs.
func TestASpawnReportsTheNameTheMultiplexerStored(t *testing.T) {
	f := newFixture()
	f.spawner.Backend = storing{f.backend}
	result, err := f.spawner.Spawn(context.Background(), spawn.Request{AgentRequest: worktrees.AgentRequest{Kind: claude.Kind}, Name: "v1.2", Dir: t.TempDir()})
	if err != nil || result.SessionName != "v1_2" {
		t.Fatalf("result=%+v err=%v", result, err)
	}
}

// A spawn's model and effort override init.lua's for the kind, and each
// becomes the agent's own flag.
func TestAnAgentStartsOnTheModelAndEffortAsked(t *testing.T) {
	f := newFixture()
	f.spawner.Settings = settings{"agents": map[agents.Kind]spawn.AgentConfig{
		"claude": {Command: []string{"claude"}, Tuning: agents.Tuning{Model: "sonnet", Effort: "high"}},
	}}
	for _, test := range []struct {
		tuning agents.Tuning
		want   []string
	}{
		{agents.Tuning{}, []string{"claude", "--model", "sonnet", "--effort", "high"}},
		{agents.Tuning{Model: "opus"}, []string{"claude", "--model", "opus", "--effort", "high"}},
		{agents.Tuning{Effort: "max"}, []string{"claude", "--model", "sonnet", "--effort", "max"}},
	} {
		f.backend.Spawned = nil
		if _, err := f.spawner.Spawn(context.Background(), spawn.Request{AgentRequest: worktrees.AgentRequest{Kind: claude.Kind, Tuning: test.tuning}, In: "$1", Dir: t.TempDir()}); err != nil {
			t.Fatal(err)
		}
		if got := f.backend.Spawned[0].Command; !slices.Equal(got, test.want) {
			t.Errorf("%+v: %v", test.tuning, got)
		}
	}
}

// An effort the agent does not take fails before anything starts.
func TestAnEffortTheAgentDoesNotTakeIsRefused(t *testing.T) {
	f := newFixture()
	f.spawner.Settings = settings{}
	_, err := f.spawner.Spawn(context.Background(), spawn.Request{AgentRequest: worktrees.AgentRequest{Kind: claude.Kind, Tuning: agents.Tuning{Effort: "off"}}, In: "$1", Dir: t.TempDir()})
	if !errors.Is(err, agents.ErrCannotTune) || len(f.backend.Spawned) != 0 {
		t.Fatalf("err=%v spawned=%v", err, f.backend.Spawned)
	}
}

// init.lua's effort is for its kind: a model the spawn chose that does not
// take it starts on the agent's own.
func TestTheDefaultEffortSkipsAModelThatDoesNotTakeIt(t *testing.T) {
	f := newFixture()
	f.spawner.Settings = settings{"agents": map[agents.Kind]spawn.AgentConfig{"codex": {Tuning: agents.Tuning{Effort: "ultra"}}}}
	f.spawner.ModelCatalog = agents.NewModelCatalog(&agentstest.Runner{Out: `{"models":[{"slug":"luna","visibility":"list","supported_reasoning_levels":[{"effort":"low"}]},` +
		`{"slug":"sol","visibility":"list","supported_reasoning_levels":[{"effort":"ultra"}]}]}`}, time.Now)
	if _, _, err := f.spawner.Models(context.Background(), codex.Kind); err != nil {
		t.Fatal(err)
	}
	for model, want := range map[string]string{"luna": "codex -m luna", "sol": `codex -m sol -c model_reasoning_effort="ultra"`} {
		f.backend.Spawned = nil
		if _, err := f.spawner.Spawn(context.Background(), spawn.Request{AgentRequest: worktrees.AgentRequest{Kind: codex.Kind, Tuning: agents.Tuning{Model: model}}, In: "$1", Dir: t.TempDir()}); err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(f.backend.Spawned[0].Command, " "); !strings.HasPrefix(got, want) {
			t.Errorf("%s: %q", model, got)
		}
	}
}

func TestAnAgentStartedOnAConversationResumesItBeforeItsTuning(t *testing.T) {
	f := newFixture()
	var command []string
	starts := []worktrees.AgentStart{{AgentRequest: worktrees.AgentRequest{Kind: claude.Kind, Tuning: agents.Tuning{Model: "opus"}}, Session: "work", Dir: t.TempDir(), Resume: &agents.Conversation{ID: "7d1f"}}}
	_, _, err := f.spawner.Start(starts, func(launches []worktrees.Launch) ([]mux.PaneID, error) {
		command = launches[0].Command
		return []mux.PaneID{"%9"}, nil
	})
	if err != nil || !slices.Equal(command, []string{"claude", "--resume", "7d1f", "--model", "opus"}) {
		t.Fatalf("command=%v err=%v", command, err)
	}
}

func TestAForkStartsANewSessionOnACopyOfTheConversation(t *testing.T) {
	f := newFixture()
	result, err := f.spawner.Spawn(context.Background(), spawn.Request{AgentRequest: worktrees.AgentRequest{Kind: claude.Kind, Tuning: agents.Tuning{Model: "opus"}, Fork: &agents.Conversation{ID: "7d1f"}}, Name: "fix-fork", Dir: t.TempDir()})
	if err != nil || result.Agent == "" {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	if command := f.backend.Created[0].Command; !slices.Equal(command, []string{"claude", "--resume", "7d1f", "--fork-session", "--model", "opus"}) {
		t.Fatalf("command=%v", command)
	}
}

func TestAConversationItsAgentCannotForkStartsNothing(t *testing.T) {
	f := newFixture()
	made := false
	starts := []worktrees.AgentStart{{AgentRequest: worktrees.AgentRequest{Kind: claude.Kind, Fork: &agents.Conversation{}}, Session: "work", Dir: t.TempDir()}}
	_, _, err := f.spawner.Start(starts, func([]worktrees.Launch) ([]mux.PaneID, error) {
		made = true
		return []mux.PaneID{"%9"}, nil
	})
	if !errors.Is(err, agents.ErrNoConversation) || made || len(f.hooks.fired) != 0 {
		t.Fatalf("err=%v made=%v fired=%v", err, made, f.hooks.fired)
	}
}

func TestAConversationItsAgentCannotResumeStartsNothing(t *testing.T) {
	f := newFixture()
	made := false
	starts := []worktrees.AgentStart{{AgentRequest: worktrees.AgentRequest{Kind: claude.Kind}, Session: "work", Dir: t.TempDir(), Resume: &agents.Conversation{Transcript: "/only/a/file"}}}
	_, _, err := f.spawner.Start(starts, func([]worktrees.Launch) ([]mux.PaneID, error) {
		made = true
		return []mux.PaneID{"%9"}, nil
	})
	if !errors.Is(err, spawn.ErrCannotResume) || made || len(f.hooks.fired) != 0 {
		t.Fatalf("err=%v made=%v fired=%v", err, made, f.hooks.fired)
	}
}
