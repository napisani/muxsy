package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/auth"
)

// trustedListener drops connections from peers outside the networks auth
// trusts before they are read.
type trustedListener struct {
	net.Listener
	logger *slog.Logger
}

func (l trustedListener) Accept() (net.Conn, error) {
	for {
		conn, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		peer, err := netip.ParseAddrPort(conn.RemoteAddr().String())
		if err == nil && auth.Trusted(peer.Addr()) {
			return conn, nil
		}
		l.logger.Warn("daemon.peer_refused", "peer", conn.RemoteAddr().String())
		_ = conn.Close()
	}
}

// networkHandler serves the network listener: hello, code exchange and the
// browser client's page to anyone it accepts, everything else only to paired
// hosts and browsers.
func (s *Server) networkHandler() *http.ServeMux {
	routes := http.NewServeMux()
	routes.HandleFunc("GET "+api.HelloPath, s.serveHello)
	routes.HandleFunc("GET "+api.NoisePath, s.noiseHandler())
	routes.HandleFunc("POST "+api.PairPath, s.loopbackPeer(s.servePair))
	routes.HandleFunc("POST "+api.TicketPath, s.loopbackPeer(s.serveTicket))
	routes.HandleFunc("GET "+api.RPCPath, s.loopbackPeer(s.serveNetworkRPC))
	if s.deps.Web != nil && s.admitsPairing(api.PairBrowser) {
		routes.HandleFunc("GET /v1/", http.NotFound)
		routes.Handle("GET /", s.deps.Web)
	}
	return routes
}

// SSH forwards to loopback. Never trust a proxy header or an advertised host.
func (s *Server) loopbackPeer(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		addr, err := netip.ParseAddrPort(r.RemoteAddr)
		if err != nil || !addr.Addr().Unmap().IsLoopback() || !s.admitsPairing(api.PairPeer) {
			http.Error(w, auth.ErrDenied.Error(), http.StatusUnauthorized)
			return
		}
		next(w, r)
	}
}

func (s *Server) serveHello(w http.ResponseWriter, r *http.Request) {
	if !s.compatible(w, r, false) {
		return
	}
	w.Header().Set("Content-Type", "application/json")
	s.mu.Lock()
	hello := s.hello
	hello.PluginTools = s.pluginToolsVersion()
	s.mu.Unlock()
	enabled := s.feedbackEnabled()
	hello.DevFeedback = enabled && s.admitsPairing(api.PairBrowser)
	hello.Capabilities = s.feedbackCapabilities(enabled)
	_ = json.NewEncoder(w).Encode(hello)
}

// maxAuthBody bounds what the unauthenticated endpoints read.
const maxAuthBody = 4 << 10

// authReadTimeout bounds reading a request on the open endpoints, so a peer
// that stalls its body cannot hold a connection.
const authReadTimeout = 5 * time.Second

func (s *Server) servePair(w http.ResponseWriter, r *http.Request) {
	_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(authReadTimeout))
	if !s.compatible(w, r, true) {
		return
	}
	var exchange api.PairExchange
	if err := json.NewDecoder(io.LimitReader(r.Body, maxAuthBody)).Decode(&exchange); err != nil {
		http.Error(w, "malformed pairing request", http.StatusBadRequest)
		return
	}
	token, id, err := s.deps.Pairings.ExchangePeer(r.Context(), exchange.Code)
	if errors.Is(err, auth.ErrDenied) {
		s.deps.Logger.Warn("daemon.pair_refused", "peer", r.RemoteAddr)
		http.Error(w, err.Error(), http.StatusUnauthorized)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.deps.Logger.Info("daemon.paired", "pairing", id, "peer", r.RemoteAddr)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(api.PairToken{ID: id, Token: token})
}

func (s *Server) serveTicket(w http.ResponseWriter, r *http.Request) {
	_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(authReadTimeout))
	if !s.compatible(w, r, true) {
		return
	}
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		http.Error(w, auth.ErrDenied.Error(), http.StatusUnauthorized)
		return
	}
	ticket, status := s.issueTicket(r.Context(), token, api.PairPeer)
	if status != http.StatusOK {
		http.Error(w, http.StatusText(status), status)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(api.Ticket{Ticket: ticket})
}

func (s *Server) admissionStatus(pairing auth.Pairing, required api.PairingKind, err error) int {
	if err != nil && !errors.Is(err, auth.ErrDenied) {
		return http.StatusInternalServerError
	}
	if err != nil || !s.admitsPairing(pairing.Kind) || (required != "" && pairing.Kind != required) {
		return http.StatusUnauthorized
	}
	return http.StatusOK
}

func (s *Server) issueTicket(ctx context.Context, token string, required api.PairingKind) (string, int) {
	pairing, err := s.deps.Pairings.Verify(ctx, token)
	if status := s.admissionStatus(pairing, required, err); status != http.StatusOK {
		return "", status
	}
	ticket, err := s.deps.Pairings.NewTicket(pairing.ID)
	if err != nil {
		return "", http.StatusInternalServerError
	}
	return ticket, http.StatusOK
}

func (s *Server) serveNetworkRPC(w http.ResponseWriter, r *http.Request) {
	s.withTicket(r.Context(), r.URL.Query().Get("ticket"), api.PairPeer, func(ctx context.Context, _ string) {
		s.serveRPC(w, r.WithContext(ctx))
	}, func(status int) { http.Error(w, http.StatusText(status), status) })
}

