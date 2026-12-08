package daemon

import (
	"context"
	"errors"
	"fmt"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/host"
)

func skillTarget(s *Server, params *api.AgentSkillsParams) (host.Name, error) {
	if params.Agent == "" {
		if params.Kind == "" {
			return "", invalidParams(errors.New("an agent or kind is required"))
		}
		return onHost(func(p *api.AgentSkillsParams) *string { return &p.Host })(s, params)
	}
	if params.Host != "" || params.Kind != "" || params.Dir != "" {
		return "", invalidParams(errors.New("agent cannot be combined with host, kind or dir"))
	}
	return atAddress(func(p *api.AgentSkillsParams) *string { return &p.Agent })(s, params)
}

func (s *Server) agentSkills(ctx context.Context, params api.AgentSkillsParams) (api.AgentSkills, error) {
	spawner := s.deps.Spawner
	if spawner == nil || spawner.SkillCatalog == nil {
		return api.AgentSkills{}, &api.Error{Code: api.CodeUnsupported, Message: "this daemon has no skill catalog"}
	}
	kind, dir, err := s.skillScope(params)
	if err != nil {
		return api.AgentSkills{}, invalidParams(err)
	}
	program, ok := spawner.Programs[kind]
	if !ok {
		return api.AgentSkills{}, invalidParams(fmt.Errorf("muxsy knows no agent program %q", kind))
	}
	lister, ok := program.(agents.SkillLister)
	if !ok {
		return api.AgentSkills{}, &api.Error{Code: api.CodeUnsupported, Message: fmt.Sprintf("%s has no skill catalog", kind)}
	}
	skills, at, err := spawner.SkillCatalog.List(ctx, kind, lister, dir, params.Refresh)
	return wireAgentSkills(skills, at), err
}

func (s *Server) skillScope(params api.AgentSkillsParams) (agents.Kind, string, error) {
	if params.Agent == "" {
		dir, err := host.Path(params.Dir)
		return agents.Kind(params.Kind), dir, err
	}
	agent, err := s.agent(params.Agent)
	if err != nil {
		return "", "", err
	}
	_, dir, err := s.paneOf(agent.Pane)
	return agent.Kind, dir, err
}
