package daemon

import (
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/host"
	"github.com/napisani/muxsy/internal/mux"
)

// windowPrefix starts the name of a host window: "_muxsy_to_<host>_<client>".
const windowPrefix = OwnPrefix + "to_"

// Windows are this host's windows onto other hosts' sessions: one hidden
// session per other host and local client, attached to that host's
// multiplexer. Switching between one host's sessions moves that
// multiplexer's client, which keeps one connection per host.
type Windows struct {
	backend mux.Backend
	self    host.Name
	attach  func(peer host.Name, destination, id string) ([]string, error)

	mu sync.Mutex
}

func NewWindows(backend mux.Backend, self host.Name, attach func(peer host.Name, destination, id string) ([]string, error)) *Windows {
	return &Windows{backend: backend, self: self, attach: attach}
}

// clientKey is client's name as part of a session name and a viewer id.
func clientKey(client mux.ClientID) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' {
			return r
		}
		return '-'
	}, path.Base(string(client)))
}

// Open returns client's window onto peer and the viewer id its attach
// registers there, making the window when there is none.
func (w *Windows) Open(ctx context.Context, peer host.Name, destination string, client mux.ClientID) (mux.SessionID, string, error) {
	sessions, err := mux.SessionsOf(w.backend)
	if err != nil {
		return "", "", err
	}
	windows, err := mux.HostWindowsOf(w.backend)
	if err != nil {
		return "", "", err
	}
	key := clientKey(client)
	id := string(w.self) + "." + key
	name := windowPrefix + string(peer) + "_" + key
	w.mu.Lock()
	defer w.mu.Unlock()
	read, err := w.backend.Snapshot(ctx)
	if err != nil {
		return "", "", err
	}
	for _, session := range read.Sessions {
		if session.Name != name {
			continue
		}
		savedRoute, err := windows.HostWindowDestination(ctx, session.ID)
		if err != nil {
			return "", "", err
		}
		if !hasDeadPane(session) && savedRoute == destination {
			return session.ID, id, nil
		}
		if err := sessions.KillSession(ctx, session.ID); err != nil {
			return "", "", err
		}
	}
	command, err := w.attach(peer, destination, id)
	if err != nil {
		return "", "", err
	}
	window, err := windows.OpenHostWindow(ctx, name, destination, command)
	if err != nil {
		return "", "", fmt.Errorf("open a window onto %s: %w", peer, err)
	}
	return window, id, nil
}

