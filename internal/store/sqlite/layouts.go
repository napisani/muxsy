package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/napisani/muxsy/internal/restore"
)

// Layouts is the repository of the saved layouts: the running multiplexer's,
// and the last run's, pinned.
type Layouts struct{ db *DB }

func (db *DB) Layouts() *Layouts { return &Layouts{db} }

var _ restore.Snapshots = (*Layouts)(nil)

const (
	slotCurrent  = "current"
	slotPrevious = "previous"
)

func (r *Layouts) Save(ctx context.Context, saved restore.Saved) error {
	saved.Version = restore.Version
	body, err := json.Marshal(saved)
	if err != nil {
		return err
	}
	return r.db.inTx(ctx, func(tx *sql.Tx) error {
		return putLayout(ctx, tx, slotCurrent, saved.BootID, saved.TakenAt.UnixMilli(), string(body))
	})
}

func putLayout(ctx context.Context, tx *sql.Tx, slot, boot string, takenAt int64, body string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO layouts (slot, boot_id, taken_at, body) VALUES (?, ?, ?, ?)
		ON CONFLICT (slot) DO UPDATE SET boot_id = excluded.boot_id, taken_at = excluded.taken_at, body = excluded.body`, slot, boot, takenAt, body)
	return err
}

func (r *Layouts) Current(ctx context.Context) (restore.Saved, bool, error) {
	return r.read(ctx, slotCurrent)
}

func (r *Layouts) Previous(ctx context.Context) (restore.Saved, bool, error) {
	return r.read(ctx, slotPrevious)
}

// read decodes the layout in slot. A body this muxsy cannot read is an error
// naming the slot, and is left as it is.
func (r *Layouts) read(ctx context.Context, slot string) (restore.Saved, bool, error) {
	var body string
	err := r.db.read.QueryRowContext(ctx, "SELECT body FROM layouts WHERE slot = ?", slot).Scan(&body)
	if errors.Is(err, sql.ErrNoRows) {
		return restore.Saved{}, false, nil
	}
	if err != nil {
		return restore.Saved{}, false, err
	}
	var saved restore.Saved
	if err := json.Unmarshal([]byte(body), &saved); err != nil || saved.Version == 0 {
		return restore.Saved{}, false, fmt.Errorf("the %s saved layout is not one muxsy wrote; it is left as it is", slot)
	}
	if saved.Version > restore.Version {
		return restore.Saved{}, false, fmt.Errorf("the %s saved layout is format version %d, newer than this muxsy's %d: %w", slot, saved.Version, restore.Version, restore.ErrNewerVersion)
	}
	return saved, true, nil
}

func (r *Layouts) Pin(ctx context.Context) error {
	return r.db.inTx(ctx, func(tx *sql.Tx) error {
		var boot, body string
		var takenAt int64
		err := tx.QueryRowContext(ctx, "SELECT boot_id, taken_at, body FROM layouts WHERE slot = ?", slotCurrent).Scan(&boot, &takenAt, &body)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := putLayout(ctx, tx, slotPrevious, boot, takenAt, body); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "DELETE FROM layouts WHERE slot = ?", slotCurrent)
		return err
	})
}

func (r *Layouts) Discard(ctx context.Context) error {
	_, err := r.db.write.ExecContext(ctx, "DELETE FROM layouts WHERE slot = ?", slotPrevious)
	return err
}
