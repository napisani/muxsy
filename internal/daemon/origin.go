package daemon

import (
	"context"
	"maps"

	"github.com/napisani/muxsy/internal/agents"
)

// automationInitiator is an automation of this host, by its address.
func (s *Server) automationInitiator(name string) agents.Initiator {
	return agents.Initiator{Kind: agents.ByAutomation, ID: string(s.deps.Self) + "/" + name}
}

// inheritLabels adds the labels of this host's calling agent under the
// labels a spawn or fork names, before the call goes to whichever host
// starts the agent: that host cannot read another host's agents.
func (s *Server) inheritLabels(ctx context.Context, own map[string]string) map[string]string {
	c := s.callerOf(ctx, nil)
	if !c.isAgent || len(c.agent.Labels) == 0 {
		return own
	}
	return c.agent.Labels.With(own)
}

// labelsOf checks labels a call names.
func labelsOf(labels map[string]string) (agents.Labels, error) {
	if len(labels) == 0 {
		return nil, nil
	}
	own := agents.Labels(maps.Clone(labels))
	if err := own.Validate(); err != nil {
		return nil, invalidParams(err)
	}
	return own, nil
}
