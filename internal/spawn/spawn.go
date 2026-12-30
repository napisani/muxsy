// Package spawn starts coding agents: where (a new session, a window of an
// existing one, or a worktree's session), with which command, and with which
// first prompt, which goes through staged delivery once the agent is ready.
package spawn

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/delivery"
	"github.com/napisani/muxsy/internal/hook"
	"github.com/napisani/muxsy/internal/lifecycle"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/worktrees"
)

// hookTimeout bounds a spawn hook.
const hookTimeout = 2 * time.Minute

// The spawn Events: spawn.creating runs first and may cancel.
var (
	SpawnCreating = event[Subject]("spawn.creating", hook.Veto)
	SpawnCreated  = event[Subject]("spawn.created", hook.None)
)

// Events lists every spawn Event, for the engine to accept.
var Events = []hook.Spec{SpawnCreating.Spec, SpawnCreated.Spec}

// event declares a spawn Event, whose hooks get the payload itself.
func event[P any](name string, answer hook.Answer) hook.Event[P, P] {
	return hook.NewEvent(hook.Spec{Name: name, Answer: answer, Timeout: hookTimeout}, func(payload P) P { return payload })
}

// Subject is an agent being spawned: what it is, where it goes and, once it
// exists, its id and pane.
type Subject struct {
	Kind agents.Kind `lua:"kind"`
	// Session is the new session's name, or the existing one's id.
	Session string     `lua:"session"`
	Dir     string     `lua:"dir"`
	Agent   string     `lua:"agent"`
	Pane    mux.PaneID `lua:"pane"`
}

// AgentsSetting is init.lua's agents: per agent program, how it starts.
var AgentsSetting = hook.NewSetting("agents", func(profiles map[string]profile) (map[agents.Kind]AgentConfig, error) {
	configs := make(map[agents.Kind]AgentConfig, len(profiles))
	for kind, profile := range profiles {
		configs[agents.Kind(kind)] = AgentConfig{
			Command: profile.Command,
			Tuning:  agents.Tuning{Model: profile.Model, Effort: agents.Effort(profile.Effort)},
		}
	}
	return configs, nil
})

// AgentConfig is how one agent program starts: its command, unless the
// program's own, and the model and effort it starts on unless a spawn names
// others.
type AgentConfig struct {
	Command []string
	Tuning  agents.Tuning
}

// DefaultAgentSetting is init.lua's default_agent: the agent a client starts
// when it names none, in place of the first one installed.
var DefaultAgentSetting = hook.NewSetting("default_agent", func(kind string) (agents.Kind, error) {
	if kind == "" {
		return "", errors.New("default_agent must name an agent")
	}
	return agents.Kind(kind), nil
})

type profile struct {
	Command []string `lua:"command,optional"`
	Model   string   `lua:"model,optional"`
	Effort  string   `lua:"effort,optional"`
}

func (p *profile) Validate() error {
	if len(p.Command) > 0 && p.Command[0] == "" {
		return errors.New("command must name a program")
	}
	return nil
}

// Request is an agent to spawn, and where.
type Request struct {
	worktrees.AgentRequest
	// Name is the new session's; with In set, the agent gets a window of
	// that session instead.
	Name string
	In   mux.SessionID
	// Dir is where the agent starts, absolute; with a worktree to create,
	// any directory of its repo.
	Dir      string
	Worktree *Target
	// Unique makes Name the first free one for a new session.
	Unique bool
	// Resume starts the agent on a conversation it had, in place of a new one.
	Resume *agents.Conversation
}

// Target is the worktree an agent works in: one to create, whose session
// the agent gets, or an existing one, by reference.
type Target struct {
	Create   *worktrees.CreateRequest
	Existing string
}

// Worktrees are the worktree operations spawn uses.
type Worktrees interface {
	Create(ctx context.Context, request worktrees.CreateRequest) (worktrees.Created, error)
	Find(ctx context.Context, ref string) (worktrees.Entry, error)
	Link(ctx context.Context, path string, session mux.SessionID) error
}

