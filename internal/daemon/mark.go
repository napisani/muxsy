package daemon

import (
	"context"
	"fmt"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/delivery"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/snapshot"
)

// prepareMark refuses a call by anyone but a person, where it arrives, before
// it is forwarded (ADR 0027): an agent that marked its workers seen would
// silence the inbox of the person who has to read them.
func (s *Server) prepareMark(ctx context.Context, params *api.MarkParams) error {
	if sender := s.sender(ctx, senderOf(params.From)); sender != nil {
		return &api.Error{Code: api.CodeAgentCaller, Message: fmt.Sprintf(
			"%s is an agent; only a person marks an agent: tell your user what needs their attention", sender.ID)}
	}
	if s.ranByDaemon(ctx) {
		return &api.Error{Code: api.CodeAgentCaller, Message: "muxsy runs this command for a hook or an automation; only a person marks an agent"}
	}
	return nil
}

func (s *Server) mark(ctx context.Context, params api.MarkParams) (api.MarkResult, error) {
	agent, err := s.agent(params.Agent)
	if err != nil {
		return api.MarkResult{}, invalidParams(err)
	}
	marked, err := s.deps.Agents.Mark(agent.ID, agents.MarkAction(params.Action), params.Until, params.Through)
	if err != nil {
		return api.MarkResult{}, invalidParams(err)
	}
	s.deps.Logger.Info("agent.mark", "agent", agent.ID, "action", string(params.Action), "until", params.Until.Format(time.RFC3339))
	if pin := params.Action == api.MarkPin; (pin || params.Action == api.MarkUnpin) && marked.Identity != "" && s.deps.AgentEntries != nil {
		if err := s.deps.AgentEntries.Pin(ctx, marked.Identity, pin); err != nil {
			s.deps.Logger.Warn("agent.pin", "agent", marked.Identity, "err", err.Error())
		}
	}
	return api.MarkResult{Agent: wireAgents([]agents.Agent{marked}, time.Now())[0]}, nil
}

// byPerson reports whether a call is a person's at this host's own socket:
// not an agent's, not from a command muxsy runs for a hook or an automation,
// and not one that came over the network. A call another host forwards, or a
// paired client makes, carries no provenance beyond the agent it names, so
// that client marks with agent.mark, which is checked where it starts.
func (s *Server) byPerson(ctx context.Context, from *delivery.Sender) bool {
	if _, network := ctx.Value(connectionKey{}).(int); network {
		return false
	}
	return s.sender(ctx, from) == nil && !s.ranByDaemon(ctx)
}

// seenAgent marks the agent a person just engaged with seen through the time
// they did, so a result that landed since stays unread; the zero time is now.
// The call has already succeeded, so a refusal here is only logged.
func (s *Server) seenAgent(id string, through time.Time) {
	if s.deps.Agents == nil {
		return
	}
	if _, err := s.deps.Agents.Mark(id, agents.MarkSeen, time.Time{}, through); err != nil {
		s.deps.Logger.Warn("agent.seen", "agent", id, "err", err.Error())
		return
	}
	s.Refresh()
}

// seenOnSwitch marks the agents in the window a person's switch to session
// shows seen: the named window, else the session's active one (ADR 0027).
func (s *Server) seenOnSwitch(session, window string) {
	if s.deps.Agents == nil {
		return
	}
	owned, err := s.own(session, "")
	if err != nil {
		s.deps.Logger.Warn("agent.seen", "session", session, "err", err.Error())
		return
	}
	shown := owned.Windows
	for _, candidate := range owned.Windows {
		if (window != "" && candidate.ID == window) || (window == "" && candidate.Active) {
			shown = []snapshot.Window{candidate}
			break
		}
	}
	var panes []mux.PaneID
	for _, candidate := range shown {
		for _, pane := range candidate.Panes {
			panes = append(panes, mux.PaneID(pane.ID))
		}
	}
	if s.deps.Agents.MarkSeen(panes) {
		s.Refresh()
	}
}
