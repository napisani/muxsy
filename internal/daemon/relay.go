package daemon

import (
	"context"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/host"
	"github.com/napisani/muxsy/internal/relay"
)

// PublishRelayed hands a relay's events about other hosts to subscribers.
func (s *Server) PublishRelayed(events []api.Event) {
	if len(events) > 0 {
		s.hub.notify(events)
	}
}

// peers are the links to other hosts' daemons: a *relay.Relay, or a fake in
// the dispatcher's tests.
type peers interface {
	Known(name host.Name) bool
	Peer(name host.Name) (relay.Connection, error)
	Await(ctx context.Context, name host.Name) (relay.Connection, error)
	Merge(list api.SessionList) api.SessionList
	Names() []host.Name
}

// relayed reports whether name is a peer this daemon relays.
func (s *Server) relayed(name host.Name) bool {
	return s.peers != nil && name != host.Local && name != s.deps.Self && s.peers.Known(name)
}
