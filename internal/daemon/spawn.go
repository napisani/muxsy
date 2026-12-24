package daemon

import (
	"context"
	"errors"
	"fmt"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/host"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/spawn"
	"github.com/napisani/muxsy/internal/worktrees"
)

// spawnTarget is the host an agent starts on: the one host names, else the
// one whose session in names.
func spawnTarget(s *Server, params *api.SpawnParams) (host.Name, error) {
	if params.Host != "" {
		return onHost(func(p *api.SpawnParams) *string { return &p.Host })(s, params)
	}
	return atAddress(func(p *api.SpawnParams) *string { return &p.In })(s, params)
}

func (s *Server) spawnAgent(ctx context.Context, params api.SpawnParams) (api.Spawned, error) {
	if s.deps.Spawner == nil {
		return api.Spawned{}, &api.Error{Code: api.CodeUnsupported, Message: "this daemon starts no agents"}
	}
	dir, err := host.Path(params.Dir)
	if err != nil {
		return api.Spawned{}, invalidParams(err)
	}
	labels, err := labelsOf(params.Labels)
	if err != nil {
		return api.Spawned{}, err
	}
	request := spawn.Request{
		AgentRequest: worktrees.AgentRequest{
			Kind: agents.Kind(params.Kind), Tuning: tuningOf(params.AgentTuning), Prompt: params.Prompt,
			Initiator: s.callerOf(ctx, senderOf(params.From)).initiator(), Labels: labels,
		},
		Name: params.Name, Dir: dir, Unique: params.Unique,
	}
	if params.Worktree != nil {
		if s.deps.Capabilities != nil && !s.deps.Capabilities.Worktrees {
			return api.Spawned{}, api.Disabled("managed worktrees")
		}
		target, err := targetOf(*params.Worktree)
		if err != nil {
			return api.Spawned{}, invalidParams(err)
		}
		request.Worktree = &target
	}
	if params.In != "" {
		current, err := s.deps.Snapshots.Load()
		if err != nil {
			return api.Spawned{}, err
		}
		session, err := s.deps.Sessions.Resolve(params.In, current, s.deps.Self)
		if err != nil {
			return api.Spawned{}, invalidParams(err)
		}
		request.In = mux.SessionID(session.ID)
	}
	result, err := s.deps.Spawner.Spawn(ctx, request)
	return wireSpawned(result), err
}

// WorktreeSessions are the session operations a worktree needs, through the
// Server's lifecycle.
type WorktreeSessions struct{ server *Server }

// WorktreeSessions binds a worktree Manager to the Server's sessions.
func (s *Server) WorktreeSessions() WorktreeSessions { return WorktreeSessions{server: s} }

func (w WorktreeSessions) Remove(_ context.Context, id mux.SessionID) error {
	current, err := w.server.deps.Snapshots.Load()
	if err != nil {
		return err
	}
	for _, session := range current.All {
		if session.Host == host.Local && session.ID == string(id) {
			removed := w.server.deps.Lifecycle.Remove(session, current.Visible, mux.NoClient)
			if removed.Failure != "" {
				return errors.New(removed.Failure)
			}
			return nil
		}
	}
	return nil
}

func (w WorktreeSessions) Categorize(ctx context.Context, id mux.SessionID, category string) error {
	if _, err := w.server.deps.Snapshots.Load(); err != nil {
		return err
	}
	short, ok, err := w.server.deps.Sessions.shortOf(ctx, id)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("the session %s has no id yet", id)
	}
	return w.server.deps.Sessions.Set(ctx, short, SettingCategory, category)
}

func (s *Server) agentKinds(_ context.Context, _ api.AgentKindsParams) (api.AgentKinds, error) {
	if s.deps.Spawner == nil {
		return api.AgentKinds{}, &api.Error{Code: api.CodeUnsupported, Message: "this daemon starts no agents"}
	}
	installed, preferred := s.deps.Spawner.Kinds()
	options := make([]api.AgentOptions, 0, len(installed))
	for _, kind := range installed {
		options = append(options, wireAgentOptions(kind, s.deps.Spawner.Programs[kind], s.deps.Spawner.Defaults(kind)))
	}
	return wireAgentKinds(installed, preferred, options), nil
}

func (s *Server) agentModels(ctx context.Context, params api.AgentModelsParams) (api.AgentModels, error) {
	if s.deps.Spawner == nil {
		return api.AgentModels{}, &api.Error{Code: api.CodeUnsupported, Message: "this daemon starts no agents"}
	}
	models, at, err := s.deps.Spawner.Models(ctx, agents.Kind(params.Kind))
	if errors.Is(err, spawn.ErrNoModelList) {
		return api.AgentModels{}, &api.Error{Code: api.CodeUnsupported, Message: err.Error()}
	}
	return wireAgentModels(models, at), err
}