// Result is what spawn started.
type Result struct {
	Agent   string        `json:"agent"`
	Session mux.SessionID `json:"session"`
	// SessionName is the new session's name, when spawn made one.
	SessionName string     `json:"session_name,omitempty"`
	Pane        mux.PaneID `json:"pane"`
	Dir         string     `json:"dir"`
	// Worktree is the worktree the agent works in, if any.
	Worktree string `json:"worktree,omitempty"`
	// Send is the first prompt's send id, held until the agent is ready.
	Send     string   `json:"send,omitempty"`
	Warnings []string `json:"warnings,omitempty"`
}

// MCP is the stdio server that serves muxsy over MCP and the environment it
// needs to reach the daemon that started the agent.
type MCP struct {
	Command []string
	Env     map[string]string
}

// Spawner starts agents on this host.
type Spawner struct {
	Backend  mux.Backend
	Hooks    hook.Runner
	Settings hook.Settings
	Programs agents.Programs
	Agents   *agents.Tracker
	// MCP is how an agent whose program can take an MCP server per run
	// reaches muxsy; no command registers nothing.
	MCP MCP
	// Deliver queues the first prompt.
	Deliver   func(delivery.Send) (delivery.Send, error)
	Worktrees Worktrees
	// Names hands out free session names, shared with the session lifecycle.
	Names *lifecycle.Names
	// Find locates a program on this host, to tell which agents are installed.
	Find func(name string) (string, error)
	// ModelCatalog may be nil when the host does not list models.
	ModelCatalog   *agents.ModelCatalog
	SkillCatalog   *agents.SkillCatalog
	LaunchDisabled bool
}

// Spawn starts the agent request asks for.
func (s Spawner) Spawn(ctx context.Context, request Request) (Result, error) {
	if err := s.canStart(request.Prompt); err != nil {
		return Result{}, err
	}
	if !filepath.IsAbs(request.Dir) {
		return Result{}, fmt.Errorf("the directory %q is not absolute", request.Dir)
	}
	if request.Worktree != nil && request.Worktree.Create != nil {
		return s.inNewWorktree(ctx, request)
	}
	result := Result{Dir: request.Dir}
	var worktree string
	if request.Worktree != nil {
		entry, err := s.Worktrees.Find(ctx, request.Worktree.Existing)
		if err != nil {
			return result, err
		}
		worktree, result.Dir, result.Worktree = entry.Path, entry.Path, entry.Path
	}
	session := request.Name
	release := func() {}
	switch {
	case request.In != "":
		session = string(request.In)
	case request.Unique && s.Names != nil:
		// Claimed through the spawn.creating hooks, which see the name, until
		// the session exists.
		var err error
		if session, release, err = s.Names.Claim(ctx, request.Name); err != nil {
			return result, err
		}
		defer release()
	}
	start := worktrees.AgentStart{AgentRequest: request.AgentRequest, Session: session, Dir: result.Dir, Resume: request.Resume}
	started, warnings, err := s.Start([]worktrees.AgentStart{start}, func(launches []worktrees.Launch) ([]mux.PaneID, error) {
		launch := launches[0]
		if request.In != "" {
			result.Session = request.In
			pane, err := s.Backend.Spawn(ctx, mux.SpawnSpec{Session: request.In, Dir: result.Dir, Command: launch.Command, Env: launch.Env})
			return []mux.PaneID{pane}, err
		}
		var pane mux.PaneID
		var err error
		result.Session, result.SessionName, pane, err = s.session(ctx, mux.SessionSpec{Name: session, Dir: result.Dir, Command: launch.Command, Env: launch.Env})
		release()
		if err != nil && result.Session != "" {
			if killErr := s.kill(ctx, result.Session); killErr != nil {
				return nil, fmt.Errorf("%w; the session %s it made still runs: %w", err, result.Session, killErr)
			}
		}
		return []mux.PaneID{pane}, err
	})
	result.Warnings = append(result.Warnings, warnings...)
	if err != nil {
		return result, err
	}
	result.Agent, result.Pane, result.Send = started[0].Agent, started[0].Pane, started[0].Send
	if worktree != "" && request.In == "" {
		if err := s.Worktrees.Link(ctx, worktree, result.Session); err != nil {
			result.Warnings = append(result.Warnings, fmt.Sprintf("the session is not linked to its worktree: %v", err))
		}
	}
	return result, nil
}

