// Package lifecycle owns the operations that act on this host's Sessions, runs
// the user's hooks around them, and reports what happened. Creation makes a
// Session between its session.creating and session.created hooks. Removal is
// the tracked operation that refuses a blocked Session, hands the invoking
// client away, runs the session.removing hooks, parks other hosts' viewers,
// kills the Session, releases the Worktrees it leaves unused, runs the
// session.removed hooks and verifies the result.
package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"sync"

	"github.com/napisani/muxsy/internal/hook"
	"github.com/napisani/muxsy/internal/host"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/snapshot"
)

// Blocks are the reasons Sessions' owners gave to refuse their removal.
type Blocks interface {
	// RemovalBlocked is the Session's reason, empty when it may go.
	RemovalBlocked(ctx context.Context, id mux.SessionID) (string, error)
}

// Viewers are the windows other hosts keep onto this host's Sessions.
type Viewers interface {
	// Park moves the Session's viewers away before it is killed.
	Park(ctx context.Context, id mux.SessionID) error
}

// Worktrees are what a killed Session may leave unused.
type Worktrees interface {
	// Released lets go of the Worktrees no Session uses any more, returning
	// notes on what it did; it may take minutes.
	Released(ctx context.Context, gone mux.SessionID) []string
}

type SnapshotLoader interface {
	Load() (snapshot.Snapshot, error)
}

// Removed is one finished Removal: the Snapshot after it, the hooks'
// warnings, and why it failed, if it did.
type Removed struct {
	Ref       host.Ref          `json:"ref"`
	Current   snapshot.Snapshot `json:"current"`
	Refreshed bool              `json:"refreshed"`
	Warnings  []string          `json:"warnings,omitempty"`
	Failure   string            `json:"failure,omitempty"`
}

// Deps are what a Manager acts through. Blocks, Viewers and Worktrees are
// optional: nil has none.
type Deps struct {
	// Multiplexer is this host's; a Removal needs its Sessions and
	// SwitchClient groups.
	Multiplexer mux.Backend
	Snapshots   SnapshotLoader
	Hooks       hook.Runner
	Logger      *slog.Logger
	Blocks      Blocks
	Viewers     Viewers
	Worktrees   Worktrees
	// Names hands out free Session names; one of its own when nil, which
	// coordinates only this Manager's creates.
	Names *Names
	// Home is where a client goes when no other Session can take it; the
	// user's home directory by default.
	Home func() string
}

// Manager creates and removes this host's Sessions; other hosts' calls are
// forwarded to their own daemon's Manager. It owns handoff, cleanup,
// verification and refresh for concurrent Removals.
type Manager struct {
	client    mux.Backend
	homeDir   func() string
	loader    SnapshotLoader
	logger    *slog.Logger
	hooks     hook.Runner
	blocks    Blocks
	viewers   Viewers
	worktrees Worktrees

	names *Names
	// lifecycleMu protects client handoffs and the set of targets already being
	// removed. Hooks deliberately run outside the lock: they can take minutes.
	lifecycleMu sync.Mutex
	removing    map[host.Ref]struct{}
}

func NewManager(deps Deps) *Manager {
	home := deps.Home
	if home == nil {
		home = func() string {
			dir, _ := os.UserHomeDir()
			return dir
		}
	}
	names := deps.Names
	if names == nil {
		names = NewNames(deps.Multiplexer)
	}
	return &Manager{
		client: deps.Multiplexer, homeDir: home, names: names, loader: deps.Snapshots, logger: deps.Logger, hooks: deps.Hooks,
		blocks: deps.Blocks, viewers: deps.Viewers, worktrees: deps.Worktrees,
		removing: make(map[host.Ref]struct{}),
	}
}

// Remove removes target, moving client away first when it shows target; the
// empty client is the one the caller runs in. candidates are where to move it,
// in order of preference.
func (manager *Manager) Remove(target snapshot.Session, candidates []snapshot.Session, client mux.ClientID) Removed {
	ref := target.Ref()
	manager.logger.Info("removal.start", "ref", ref.String())
	warnings, removeErr := manager.remove(target, candidates, client)
	current, refreshErr := manager.loader.Load()
	refreshed := refreshErr == nil
	failure := removeErr
	if refreshErr != nil {
		failure = errors.Join(failure, fmt.Errorf("refresh Session Snapshot: %w", refreshErr))
	} else if refreshed && removeErr == nil && contains(current.All, ref) {
		failure = fmt.Errorf("session still exists after removal")
	}
	manager.logger.Info("removal.finish", "ref", ref.String(), "err", errorText(failure))
	return Removed{Ref: ref, Current: current, Refreshed: refreshed, Warnings: warnings, Failure: errorText(failure)}
}

