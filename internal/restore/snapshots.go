package restore

import (
	"context"
	"errors"
)

// Snapshots keeps the layouts a host saves: the current boot's, and the last
// boot's, pinned so a restarted server cannot overwrite it (ADR 0021). The
// daemon's database keeps them (store/sqlite).
type Snapshots interface {
	// Save replaces the current snapshot.
	Save(ctx context.Context, saved Saved) error
	// Current is the snapshot of the running multiplexer, false when none.
	Current(ctx context.Context) (Saved, bool, error)
	// Pin makes the current snapshot the pinned one, replacing any earlier
	// pin, and leaves no current snapshot. With none current it does nothing.
	Pin(ctx context.Context) error
	// Previous is the pinned snapshot, false when none.
	Previous(ctx context.Context) (Saved, bool, error)
	// Discard removes the pinned snapshot.
	Discard(ctx context.Context) error
}

// ErrNewerVersion is a snapshot a newer muxsy wrote.
var ErrNewerVersion = errors.New("the snapshot is a newer format")