// inNewWorktree makes a worktree whose session's agent pane runs the agent.
func (s Spawner) inNewWorktree(ctx context.Context, request Request) (Result, error) {
	if request.In != "" {
		return Result{}, errors.New("a new worktree opens a session of its own, so it cannot go in another")
	}
	create := *request.Worktree.Create
	create.Dir = request.Dir
	if create.Name == "" {
		create.Name = request.Name
	}
	create.Agent = &request.AgentRequest
	created, err := s.Worktrees.Create(ctx, create)
	result := Result{
		Agent: created.Agent, Session: created.Session, Pane: created.AgentPane, Dir: created.Path,
		Worktree: created.Path, Send: created.Send, Warnings: created.Warnings,
	}
	if err == nil && result.Agent == "" {
		err = fmt.Errorf("the worktree %s opened without the agent", created.Path)
	}
	return result, err
}

// Start starts an agent per start in the panes makePanes makes.
func (s Spawner) Start(starts []worktrees.AgentStart, makePanes worktrees.PaneMaker) ([]worktrees.Started, []string, error) {
	var warnings []string
	launches := make([]worktrees.Launch, 0, len(starts))
	unreserve := func() {
		for _, launch := range launches {
			s.Agents.Unreserve(launch.ID)
		}
	}
	for _, start := range starts {
		launch, launchWarnings, err := s.launch(start)
		warnings = append(warnings, launchWarnings...)
		if err != nil {
			unreserve()
			return nil, warnings, err
		}
		launches = append(launches, launch)
	}
	panes, err := makePanes(launches)
	if err == nil && len(panes) != len(launches) {
		err = fmt.Errorf("%d agent panes were made for %d agents", len(panes), len(launches))
	}
	if err != nil {
		unreserve()
		return nil, warnings, err
	}
	started := make([]worktrees.Started, 0, len(launches))
	for index, launch := range launches {
		start := starts[index]
		send, startedWarnings := s.started(launch, panes[index], start)
		s.Agents.RememberLaunch(panes[index], launch.ID, agents.LaunchPlan{
			Dir: start.Dir, Tuning: start.Tuning, Resume: start.Resume, Fork: start.Fork,
			Worktree: start.Worktree, FirstSend: send, Initiator: start.Initiator, Labels: start.Labels,
		})
		warnings = append(warnings, startedWarnings...)
		started = append(started, worktrees.Started{Agent: launch.ID, Pane: panes[index], Send: send})
	}
	return started, warnings, nil
}

// ErrCannotResume is a start that asked to resume a conversation its agent
// cannot resume, and ErrCannotFork one that asked to fork one its agent
// cannot fork.
var (
	ErrCannotResume = errors.New("the agent cannot resume that conversation")
	ErrCannotFork   = errors.New("the agent cannot fork a conversation")
)