func contains(sessions []snapshot.Session, ref host.Ref) bool {
	for _, session := range sessions {
		if session.Ref() == ref {
			return true
		}
	}
	return false
}

// remove runs the Removing hooks concurrently with other Removals, but
// serializes only client handoff and final tmux deletion. A hook can cancel
// the Removal; the Session is untouched then.
func (manager *Manager) remove(target snapshot.Session, candidates []snapshot.Session, client mux.ClientID) ([]string, error) {
	return manager.removeGuarded(target, candidates, client, nil)
}

// DismissLast keeps the normal veto, handoff and cleanup around a conditional
// last-pane close. A new pane or process during a hook must survive.
func (manager *Manager) DismissLast(target snapshot.Session, candidates []snapshot.Session, closePane func(context.Context) error) ([]string, error) {
	return manager.removeGuarded(target, candidates, NoClient, closePane)
}

func (manager *Manager) removeGuarded(target snapshot.Session, candidates []snapshot.Session, client mux.ClientID, closePane func(context.Context) error) ([]string, error) {
	ref := target.Ref()
	if ref.Host != host.Local {
		return nil, fmt.Errorf("%s is %s's to remove", ref, ref.Host)
	}
	ctx := context.Background()
	sessions, err := mux.SessionsOf(manager.client)
	if err != nil {
		return nil, err
	}
	id := mux.SessionID(target.ID)
	if _, err := sessions.SessionName(ctx, id); errors.Is(err, mux.ErrSessionGone) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	if err := manager.checkRemovalBlock(ctx, id); err != nil {
		return nil, err
	}
	if err := manager.reserveAndHandoff(ref, candidates, client); err != nil {
		return nil, err
	}
	defer manager.unreserve(ref)

	var warnings []string
	var subject Subject
	if manager.hooks != nil {
		// Read before the hooks run: they may remove what the paths belong to.
		paths, err := sessions.PanePaths(ctx, id)
		if err != nil {
			manager.logger.Warn("removal.paths", "ref", ref.String(), "err", err.Error())
		}
		subject = Subject{Host: ref.Host, ID: target.ID, Name: target.Name, PanePaths: paths}
		result := SessionRemoving.Fire(manager.hooks, subject)[0]
		warnings = result.Warnings
		if result.Veto != "" {
			return warnings, &hook.VetoError{Reason: result.Veto}
		}
	}
	if err := manager.kill(ctx, sessions, target, candidates, client, closePane); err != nil {
		return warnings, err
	}
	manager.release(id)
	if manager.hooks != nil {
		warnings = append(warnings, SessionRemoved.Fire(manager.hooks, subject)[0].Warnings...)
	}
	return warnings, nil
}

func (manager *Manager) checkRemovalBlock(ctx context.Context, id mux.SessionID) error {
	if manager.blocks == nil {
		return nil
	}
	reason, err := manager.blocks.RemovalBlocked(ctx, id)
	if err != nil {
		return err
	}
	if reason != "" {
		return fmt.Errorf("session removal blocked: %s", reason)
	}
	return nil
}

// HoldKills runs change while no removal is between its final block check
// and its kill, so a removal-blocked setting it saves either stops a removal
// or comes after it.
func (manager *Manager) HoldKills(change func() error) error {
	manager.lifecycleMu.Lock()
	defer manager.lifecycleMu.Unlock()
	return change()
}

