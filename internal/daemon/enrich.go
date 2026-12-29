package daemon

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/napisani/muxsy/internal/vcs"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/enrich"
	"github.com/napisani/muxsy/internal/host"
	"github.com/napisani/muxsy/internal/metadata"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/snapshot"
)

// Refreshes share this daemon's credentials with the forge even for remote sessions.
// Keep one lookup in flight and space out starts even on fast cache misses.
const metadataInterval = 250 * time.Millisecond

func (s *Server) refreshMetadata(ctx context.Context, _ struct{}) (api.MetadataRefresh, error) {
	var pass api.MetadataRefresh
	if !s.refreshingMetadata.TryLock() {
		return api.MetadataRefresh{AlreadyRunning: true}, nil
	}
	defer s.refreshingMetadata.Unlock()
	list, err := s.listSessions()
	if err != nil {
		return pass, err
	}
	for i, row := range list.Visible() {
		if i > 0 {
			select {
			case <-ctx.Done():
				return pass, ctx.Err()
			case <-time.After(metadataInterval):
			}
		}
		if err := ctx.Err(); err != nil {
			return pass, err
		}
		lookup, cancel := context.WithTimeout(ctx, time.Minute)
		result, err := s.enrichSession(lookup, api.SessionEnrichParams{Host: row.Host, ShortID: row.ShortID, Name: row.Name, Force: true})
		cancel()
		entry := api.RefreshedSession{Ref: row.Ref(), ShortID: row.ShortID, Result: result}
		if err != nil {
			entry.Error = err.Error()
		}
		if err != nil || lookupFailed(result.Lookups) {
			pass.Failed++
		}
		pass.Sessions = append(pass.Sessions, entry)
	}
	return pass, nil
}

func lookupFailed(lookups []api.Lookup) bool {
	for _, l := range lookups {
		if l.Error != "" || l.State == api.LookupFailed {
			return true
		}
	}
	return false
}

// enrichSession runs every lookup for one Session. The forge is asked from
// here, so a host that cannot reach it still shows its reviews; the checkout
// is read on the Session's own host, which keeps the answers.
func (s *Server) enrichSession(ctx context.Context, params api.SessionEnrichParams) (api.SessionEnrichResult, error) {
	if s.deps.Enrichers == nil {
		return api.SessionEnrichResult{}, &api.Error{Code: api.CodeUnsupported, Message: "this daemon looks nothing up"}
	}
	peer := host.Name(params.Host)
	row := snapshot.Session{Host: peer, ShortID: params.ShortID, ID: params.ShortID, Name: params.Name}
	var sessionHost metadata.SessionHost
	if s.relayed(peer) {
		sessionHost = &peerSession{ctx: ctx, server: s, peer: peer, short: params.ShortID, name: params.Name}
		row.Metadata = s.relayedMetadata(params.Host, params.ShortID)
	} else {
		session, err := s.own(params.ShortID, params.Name)
		if err != nil {
			return api.SessionEnrichResult{}, err
		}
		sessionHost = ownSession{server: s, session: session}
		row.Metadata = session.Metadata
	}
	row, results := enrich.Lookup(ctx, row, sessionHost, params.Force, s.deps.Enrichers)
	if !s.relayed(peer) {
		s.work.ask(row.ShortID, false)
	}
	return wireEnrichResult(row, results), nil
}

// relayedMetadata is what another host's row for its session short already
// shows, which the lookups' answers then update.
func (s *Server) relayedMetadata(peer, short string) metadata.Result {
	for _, session := range s.peers.Merge(api.SessionList{}).All {
		if session.Host == peer && session.ShortID == short {
			return metadataOf(session.Metadata)
		}
	}
	return metadata.Result{}
}

// own finds this host's Session with short id, or multiplexer id, refusing
// one renamed since the caller showed it; an empty name checks nothing.
func (s *Server) own(short, name string) (snapshot.Session, error) {
	current, err := s.deps.Snapshots.Load()
	if err != nil {
		return snapshot.Session{}, err
	}
	for _, session := range current.All {
		if session.ShortID != short && session.ID != short {
			continue
		}
		if name != "" && session.Name != name && snapshot.Printable(session.Name) != name {
			return snapshot.Session{}, &api.Error{Code: api.CodeRenamed, Message: fmt.Sprintf("%s is now named %q; refresh first", short, snapshot.Printable(session.Name))}
		}
		return session, nil
	}
	return snapshot.Session{}, fmt.Errorf("%s/%s: %w", s.deps.Self, short, mux.ErrSessionGone)
}