// launch reserves the agent start asks for, for a pane of its session in its
// directory, once the spawn.creating hooks let it start.
func (s Spawner) launch(start worktrees.AgentStart) (worktrees.Launch, []string, error) {
	if err := s.canStart(start.Prompt); err != nil {
		return worktrees.Launch{}, nil, err
	}
	kind, tuning, session, dir := start.Kind, start.Tuning, start.Session, start.Dir
	program, ok := s.Programs[kind]
	if !ok {
		return worktrees.Launch{}, nil, fmt.Errorf("muxsy knows no agent program %q", kind)
	}
	launch, err := s.command(kind, program)
	if err != nil {
		return worktrees.Launch{}, nil, err
	}
	if start.Resume != nil {
		resumer, ok := program.(agents.Resumer)
		if !ok {
			return worktrees.Launch{}, nil, fmt.Errorf("%w: %s", ErrCannotResume, kind)
		}
		if launch, ok = resumer.Resume(launch, *start.Resume); !ok {
			return worktrees.Launch{}, nil, fmt.Errorf("%w: %s", ErrCannotResume, kind)
		}
	}
	if start.Fork != nil {
		forker, ok := program.(agents.Forker)
		if !ok {
			return worktrees.Launch{}, nil, fmt.Errorf("%w: %s", ErrCannotFork, kind)
		}
		if launch, err = forker.Fork(launch, *start.Fork, dir); err != nil {
			return worktrees.Launch{}, nil, fmt.Errorf("fork the %s conversation: %w", kind, err)
		}
	}
	var models []agents.Model
	if s.ModelCatalog != nil {
		models = s.ModelCatalog.Kept(kind)
	}
	defaults := s.config(kind).Tuning
	tuning.Model = cmp.Or(tuning.Model, defaults.Model)
	// init.lua's effort is for its kind, not for a model it does not suit.
	if tuning.Effort == "" && defaults.Effort != "" && agents.Takes(program, models, tuning.Model, defaults.Effort) {
		tuning.Effort = defaults.Effort
	}
	tuned, err := agents.TuneArgs(kind, program, tuning, models)
	if err != nil {
		return worktrees.Launch{}, nil, err
	}
	launch = append(slices.Clone(launch), tuned...)
	if registrar, ok := program.(agents.MCPServer); ok && len(s.MCP.Command) > 0 {
		launch = append(slices.Clone(launch), registrar.MCPArgs(s.MCP.Command, s.MCP.Env)...)
	}
	vetoed := SpawnCreating.Fire(s.Hooks, Subject{Kind: kind, Session: session, Dir: dir})[0]
	if vetoed.Veto != "" {
		return worktrees.Launch{}, vetoed.Warnings, &hook.VetoError{Reason: vetoed.Veto}
	}
	id := s.Agents.Reserve()
	s.Agents.Expect(id, start.Initiator, start.Labels)
	env := map[string]string{}
	maps.Copy(env, start.Env)
	env[mux.AgentEnv] = id
	return worktrees.Launch{ID: id, Kind: kind, Command: launch, Env: env, Session: session, Dir: dir}, vetoed.Warnings, nil
}

func (s Spawner) canStart(prompt string) error {
	if s.LaunchDisabled {
		return api.Disabled("agent launch")
	}
	if prompt != "" && s.Deliver == nil {
		return api.Disabled("agent messaging")
	}
	return nil
}

// started records a launched agent in pane and queues its first prompt.
func (s Spawner) started(launch worktrees.Launch, pane mux.PaneID, start worktrees.AgentStart) (string, []string) {
	s.Agents.Spawned(launch.ID, launch.Kind, pane)
	warnings := SpawnCreated.Fire(s.Hooks, Subject{Kind: launch.Kind, Session: launch.Session, Dir: launch.Dir, Agent: launch.ID, Pane: pane})[0].Warnings
	if start.Prompt == "" {
		return "", warnings
	}
	// The agent runs either way, so a failure here is a warning: an error
	// would lose its id, and a retry would start a second agent.
	sent, err := s.Deliver(delivery.Send{Agent: launch.ID, Pane: pane, Kind: launch.Kind, Text: start.Prompt, Cause: start.Cause})
	if err != nil {
		return "", append(warnings, fmt.Sprintf("the first prompt was not queued: %v", err))
	}
	return sent.ID, warnings
}

