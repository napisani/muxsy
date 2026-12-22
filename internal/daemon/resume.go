package daemon

import (
	"context"
	"fmt"

	"github.com/napisani/muxsy/api"
)

func (s *Server) stoppedAgents(ctx context.Context, _ api.StoppedParams) (api.Stopped, error) {
	entries, err := s.continuity.stopped(ctx)
	if err != nil {
		return api.Stopped{}, err
	}
	stopped := api.Stopped{Agents: []api.StoppedAgent{}}
	for _, entry := range entries {
		stopped.Agents = append(stopped.Agents, api.StoppedAgent{
			ID: entry.Short, Kind: string(entry.Kind), Dir: entry.Dir, Session: entry.Session, SessionName: entry.SessionName, Seen: entry.Seen,
		})
	}
	return stopped, nil
}

func (s *Server) resumeAgent(ctx context.Context, params api.ResumeParams) (api.Spawned, error) {
	if s.deps.AgentEntries == nil {
		return api.Spawned{}, &api.Error{Code: api.CodeUnsupported, Message: "this daemon remembers no agents"}
	}
	entry, found, err := s.deps.AgentEntries.Named(ctx, params.Agent)
	if err != nil {
		return api.Spawned{}, err
	}
	if !found {
		return api.Spawned{}, invalidParams(fmt.Errorf("no agent %s on %s", params.Agent, s.deps.Self))
	}
	result, err := s.continuity.resume(ctx, entry, resumeStart{})
	return wireSpawned(result), err
}

// prepareResume refuses an agent, or a command muxsy runs for a hook or an
// automation, where the call arrives: reviving a stopped conversation is a
// person's decision (ADR 0036).
func (s *Server) prepareResume(ctx context.Context, _ *api.ResumeParams) error {
	if sender := s.sender(ctx, nil); sender != nil {
		return &api.Error{Code: api.CodeAgentCaller, Message: fmt.Sprintf(
			"%s is an agent; only a person resumes a stopped agent: tell your user which one to resume", sender.ID)}
	}
	if s.ranByDaemon(ctx) {
		return &api.Error{Code: api.CodeAgentCaller, Message: "muxsy runs this command for a hook or an automation; only a person resumes a stopped agent"}
	}
	return nil
}
