package daemon

import (
	"context"
	"strings"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/agents/delivery"
	"github.com/napisani/muxsy/internal/conversation"
	"github.com/napisani/muxsy/internal/host"
)

func (s *Server) newConversations() *conversation.Reader {
	from := conversation.Sources{Run: s.deps.Commands, Reply: s.lastReply}
	if s.deps.Agents != nil {
		from.Program = s.deps.Agents.Program
	}
	if s.deps.Spawner != nil {
		from.Command = s.deps.Spawner.Command
	}
	if s.deps.Deliverer != nil {
		from.Sent = s.deps.Deliverer.Delivered
	} else {
		from.Sent = func(string) []delivery.Send { return nil }
	}
	return conversation.NewReader(from)
}

// history is a page of the agent's conversation.
func (s *Server) history(ctx context.Context, params api.HistoryParams) (api.History, error) {
	agent, err := s.agent(params.Agent)
	if err != nil {
		return api.History{}, invalidParams(err)
	}
	page, err := s.conversations.Page(ctx, agent, params)
	if err != nil {
		return api.History{}, invalidParams(err)
	}
	return page, nil
}

// historyFromPeer names the agents in it as this host does: a sender on
// another host already has its host in front.
func historyFromPeer(peer host.Name, page *api.History) {
	page.Agent = qualify(peer, page.Agent)
	for index := range page.Turns {
		if turn := &page.Turns[index]; !strings.Contains(turn.From, "/") {
			turn.From = qualify(peer, turn.From)
		}
	}
}
