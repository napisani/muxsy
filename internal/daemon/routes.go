package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/agents/delivery"
	"github.com/napisani/muxsy/internal/host"
	"github.com/napisani/muxsy/internal/relay"
	"github.com/napisani/muxsy/internal/snapshot"
)

// Method declares one daemon method: how its params decode, the host it runs
// on, and what the daemon does around it. The host that owns what a call
// names answers it; a call for another host is forwarded to that host's
// daemon, which acts with its own paths, config and trust.
type Method[P, R any] struct {
	Name string
	// Local answers the call on this host.
	Local func(s *Server, ctx context.Context, params P) (R, error)
	// Target is the host the call is for, read from its params, which it
	// rewrites to the form that host reads. Nil is this host only.
	Target func(s *Server, params *P) (host.Name, error)
	// Prepare runs where the call arrived, before routing: validation, and
	// what only this host knows, such as which agent is calling.
	Prepare func(s *Server, ctx context.Context, params *P) error
	// ToPeer and FromPeer adapt a forwarded call and its answer: drop what
	// is this host's alone, qualify the ids the peer answers with.
	ToPeer   func(s *Server, peer host.Name, params *P)
	FromPeer func(peer host.Name, result *R)
	// After runs where the call arrived, on any successful answer.
	After func(s *Server, ctx context.Context, params P, result *R)
	// Requires is the protocol a peer needs to take these params; nil is
	// any peer serving the method.
	Requires func(params P) api.Protocol
	// Optional lets the call come without params.
	Optional bool
	// Timeout bounds the call; zero is callTimeout.
	Timeout time.Duration
	// Changes reports that the published list may be out of date after it,
	// Audited that an agent's call is recorded, and AuditPeople that a
	// person's is too. Detail, when set, is what the record says of the call
	// in place of the detail read from any method's params.
	Changes     bool
	Audited     bool
	AuditPeople bool
	Detail      func(params P, result R) string
}

// route is a Method with its types erased, as the dispatcher holds it.
type route struct {
	timeout     time.Duration
	changes     bool
	audited     bool
	auditPeople bool
	// detail is Method.Detail on the call's raw params and its result.
	// CONTRACT: the result is route.call's, any method's own.
	detail func(params json.RawMessage, result any) string
	// CONTRACT: each method's own result, which encoding/json encodes.
	call func(s *Server, ctx context.Context, params json.RawMessage) (any, error)
}

func (m Method[P, R]) route() namedRoute {
	// CONTRACT: route.detail's signature, shared by every method's result.
	var detail func(json.RawMessage, any) string
	if m.Detail != nil {
		// CONTRACT: route.detail's signature, shared by every method's result.
		detail = func(raw json.RawMessage, result any) string {
			var params P
			_ = json.Unmarshal(raw, &params)
			// SAFETY: result is what serve answered, an R, or nil on an error.
			answered, _ := result.(R)
			return m.Detail(params, answered)
		}
	}
	return namedRoute{name: m.Name, route: route{
		detail:      detail,
		timeout:     m.Timeout,
		changes:     m.Changes,
		audited:     m.Audited,
		auditPeople: m.AuditPeople,
		// CONTRACT: route.call's signature, shared by every method's result.
		call: func(s *Server, ctx context.Context, raw json.RawMessage) (any, error) {
			return m.serve(s, ctx, raw)
		},
	}}
}

// serve decodes, routes and answers one call.
func (m Method[P, R]) serve(s *Server, ctx context.Context, raw json.RawMessage) (R, error) {
	var params P
	var result R
	if len(raw) > 0 || !m.Optional {
		if err := decodeParams(raw, &params); err != nil {
			return result, err
		}
	}
	if m.Prepare != nil {
		if err := m.Prepare(s, ctx, &params); err != nil {
			return result, err
		}
	}
	var peer host.Name
	if m.Target != nil {
		var err error
		if peer, err = m.Target(s, &params); err != nil {
			return result, err
		}
	}
	var err error
	if peer == "" {
		result, err = m.Local(s, ctx, params)
	} else {
		result, err = m.forward(s, ctx, peer, params)
	}
	if err == nil && m.After != nil {
		m.After(s, ctx, params, &result)
	}
	return result, err
}

