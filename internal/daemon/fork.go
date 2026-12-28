package daemon

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/host"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/snapshot"
	"github.com/napisani/muxsy/internal/spawn"
	"github.com/napisani/muxsy/internal/worktrees"
)

// fork starts a new agent of the named agent's kind on a copy of its
// conversation: in a new worktree branched from the line the agent has
// checked out, or with here in the agent's own directory.
func (s *Server) fork(ctx context.Context, params api.ForkParams) (api.Spawned, error) {
	if !s.canLaunch() {
		return api.Spawned{}, api.Disabled("agent launch")
	}
	if s.deps.Spawner == nil || s.deps.Agents == nil {
		return api.Spawned{}, &api.Error{Code: api.CodeUnsupported, Message: "this daemon starts no agents"}
	}
	agent, err := s.agent(params.Agent)
	if err != nil {
		return api.Spawned{}, invalidParams(err)
	}
	tuning, err := s.conversationTuning(agent.Kind, params.AgentTuning)
	if err != nil {
		return api.Spawned{}, err
	}
	session, dir, err := s.paneOf(agent.Pane)
	if err != nil {
		return api.Spawned{}, invalidParams(err)
	}
	labels, err := labelsOf(params.Labels)
	if err != nil {
		return api.Spawned{}, err
	}
	name := cmp.Or(params.Name, session+"-fork")
	request := spawn.Request{
		AgentRequest: worktrees.AgentRequest{
			Kind: agent.Kind, Tuning: tuning, Prompt: params.Prompt,
			Fork:      &agents.Conversation{ID: agent.Session, Transcript: agent.Transcript},
			Initiator: s.callerOf(ctx, senderOf(params.From)).initiator(), Labels: labels,
		},
		Name: name, Dir: dir, Unique: params.Name == "",
	}
	if !params.Here {
		if s.deps.Worktrees == nil {
			return api.Spawned{}, &api.Error{Code: api.CodeUnsupported, Message: "this daemon makes no worktrees; fork the agent here instead"}
		}
		start, err := s.deps.Worktrees.ForkStart(ctx, dir, name, params.Name == "")
		if errors.Is(err, worktrees.ErrDetached) {
			return api.Spawned{}, invalidParams(fmt.Errorf("fork %s: %w; fork it here instead", agent.ID, err))
		}
		if err != nil {
			return api.Spawned{}, invalidParams(fmt.Errorf("fork %s into a worktree: %w", agent.ID, err))
		}
		request.Name = start.Line
		request.Worktree = &spawn.Target{Create: &worktrees.CreateRequest{Name: start.Line, Start: start}}
	}
	result, err := s.deps.Spawner.Spawn(ctx, request)
	if errors.Is(err, spawn.ErrCannotFork) || errors.Is(err, agents.ErrNoConversation) {
		return wireSpawned(result), invalidParams(err)
	}
	return wireSpawned(result), err
}

// paneOf is the name of this host's session that shows pane, and the pane's
// directory.
func (s *Server) paneOf(pane mux.PaneID) (string, string, error) {
	current, err := s.deps.Snapshots.Load()
	if err != nil {
		return "", "", err
	}
	for _, session := range current.All {
		if session.Host != host.Local {
			continue
		}
		for _, window := range session.Windows {
			index := slices.IndexFunc(window.Panes, func(found snapshot.Pane) bool { return mux.PaneID(found.ID) == pane })
			if index < 0 {
				continue
			}
			if dir := window.Panes[index].Dir; dir != "" {
				return session.Name, dir, nil
			}
			return "", "", fmt.Errorf("the directory of pane %s is unknown", pane)
		}
	}
	return "", "", fmt.Errorf("no session shows pane %s", pane)
}
