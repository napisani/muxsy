package store

import (
	"context"
	"time"

	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/delivery"
	"github.com/napisani/muxsy/internal/automations"
	"github.com/napisani/muxsy/internal/mux"
)

// Sessions keeps the short id minted for each multiplexer session, and the
// settings people and scripts gave them.
type Sessions interface {
	// Mint returns the short id of every session of instance in live, which
	// maps each one's id to its creation time, and gives one to each that has
	// none. A stored session whose id another now has, made at another time,
	// is forgotten. One that live lacks is kept: only Forget removes it.
	Mint(ctx context.Context, instance mux.InstanceID, live map[mux.SessionID]string) (map[mux.SessionID]string, error)
	// Forget removes sessions by short id, with everything kept for them.
	Forget(ctx context.Context, shortIDs []string) error
	// List is every stored session, of every instance.
	List(ctx context.Context) ([]Session, error)
	// ShortID is the short id of the session of instance with id, if stored.
	ShortID(ctx context.Context, instance mux.InstanceID, id mux.SessionID) (string, bool, error)
	Get(ctx context.Context, shortID string) (Session, bool, error)
	// Set changes one setting of the session; the session being gone is
	// ErrNotFound.
	Set(ctx context.Context, shortID string, field SessionField, value string) error
}

// Pairings keeps the hosts allowed to use this daemon over the network.
type Pairings interface {
	// Add records a pairing and returns its id.
	Add(ctx context.Context, pairing Pairing) (string, error)
	// List is every pairing, oldest first.
	List(ctx context.Context) ([]Pairing, error)
	Get(ctx context.Context, id string) (Pairing, bool, error)
	// Remove deletes a pairing; one that is gone is ErrNotFound.
	Remove(ctx context.Context, id string) error
}

// Peers keeps this daemon's token for each other host's daemon.
type Peers interface {
	Get(ctx context.Context, host string) (Peer, bool, error)
	Put(ctx context.Context, host string, peer Peer) error
}

// UISettings keeps the settings each client keeps for itself, which the
// daemon never reads.
type UISettings interface {
	Get(ctx context.Context, client string) (map[string]string, error)
	// Set stores a setting, or with an empty value removes it. A client may
	// keep at most limit settings: one more is ErrLimit.
	Set(ctx context.Context, client, key, value string, limit int) error
}

// RepoTrust keeps, by a repo file's path, the content the user trusted.
type RepoTrust interface {
	Get(ctx context.Context, path string) (Trust, bool, error)
	Put(ctx context.Context, path string, trust Trust) error
}

// Worktrees keeps the worktrees muxsy made, adopted or was handed, by path.
type Worktrees interface {
	All(ctx context.Context) (map[string]Worktree, error)
	Get(ctx context.Context, path string) (Worktree, bool, error)
	// Put stores a worktree, replacing the one at path.
	Put(ctx context.Context, path string, worktree Worktree) error
	// Update changes the worktree at path and returns it as it became; one
	// that is gone is ErrNotFound.
	Update(ctx context.Context, path string, change func(*Worktree)) (Worktree, error)
	Delete(ctx context.Context, path string) error
}

// Viewers keeps other hosts' windows onto this host's sessions, by the id
// each window's attach registered.
type Viewers interface {
	All(ctx context.Context) (map[string]Viewer, error)
	Get(ctx context.Context, id string) (Viewer, bool, error)
	Put(ctx context.Context, id string, viewer Viewer) error
	// Update changes the viewer with id; one that is gone is left as it is.
	Update(ctx context.Context, id string, change func(*Viewer)) error
	Delete(ctx context.Context, id string) error
}

// Waits keeps the waits running, so one outlives a restart, and those decided
// lately, so an answer lost on the way is asked again.
type Waits interface {
	Get(ctx context.Context, id string) (Wait, bool, error)
	// Add stores a wait under a new id, which it returns, after dropping the
	// waits that nothing will ask about again: those whose answer is older
	// than kept, and those whose deadline is.
	Add(ctx context.Context, wait Wait, now time.Time, kept time.Duration) (string, error)
	// Decide records answer for the wait unless it has one, and returns the
	// answer that stands: the first decided, so asking again gives the same
	// one. A wait that has been pruned returns ErrNotFound.
	Decide(ctx context.Context, id string, answer Answer) (Answer, error)
}

// Agents keeps the agents last seen: observations, trusted only once an agent
// reports again.
type Agents interface {
	Load(ctx context.Context) (agents.Snapshot, error)
	// Save makes the stored agents, and the count the next id comes from,
	// those of snapshot.
	Save(ctx context.Context, snapshot agents.Snapshot) error
}

// Deliveries keeps the messages sent to agents.
type Deliveries interface {
	Load(ctx context.Context) (delivery.Ledger, error)
	// Save makes the stored ledger the one given. With a snapshot, the agents
	// are saved in the same transaction: a send records their counts as the
	// baseline its turn is measured from, and a restart must not restore
	// older ones.
	Save(ctx context.Context, ledger delivery.Ledger, alongside *agents.Snapshot) error
}

// Automations keeps the automations added at runtime, and every automation's
// next due time, pause and latest runs.
type Automations interface {
	Load(ctx context.Context) (automations.Saved, error)
	Save(ctx context.Context, saved automations.Saved) error
}