func (s *Server) sessionCheckout(ctx context.Context, params api.SessionCheckoutParams) (api.SessionCheckoutResult, error) {
	session, err := s.own(params.Session, params.Name)
	if err != nil {
		return api.SessionCheckoutResult{}, err
	}
	checkout, found, err := s.deps.CheckoutState(session.ID)
	if err != nil {
		return api.SessionCheckoutResult{}, err
	}
	s.work.ask(session.ShortID, false)
	project, err := s.deps.Sessions.Cached(ctx, session.ShortID, metadata.ProjectKey)
	if err != nil {
		return api.SessionCheckoutResult{}, err
	}
	review, err := s.deps.Sessions.Cached(ctx, session.ShortID, metadata.ReviewKey)
	return api.SessionCheckoutResult{Checkout: wireCheckout(checkout), Found: found, Project: project, Review: review}, err
}

func (s *Server) cacheSession(ctx context.Context, params api.SessionCacheParams) error {
	session, err := s.own(params.Session, params.Name)
	if err != nil {
		return err
	}
	switch params.Key {
	case api.CacheProject, api.CacheReview:
	default:
		return &api.Error{Code: api.CodeInvalidParams, Message: fmt.Sprintf("session.cache keeps %s or %s, not %q", api.CacheProject, api.CacheReview, params.Key)}
	}
	if err := s.deps.Sessions.Cache(ctx, session.ShortID, metadata.Key(params.Key), params.Value); err != nil {
		return err
	}
	if params.Key == api.CacheReview {
		// The review may join another base than the work was compared with.
		s.work.ask(session.ShortID, false)
	}
	return nil
}

// ownSession is one of this host's Sessions, as the lookups reach it.
type ownSession struct {
	server  *Server
	session snapshot.Session
}

// The lookups ask for a value with no context of their own, so each call
// gets one bounded by storeTimeout.
func (h ownSession) SessionValue(_ string, key metadata.Key) (string, error) {
	ctx, cancel := storeContext()
	defer cancel()
	return h.server.deps.Sessions.Cached(ctx, h.session.ShortID, key)
}

func (h ownSession) SetSessionValue(_ string, key metadata.Key, value string) error {
	ctx, cancel := storeContext()
	defer cancel()
	if err := h.server.deps.Sessions.Cache(ctx, h.session.ShortID, key, value); err != nil {
		return err
	}
	h.server.Refresh()
	return nil
}

func (h ownSession) CheckoutState(string) (vcs.State, bool, error) {
	return h.server.deps.CheckoutState(h.session.ID)
}

// peerSession is another host's Session, whose daemon reads its checkout
// and keeps the answers.
type peerSession struct {
	ctx    context.Context
	server *Server
	peer   host.Name
	short  string
	name   string

	once    sync.Once
	found   api.SessionCheckoutResult
	readErr error
}

func (h *peerSession) read() (api.SessionCheckoutResult, error) {
	h.once.Do(func() {
		client, err := h.server.peer(h.peer, api.MethodSessionCheckout, api.Protocol{})
		if err != nil {
			h.readErr = err
			return
		}
		h.readErr = client.Call(h.ctx, api.MethodSessionCheckout, api.SessionCheckoutParams{Session: h.short, Name: h.name}, &h.found)
	})
	return h.found, h.readErr
}

func (h *peerSession) SessionValue(_ string, key metadata.Key) (string, error) {
	found, err := h.read()
	if err != nil {
		return "", err
	}
	if key == metadata.ProjectKey {
		return found.Project, nil
	}
	return found.Review, nil
}

func (h *peerSession) SetSessionValue(_ string, key metadata.Key, value string) error {
	client, err := h.server.peer(h.peer, api.MethodSessionCache, api.Protocol{})
	if err != nil {
		return err
	}
	return client.Call(h.ctx, api.MethodSessionCache, api.SessionCacheParams{Session: h.short, Name: h.name, Key: string(key), Value: value}, nil)
}

func (h *peerSession) CheckoutState(string) (vcs.State, bool, error) {
	found, err := h.read()
	return checkoutOf(found.Checkout), found.Found, err
}