func (s *Server) withTicket(ctx context.Context, ticket string, required api.PairingKind, run func(context.Context, string), fail func(int)) {
	verified, err := s.deps.Pairings.SpendTicket(ctx, ticket)
	if status := s.admissionStatus(verified, required, err); status != http.StatusOK {
		fail(status)
		return
	}
	pairing := verified.ID
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	key, ok, err := s.connections.track(pairing, cancel, func(id string) (bool, error) { return s.deps.Pairings.Paired(ctx, id) })
	if err != nil {
		fail(http.StatusInternalServerError)
		return
	}
	if !ok {
		fail(http.StatusUnauthorized)
		return
	}
	defer s.connections.untrack(pairing, key)
	ctx = context.WithValue(ctx, pairingKey{}, pairing)
	ctx = context.WithValue(ctx, pairingKindKey{}, verified.Kind)
	run(context.WithValue(ctx, connectionKey{}, key), pairing)
}

// pairingKey finds, in a network call's context, the pairing it came on.
type pairingKey struct{}
type pairingKindKey struct{}

// pairedHost is the label of the pairing a network call came on, such as
// the other host's name, or empty for a call on the unix socket.
func (s *Server) pairedHost(ctx context.Context) string {
	id, ok := ctx.Value(pairingKey{}).(string)
	if !ok || s.deps.Pairings == nil {
		return id
	}
	pairings, err := s.deps.Pairings.List(ctx)
	if err != nil {
		s.deps.Logger.Warn("daemon.pairings", "err", err.Error())
		return id
	}
	for _, pairing := range pairings {
		if pairing.ID == id {
			return pairing.Label
		}
	}
	return id
}

// connectionKey finds, in a call's context, the network connection it came
// on; calls on the unix socket have none.
type connectionKey struct{}

// connections are the open network connections of each pairing. Opening one
// and revoking its pairing take turns, so none opens after a revocation.
type connections struct {
	mu   sync.Mutex
	next int
	open map[string]map[int]context.CancelFunc
}

// track records an open connection of pairing, unless paired says the
// pairing is gone, and returns its key.
func (c *connections) track(pairing string, cancel context.CancelFunc, paired func(string) (bool, error)) (int, bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if stands, err := paired(pairing); err != nil || !stands {
		return 0, false, err
	}
	if c.open == nil {
		c.open = make(map[string]map[int]context.CancelFunc)
	}
	if c.open[pairing] == nil {
		c.open[pairing] = make(map[int]context.CancelFunc)
	}
	c.next++
	c.open[pairing][c.next] = cancel
	return c.next, true, nil
}

func (c *connections) untrack(pairing string, key int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.open[pairing], key)
}

// revoke runs revoke and closes the connections of the pairing it removed,
// all but keep, which the caller closes once it has answered on it.
func (c *connections) revoke(revoke func() (string, error), keep int) (string, context.CancelFunc, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	id, err := revoke()
	if err != nil {
		return "", nil, err
	}
	kept := c.open[id][keep]
	for key, cancel := range c.open[id] {
		if key != keep {
			cancel()
		}
	}
	delete(c.open, id)
	return id, kept, nil
}

func (s *Server) admitsPairing(kind api.PairingKind) bool {
	policy := s.deps.Capabilities
	switch kind {
	case api.PairBrowser:
		return policy == nil || policy.Web
	case api.PairPeer:
		return policy == nil || policy.FederationAccept
	}
	return false
}

func (s *Server) createPairing(ctx context.Context, params api.PairCreateParams) (api.PairCode, error) {
	if ctx.Value(pairingKey{}) != nil {
		return api.PairCode{}, &api.Error{Code: api.CodeForbidden, Message: "mint pairing codes from the local socket"}
	}
	if params.Kind != api.PairBrowser && params.Kind != api.PairPeer {
		return api.PairCode{}, &api.Error{Code: api.CodeInvalidParams, Message: "pairing kind must be browser or peer"}
	}
	if !s.admitsPairing(params.Kind) {
		return api.PairCode{}, api.Disabled(string(params.Kind) + " pairing")
	}
	if s.deps.Pairings == nil {
		return api.PairCode{}, &api.Error{Code: api.CodeUnsupported, Message: "this daemon takes no pairings"}
	}
	code, expires, err := s.deps.Pairings.NewCode(params.Label, params.Kind)
	if err != nil {
		return api.PairCode{}, &api.Error{Code: api.CodeInvalidParams, Message: err.Error()}
	}
	return api.PairCode{Code: code, Expires: expires}, nil
}

func (s *Server) listPairings(ctx context.Context, _ struct{}) ([]api.Pairing, error) {
	if s.deps.Pairings == nil {
		return nil, &api.Error{Code: api.CodeUnsupported, Message: "this daemon takes no pairings"}
	}
	pairings, err := s.deps.Pairings.List(ctx)
	if err != nil {
		return nil, err
	}
	return wirePairings(pairings), nil
}

// revokePairing removes a pairing and closes its connections at once: a
// revoked host must lose access now, not when it next reconnects. A host
// revoking its own pairing gets the answer before its connection closes.
//
// CONTRACT: Server.call's answer, which encoding/json encodes.
func (s *Server) revokePairing(ctx context.Context, params json.RawMessage) (any, func(bool), error) {
	var revoke api.PairRevokeParams
	if err := decodeParams(params, &revoke); err != nil {
		return nil, nil, err
	}
	caller, _ := ctx.Value(connectionKey{}).(int)
	id, closeCaller, err := s.connections.revoke(func() (string, error) { return s.deps.Pairings.Revoke(ctx, revoke.Pairing) }, caller)
	if err != nil {
		return nil, nil, &api.Error{Code: api.CodeInvalidParams, Message: err.Error()}
	}
	s.deps.Logger.Info("daemon.pairing_revoked", "pairing", id)
	var then func(bool)
	if closeCaller != nil {
		then = func(bool) { closeCaller() }
	}
	return api.Pairing{ID: id}, then, nil
}