// Prune closes the windows of clients that left and of hosts no longer
// linked; a multiplexer that draws no windows onto other hosts has none.
func (w *Windows) Prune(ctx context.Context, linked func(host.Name) bool) error {
	if _, err := mux.HostWindowsOf(w.backend); err != nil {
		return nil
	}
	switcher, err := mux.SwitcherOf(w.backend)
	if err != nil {
		return err
	}
	sessions, err := mux.SessionsOf(w.backend)
	if err != nil {
		return err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	read, err := w.backend.Snapshot(ctx)
	if err != nil {
		return err
	}
	clients, err := switcher.Clients(ctx)
	if err != nil {
		return err
	}
	attached := make(map[string]bool, len(clients))
	for _, client := range clients {
		attached[clientKey(client.ID)] = true
	}
	var errs []error
	for _, session := range read.Sessions {
		rest, ok := strings.CutPrefix(session.Name, windowPrefix)
		if !ok {
			continue
		}
		// Host names have no underscore, so the first one ends the host.
		peer, key, _ := strings.Cut(rest, "_")
		if linked(host.Name(peer)) && attached[key] {
			continue
		}
		errs = append(errs, sessions.KillSession(ctx, session.ID))
	}
	return errors.Join(errs...)
}

// switchRemote shows another host's Session in the caller's window onto
// that host, then switches the caller there. That host's daemon moves its
// own client, so the window shows the Session before the caller does.
func (s *Server) switchRemote(ctx context.Context, params api.SessionSwitchParams) error {
	peer := host.Name(params.Host)
	connection, err := s.peers.Peer(peer)
	if err != nil {
		return err
	}
	ours := s.deps.Backend.Instance().Multiplexer()
	if connection.Multiplexer != ours {
		return &api.Error{Code: api.CodeUnsupported, Message: fmt.Sprintf(
			"%s runs %s and this host runs %s; another host's sessions open only from a host of the same multiplexer", params.Host, connection.Multiplexer, ours)}
	}
	if peers, err := mux.PeerSessionsOf(s.deps.Backend); err == nil {
		return s.showPeerSession(ctx, peers, params)
	}
	if s.deps.Windows == nil {
		return &api.Error{Code: api.CodeUnsupported, Message: "this daemon opens no windows onto other hosts"}
	}
	var required api.Protocol
	if params.Window != "" {
		required = api.Protocol{Major: 3, Minor: 4}
	}
	if err := takes(peer, connection, api.MethodClientSwitch, required); err != nil {
		return err
	}
	switcher, err := mux.SwitcherOf(s.deps.Backend)
	if err != nil {
		return err
	}
	client, err := s.client(ctx, switcher, params.Caller)
	if err != nil {
		return err
	}
	window, id, err := s.deps.Windows.Open(ctx, peer, connection.Destination, client)
	if err != nil {
		return err
	}
	// A session made a moment ago has no short id yet; its multiplexer id
	// names it on its host.
	address := params.ShortID
	if address == "" {
		address = params.Session
	}
	switchParams := api.ClientSwitchParams{ID: id, Session: address, Name: params.Name, Window: params.Window}
	for {
		err = connection.Client.Call(ctx, api.MethodClientSwitch, switchParams, nil)
		var rpcErr *api.Error
		if !errors.As(err, &rpcErr) || rpcErr.Code != api.CodeNotAttached {
			break
		}
		// A new window's attach is still connecting over ssh.
		select {
		case <-ctx.Done():
			return fmt.Errorf("the window onto %s did not attach: %w", params.Host, err)
		case <-time.After(100 * time.Millisecond):
		}
	}
	if err != nil {
		return err
	}
	return switcher.SwitchClient(ctx, client, window)
}

// clientSwitch shows one of this host's Sessions in a viewer.
func (s *Server) clientSwitch(ctx context.Context, params api.ClientSwitchParams) error {
	if s.deps.Viewers == nil {
		return &api.Error{Code: api.CodeUnsupported, Message: "this daemon has no viewers"}
	}
	session, err := s.own(params.Session, params.Name)
	if err != nil {
		return err
	}
	if err := s.selectWindow(ctx, session.ID, params.Window); err != nil {
		return err
	}
	if err := s.deps.Viewers.Switch(ctx, params.ID, mux.SessionID(session.ID)); err != nil {
		return err
	}
	if err := s.deps.Sessions.clearAlert(ctx, mux.SessionID(session.ID)); err != nil {
		s.deps.Logger.Warn("daemon.clear_alert", "session", session.ID, "err", err.Error())
	}
	return nil
}

func (s *Server) registerClient(ctx context.Context, params api.ClientRegisterParams) (api.ClientRegisterResult, error) {
	if s.deps.Viewers == nil {
		return api.ClientRegisterResult{}, &api.Error{Code: api.CodeUnsupported, Message: "this daemon has no viewers"}
	}
	return s.deps.Viewers.Register(ctx, params)
}

// hasDeadPane reports whether a pane of the session has exited, which a host
// window's pane does when its connection ends.
func hasDeadPane(session mux.Session) bool {
	for _, window := range session.Windows {
		if slices.ContainsFunc(window.Panes, func(pane mux.Pane) bool { return pane.Dead }) {
			return true
		}
	}
	return false
}

// showPeerSession shows another host's Session in the caller's client, which
// reaches that host's multiplexer itself. Its ids are never reused, so the
// Session is the one picked or none.
func (s *Server) showPeerSession(ctx context.Context, peers mux.PeerSessions, params api.SessionSwitchParams) error {
	if params.Session == "" {
		return &api.Error{Code: api.CodeInvalidParams, Message: "a session is required"}
	}
	switcher, err := mux.SwitcherOf(s.deps.Backend)
	if err != nil {
		return err
	}
	client, err := s.client(ctx, switcher, params.Caller)
	if err != nil {
		return err
	}
	return peers.ShowPeerSession(ctx, client, mux.SessionID(params.Session), mux.WindowID(params.Window))
}
