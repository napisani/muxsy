package daemon

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"sync"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/store"
)

// LandingName is the session a viewer shows when muxsy has nowhere else to
// put it: before a session it shows is killed, or after one dies.
const LandingName = OwnPrefix + "landing"

// landingCommand keeps the landing session open with a note on screen.
var landingCommand = []string{"sh", "-c", `printf '\n  muxsy: the session shown here has ended.\n  Pick another one with the picker.\n'; exec tail -f /dev/null`}

// viewerGrace is how long a viewer may go without a client, as while its
// attach is reconnecting, before it is forgotten.
const viewerGrace = 2 * time.Minute

var validViewerID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

// Viewers are other hosts' windows onto this host's sessions: multiplexer
// clients attached over ssh, which this daemon moves between its sessions.
type Viewers struct {
	backend mux.Backend
	store   store.Viewers
	logger  *slog.Logger
	now     func() time.Time

	// mu keeps two callers from both making the landing session, and orders
	// moves with the reconciliation that reads where viewers are.
	mu sync.Mutex
}

func NewViewers(backend mux.Backend, stored store.Viewers, logger *slog.Logger) *Viewers {
	return &Viewers{backend: backend, store: stored, logger: logger, now: time.Now}
}

// Register records the process pid as the client of viewer id, and returns
// the session it attaches to: the one it last showed while that exists,
// else the landing session.
func (v *Viewers) Register(ctx context.Context, params api.ClientRegisterParams) (api.ClientRegisterResult, error) {
	if !validViewerID.MatchString(params.ID) || params.PID <= 0 {
		return api.ClientRegisterResult{}, &api.Error{Code: api.CodeInvalidParams, Message: "a viewer id and pid are required"}
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	live, err := v.sessions(ctx)
	if err != nil {
		return api.ClientRegisterResult{}, err
	}
	known, _, err := v.store.Get(ctx, params.ID)
	if err != nil {
		return api.ClientRegisterResult{}, err
	}
	target := known.Session
	if !live[target] {
		if target, err = v.landing(ctx); err != nil {
			return api.ClientRegisterResult{}, err
		}
	}
	err = v.store.Put(ctx, params.ID, store.Viewer{PID: params.PID, Session: target, Registered: v.now()})
	return api.ClientRegisterResult{Session: string(target)}, err
}

// Switch shows target in viewer id. A viewer whose client has not attached
// yet is reported with api.CodeNotAttached, for the caller to retry.
func (v *Viewers) Switch(ctx context.Context, id string, target mux.SessionID) error {
	switcher, err := mux.SwitcherOf(v.backend)
	if err != nil {
		return err
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	client, err := v.client(ctx, switcher, id)
	if err != nil {
		return err
	}
	// A viewer whose session is killed outside muxsy then stays attached, on
	// a session reconcile moves it from.
	if keeper, ok := mux.KeeperOf(v.backend); ok {
		if err := keeper.KeepAttached(ctx, target); err != nil {
			return err
		}
	}
	if err := switcher.SwitchClient(ctx, client.ID, target); err != nil {
		return err
	}
	return v.store.Update(ctx, id, func(viewer *store.Viewer) { viewer.Session = target })
}

// client finds viewer id's attached client.
func (v *Viewers) client(ctx context.Context, switcher mux.ClientSwitcher, id string) (mux.Client, error) {
	viewer, ok, err := v.store.Get(ctx, id)
	if err != nil {
		return mux.Client{}, err
	}
	if !ok {
		return mux.Client{}, &api.Error{Code: api.CodeNotAttached, Message: fmt.Sprintf("viewer %s has not attached", id)}
	}
	clients, err := switcher.Clients(ctx)
	if err != nil {
		return mux.Client{}, err
	}
	for _, client := range clients {
		if client.PID == viewer.PID {
			return client, nil
		}
	}
	return mux.Client{}, &api.Error{Code: api.CodeNotAttached, Message: fmt.Sprintf("viewer %s is not attached", id)}
}

// Park moves every viewer showing session to the landing session, so killing
// session leaves them attached and on a known screen.
func (v *Viewers) Park(ctx context.Context, session mux.SessionID) error {
	switcher, err := mux.SwitcherOf(v.backend)
	if err != nil {
		return err
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	viewers, err := v.store.All(ctx)
	if err != nil {
		return err
	}
	if len(viewers) == 0 {
		return nil
	}
	clients, err := switcher.Clients(ctx)
	if err != nil {
		return err
	}
	var landing mux.SessionID
	for id, viewer := range viewers {
		for _, client := range clients {
			if client.PID != viewer.PID || client.Session != session {
				continue
			}
			if landing == "" {
				if landing, err = v.landing(ctx); err != nil {
					return err
				}
			}
			if err := v.move(ctx, switcher, id, client, landing); err != nil {
				return err
			}
		}
	}
	return nil
}

// Reconcile follows viewers' clients: one moved within the multiplexer is
// remembered where it went, and one whose session died is parked on the
// landing session, since a multiplexer may move it to any other. Viewers long
// without a client are forgotten.
func (v *Viewers) Reconcile(ctx context.Context) {
	v.mu.Lock()
	defer v.mu.Unlock()
	viewers, err := v.store.All(ctx)
	if err != nil {
		v.logger.Warn("viewers.reconcile", "err", err.Error())
		return
	}
	if len(viewers) == 0 {
		return
	}
	switcher, err := mux.SwitcherOf(v.backend)
	if err != nil {
		return
	}
	clients, err := switcher.Clients(ctx)
	if err != nil {
		v.logger.Warn("viewers.reconcile", "err", err.Error())
		return
	}
	live, err := v.sessions(ctx)
	if err != nil {
		v.logger.Warn("viewers.reconcile", "err", err.Error())
		return
	}
	pids := make(map[int]mux.Client, len(clients))
	for _, client := range clients {
		pids[client.PID] = client
	}
	for id, viewer := range viewers {
		client, attached := pids[viewer.PID]
		switch {
		case !attached:
			v.missing(ctx, id, viewer)
		case client.Session == viewer.Session:
			if !viewer.Missing.IsZero() {
				v.remember(ctx, id, viewer.Session)
			}
		case live[viewer.Session]:
			v.remember(ctx, id, client.Session)
		default:
			landing, err := v.landing(ctx)
			if err == nil {
				err = v.move(ctx, switcher, id, client, landing)
			}
			if err != nil {
				v.logger.Warn("viewers.park", "viewer", id, "err", err.Error())
			}
		}
	}
}

func (v *Viewers) move(ctx context.Context, switcher mux.ClientSwitcher, id string, client mux.Client, to mux.SessionID) error {
	if err := switcher.SwitchClient(ctx, client.ID, to); err != nil {
		return err
	}
	v.remember(ctx, id, to)
	return nil
}

// missing notes that viewer id has no client, and forgets it once that has
// lasted viewerGrace. The caller holds mu, which every change to a viewer
// does, so what it read of the viewer still stands.
func (v *Viewers) missing(ctx context.Context, id string, viewer store.Viewer) {
	if !viewer.Missing.IsZero() && v.now().Sub(viewer.Missing) <= viewerGrace {
		return
	}
	var err error
	if viewer.Missing.IsZero() {
		err = v.store.Update(ctx, id, func(viewer *store.Viewer) { viewer.Missing = v.now() })
	} else {
		err = v.store.Delete(ctx, id)
	}
	if err != nil {
		v.logger.Warn("viewers.save", "viewer", id, "err", err.Error())
	}
}

// remember records where viewer id's client is, which it is again.
func (v *Viewers) remember(ctx context.Context, id string, session mux.SessionID) {
	err := v.store.Update(ctx, id, func(viewer *store.Viewer) { viewer.Session, viewer.Missing = session, time.Time{} })
	if err != nil {
		v.logger.Warn("viewers.save", "viewer", id, "err", err.Error())
	}
}

// sessions is every session the multiplexer has, the daemon's own included.
func (v *Viewers) sessions(ctx context.Context) (map[mux.SessionID]bool, error) {
	read, err := v.backend.Snapshot(ctx)
	if err != nil {
		return nil, err
	}
	live := make(map[mux.SessionID]bool, len(read.Sessions))
	for _, session := range read.Sessions {
		live[session.ID] = true
	}
	return live, nil
}

// landing is the landing session's id, made when it does not exist.
func (v *Viewers) landing(ctx context.Context) (mux.SessionID, error) {
	read, err := v.backend.Snapshot(ctx)
	if err != nil {
		return "", err
	}
	for _, session := range read.Sessions {
		if session.Name == LandingName {
			return session.ID, nil
		}
	}
	sessions, err := mux.SessionsOf(v.backend)
	if err != nil {
		return "", err
	}
	id, _, err := sessions.CreateSession(ctx, mux.SessionSpec{Name: LandingName, Command: landingCommand})
	if err != nil {
		return "", fmt.Errorf("create the landing session: %w", err)
	}
	return id, nil
}
