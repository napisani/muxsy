package daemon

import (
	"context"
	"fmt"
	"strings"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/store"
)

func (s *Server) stoppedAgents(ctx context.Context, params api.StoppedParams) (api.Stopped, error) {
	if params.Select != nil && params.Select.Empty() {
		return api.Stopped{}, invalidParams(fmt.Errorf("the selector names no agents; set agents, labels or initiator"))
	}
	entries, err := s.continuity.stopped(ctx, params.Select)
	if err != nil {
		return api.Stopped{}, err
	}
	stopped := api.Stopped{Agents: []api.StoppedAgent{}}
	for _, entry := range entries {
		stopped.Agents = append(stopped.Agents, wireStopped(entry))
	}
	return stopped, nil
}

// selects reports whether selector, nil for every agent, names entry.
func selects(selector *api.Selector, entry store.AgentEntry) bool {
	return selector == nil || selector.Matches([]string{entry.Short, entry.Run}, entry.Labels, wireInitiator(entry.Initiator))
}

func (s *Server) conversationTuning(kind agents.Kind, request api.AgentTuning) (agents.Tuning, error) {
	if request != (api.AgentTuning{}) && !agents.FeaturesOf(s.deps.AgentPrograms[kind]).ConversationTuning {
		return agents.Tuning{}, &api.Error{Code: api.CodeUnsupported, Message: fmt.Sprintf("%s does not support tuning a saved conversation", kind)}
	}
	return tuningOf(request), nil
}

// resumeAgent starts a stopped agent again. People, agents and automations
// may: a resumed conversation is stopped again as easily (ADR 0037).
func (s *Server) resumeAgent(ctx context.Context, params api.ResumeParams) (api.Spawned, error) {
	entry, err := s.continuity.named(ctx, params.Agent)
	if err != nil {
		return api.Spawned{}, err
	}
	tuning, err := s.conversationTuning(entry.Kind, params.AgentTuning)
	if err != nil {
		return api.Spawned{}, err
	}
	result, err := s.continuity.resume(ctx, entry, resumeStart{Tuning: tuning})
	return wireSpawned(result), err
}

// isIdentity reports whether address names an agent identity, such as g3
// or supermicro/g3, rather than a run, a pane or a session.
func isIdentity(address string) bool {
	if _, local, ok := strings.Cut(address, "/"); ok {
		address = local
	}
	digits, ok := strings.CutPrefix(address, "g")
	if !ok || digits == "" {
		return false
	}
	for _, r := range digits {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