// kill hands the client off if it came back, parks other hosts' viewers, then
// kills the Session; a viewer left unparked is moved later by Reconcile.
func (manager *Manager) kill(ctx context.Context, sessions mux.Sessions, target snapshot.Session, candidates []snapshot.Session, client mux.ClientID, closePane func(context.Context) error) error {
	ref := target.Ref()
	id := mux.SessionID(target.ID)
	manager.lifecycleMu.Lock()
	defer manager.lifecycleMu.Unlock()
	if err := manager.checkRemovalBlock(ctx, id); err != nil {
		return err
	}
	if err := manager.handoffIfCurrent(ref, candidates, client); err != nil {
		return err
	}
	if manager.viewers != nil {
		if err := manager.viewers.Park(ctx, id); err != nil {
			manager.logger.Warn("viewers.park", "session", target.ID, "err", err.Error())
		}
	}
	if closePane != nil {
		return closePane(ctx)
	}
	if err := sessions.KillSession(ctx, id); err != nil && !errors.Is(err, mux.ErrSessionGone) {
		return fmt.Errorf("kill session: %w", err)
	}
	return nil
}

// release lets go of the Worktrees the killed Session leaves unused, in the
// background: a Worktree's teardown may take minutes.
func (manager *Manager) release(id mux.SessionID) {
	if manager.worktrees == nil {
		return
	}
	go func() {
		for _, note := range manager.worktrees.Released(context.Background(), id) {
			manager.logger.Info("worktree.released", "session", string(id), "note", note)
		}
	}()
}

func (manager *Manager) reserveAndHandoff(ref host.Ref, candidates []snapshot.Session, client mux.ClientID) error {
	manager.lifecycleMu.Lock()
	defer manager.lifecycleMu.Unlock()
	// Two callers removing one Session would run its hooks twice.
	if _, busy := manager.removing[ref]; busy {
		return fmt.Errorf("%s is already being removed", ref)
	}
	manager.removing[ref] = struct{}{}
	if err := manager.handoffIfCurrent(ref, candidates, client); err != nil {
		delete(manager.removing, ref)
		return err
	}
	return nil
}

func (manager *Manager) unreserve(ref host.Ref) {
	manager.lifecycleMu.Lock()
	defer manager.lifecycleMu.Unlock()
	delete(manager.removing, ref)
}

// NoClient removes a Session without moving any client away from it: no
// client of this multiplexer asked, as when another host forwards a removal.
// tmux names clients by their terminal's path, which "-" never is.
const NoClient mux.ClientID = "-"

// handoffIfCurrent moves client away when it shows the target.
func (manager *Manager) handoffIfCurrent(ref host.Ref, candidates []snapshot.Session, client mux.ClientID) error {
	if client == NoClient {
		return nil
	}
	ctx := context.Background()
	switcher, err := mux.SwitcherOf(manager.client)
	if err != nil {
		return err
	}
	currentID, err := switcher.CurrentSession(ctx, client)
	if err != nil {
		return fmt.Errorf("find current session: %w", err)
	}
	if string(currentID) != ref.ID {
		return nil
	}
	return manager.handoff(ctx, switcher, client, ref, candidates)
}

func (manager *Manager) handoff(ctx context.Context, switcher mux.ClientSwitcher, client mux.ClientID, ref host.Ref, candidates []snapshot.Session) error {
	for _, candidate := range candidates {
		if candidate.Host != host.Local || candidate.Ref() == ref {
			continue
		}
		if _, reserved := manager.removing[candidate.Ref()]; reserved {
			continue
		}
		if err := switcher.SwitchClient(ctx, client, mux.SessionID(candidate.ID)); err == nil {
			return nil
		}
	}

	home := manager.homeDir()
	if home == "" {
		return fmt.Errorf("create fallback session: home directory is unavailable")
	}
	sessions, err := mux.SessionsOf(manager.client)
	if err != nil {
		return fmt.Errorf("create fallback session: %w", err)
	}
	fallbackID, _, err := sessions.CreateSession(ctx, mux.SessionSpec{Dir: home})
	if err != nil {
		return fmt.Errorf("create fallback session: %w", err)
	}
	if err := switcher.SwitchClient(ctx, client, fallbackID); err != nil {
		switchErr := fmt.Errorf("switch to fallback session: %w", err)
		if rollbackErr := sessions.KillSession(ctx, fallbackID); rollbackErr != nil {
			return errors.Join(switchErr, fmt.Errorf("remove unused fallback session: %w", rollbackErr))
		}
		return switchErr
	}
	return nil
}

func errorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

var _ SnapshotLoader = (*snapshot.Loader)(nil)