// Kinds are the agents this host can start, by kind, and the one it starts
// by default: init.lua's default_agent, else the first installed. A
// configured default counts as installed though this daemon's PATH lacks it:
// the multiplexer, whose PATH may differ, starts it.
func (s Spawner) Kinds() (installed []agents.Kind, preferred agents.Kind) {
	for _, kind := range slices.Sorted(maps.Keys(s.Programs)) {
		command, err := s.command(kind, s.Programs[kind])
		if err != nil || len(command) == 0 || s.Find == nil {
			continue
		}
		if _, err := s.Find(command[0]); err == nil {
			installed = append(installed, kind)
		}
	}
	if configured, ok := DefaultAgentSetting.Get(s.Settings); ok {
		if _, known := s.Programs[configured]; known {
			if !slices.Contains(installed, configured) {
				installed = append(installed, configured)
				slices.Sort(installed)
			}
			return installed, configured
		}
	}
	if len(installed) > 0 {
		preferred = installed[0]
	}
	return installed, preferred
}

// config is init.lua's agents entry for kind, empty when it has none.
func (s Spawner) config(kind agents.Kind) AgentConfig {
	configs, _ := AgentsSetting.Get(s.Settings)
	return configs[kind]
}

// Defaults are init.lua's model and effort for kind.
func (s Spawner) Defaults(kind agents.Kind) agents.Tuning { return s.config(kind).Tuning }

// ErrNoModelList is an agent that cannot list its models.
var ErrNoModelList = errors.New("cannot list its models")

// Models are the models kind lists, each with the efforts it takes as
// EffortsFor says, and when they were listed; kept up to ModelCatalogTTL, they
// are listed through the kind's command the first time they are needed.
func (s Spawner) Models(ctx context.Context, kind agents.Kind) ([]agents.Model, time.Time, error) {
	program, ok := s.Programs[kind]
	if !ok {
		return nil, time.Time{}, fmt.Errorf("muxsy knows no agent program %q", kind)
	}
	lister, ok := program.(agents.ModelLister)
	if !ok || s.ModelCatalog == nil {
		return nil, time.Time{}, fmt.Errorf("%s %w", kind, ErrNoModelList)
	}
	command, err := s.command(kind, program)
	if err != nil {
		return nil, time.Time{}, err
	}
	listed, at, err := s.ModelCatalog.Models(ctx, kind, lister, command)
	models := make([]agents.Model, 0, len(listed))
	for _, model := range listed {
		models = append(models, agents.Model{ID: model.ID, Efforts: agents.EffortsFor(program, listed, model.ID)})
	}
	return models, at, err
}

// Command is what starts an agent of kind.
func (s Spawner) Command(kind agents.Kind) ([]string, error) {
	program, ok := s.Programs[kind]
	if !ok {
		return nil, fmt.Errorf("muxsy knows no agent program %q", kind)
	}
	return s.command(kind, program)
}

// command is what starts an agent of kind: init.lua's, else its program's.
func (s Spawner) command(kind agents.Kind, program agents.Program) ([]string, error) {
	if command := s.config(kind).Command; len(command) > 0 {
		return command, nil
	}
	launcher, ok := program.(agents.Launcher)
	if !ok {
		return nil, fmt.Errorf("muxsy cannot start %s; give its command in init.lua's agents", kind)
	}
	return launcher.Command(), nil
}

// session makes a session running the agent and returns it, its name as
// the multiplexer stored it, and its pane.
func (s Spawner) session(ctx context.Context, spec mux.SessionSpec) (mux.SessionID, string, mux.PaneID, error) {
	sessions, err := mux.SessionsOf(s.Backend)
	if err != nil {
		return "", "", "", err
	}
	id, name, err := sessions.CreateSession(ctx, spec)
	if err != nil {
		return "", "", "", err
	}
	// A confirmed launch needs its pane registered even if the caller left.
	lookup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	read, err := s.Backend.Snapshot(lookup)
	if err != nil {
		return id, name, "", err
	}
	if pane, ok := read.FirstPane(id); ok {
		return id, name, pane, nil
	}
	return id, name, "", fmt.Errorf("the new session %s has no pane", id)
}

func (s Spawner) kill(ctx context.Context, session mux.SessionID) error {
	sessions, err := mux.SessionsOf(s.Backend)
	if err != nil {
		return err
	}
	return sessions.KillSession(ctx, session)
}

var _ worktrees.Launcher = Spawner{}