// forward has peer's daemon answer the call, once it can take it.
func (m Method[P, R]) forward(s *Server, ctx context.Context, peer host.Name, params P) (R, error) {
	var result R
	var required api.Protocol
	if m.Requires != nil {
		required = m.Requires(params)
	}
	client, err := s.peer(peer, m.Name, required)
	if err != nil {
		return result, err
	}
	if m.ToPeer != nil {
		m.ToPeer(s, peer, &params)
	}
	var sent any = params
	if m.Audited {
		raw, err := json.Marshal(params)
		if err != nil {
			return result, err
		}
		sent = withOrigin(raw, s.callerOf(ctx, nil).forwarded())
	}
	err = client.Call(ctx, m.Name, sent, &result)
	if m.FromPeer != nil {
		m.FromPeer(peer, &result)
	}
	return result, err
}

// withOrigin is params with "from" naming from, the agent of this host
// behind the call as a peer sees it, so the peer's audit log, envelope and
// initiator name who did what it carries out. Any "from" the call itself
// carried is dropped: only the connection says who called. Daemons ignore
// params they do not know.
func withOrigin(params json.RawMessage, from *api.Sender) json.RawMessage {
	var fields map[string]json.RawMessage
	if json.Unmarshal(params, &fields) != nil || fields == nil {
		return params
	}
	delete(fields, "from")
	if from != nil {
		named, err := json.Marshal(from)
		if err != nil {
			return params
		}
		fields["from"] = named
	}
	sent, err := json.Marshal(fields)
	if err != nil {
		return params
	}
	return sent
}

// peer is the connection to peer's daemon, refused unless it serves method
// at protocol required or later.
func (s *Server) peer(peer host.Name, method string, required api.Protocol) (relay.Caller, error) {
	connection, err := s.peers.Peer(peer)
	if err != nil {
		return nil, err
	}
	if err := takes(peer, connection, method, required); err != nil {
		return nil, err
	}
	return connection.Client, nil
}

// takes refuses a call a peer's muxsy is too old for: one it does not
// advertise, or params of a later protocol.
func takes(peer host.Name, connection relay.Connection, method string, required api.Protocol) error {
	if slices.Contains(connection.Caps, method) && !connection.Protocol.Before(required) {
		return nil
	}
	return &api.Error{Code: api.CodeUnsupported, Message: fmt.Sprintf(
		"%s runs muxsy protocol %s, which cannot take this %s; upgrade muxsy there", peer, connection.Protocol, method)}
}

// resolve is the peer a host name means, or empty for this host: no name,
// "local" or its own. A name this daemon does not link to is refused.
func (s *Server) resolve(name host.Name) (host.Name, error) {
	switch {
	case name == "" || name == host.Local || name == s.deps.Self:
		return "", nil
	case s.relayed(name):
		return name, nil
	}
	return "", &api.Error{Code: api.CodeUnknownHost, Message: fmt.Sprintf("%s is not in the hosts list", name)}
}

// onHost targets the host a params field names, which it clears: the host
// itself reads an empty one as its own.
func onHost[P any](field func(*P) *string) func(*Server, *P) (host.Name, error) {
	return func(s *Server, params *P) (host.Name, error) {
		name := field(params)
		peer, err := s.resolve(host.Name(*name))
		if err == nil && peer != "" {
			*name = ""
		}
		return peer, err
	}
}

// sendFromPeer names a peer's send as this host reaches it.
func sendFromPeer(peer host.Name, r *api.Send) {
	r.ID, r.Agent, r.Reason = qualify(peer, r.ID), qualify(peer, r.Agent), snapshot.Printable(r.Reason)
	r.Message, r.Via = delivery.Printable(r.Message), snapshot.Printable(r.Via)
}

// atAddress targets the host an address such as "supermicro/a3" belongs to,
// and leaves the address as that host reads it. Text before a "/" names a
// host only when it is a linked peer, so local names holding a "/" stay
// local.
func atAddress[P any](field func(*P) *string) func(*Server, *P) (host.Name, error) {
	return func(s *Server, params *P) (host.Name, error) {
		address := field(params)
		peer, local := s.split(*address)
		*address = local
		return peer, nil
	}
}

// split is the peer an address belongs to, empty for this host, and the
// address as that host reads it.
func (s *Server) split(address string) (host.Name, string) {
	if prefix, rest, ok := strings.Cut(address, "/"); ok && s.relayed(host.Name(prefix)) {
		return host.Name(prefix), rest
	}
	return "", address
}

// qualify names an id of peer's as seen from here.
func qualify(peer host.Name, id string) string {
	if id == "" {
		return ""
	}
	return string(peer) + "/" + id
}

// done answers a call whose only outcome is an error.
func done[P any](handle func(s *Server, ctx context.Context, params P) error) func(*Server, context.Context, P) (struct{}, error) {
	return func(s *Server, ctx context.Context, params P) (struct{}, error) {
		return struct{}{}, handle(s, ctx, params)
	}
}
