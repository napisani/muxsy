package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/napisani/muxsy/internal/store"
)

// PinnedWidgets is the repository of the widgets pinned to this host's Home.
type PinnedWidgets struct{ db *DB }

func (db *DB) PinnedWidgets() *PinnedWidgets { return &PinnedWidgets{db} }

var _ store.PinnedWidgets = (*PinnedWidgets)(nil)

func (r *PinnedWidgets) List(ctx context.Context) ([]store.PinnedWidget, error) {
	rows, err := r.db.read.QueryContext(ctx, "SELECT body FROM pinned_widgets ORDER BY pinned, id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var widgets []store.PinnedWidget
	for rows.Next() {
		var body string
		var widget store.PinnedWidget
		if err := rows.Scan(&body); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(body), &widget); err != nil {
			return nil, err
		}
		widgets = append(widgets, widget)
	}
	return widgets, rows.Err()
}

func (r *PinnedWidgets) Put(ctx context.Context, widget store.PinnedWidget, limit int) error {
	body, err := json.Marshal(widget)
	if err != nil {
		return err
	}
	return r.db.inTx(ctx, func(tx *sql.Tx) error {
		var kept, size int
		if err := tx.QueryRowContext(ctx, "SELECT count(*), coalesce(sum(length(cast(body as blob))), 0) FROM pinned_widgets WHERE id != ?", widget.ID).Scan(&kept, &size); err != nil {
			return err
		}
		// Count history too: it shares the same storage budget as live documents.
		if kept >= limit || size+len(body) > 12<<20 {
			return store.ErrLimit
		}
		_, err := tx.ExecContext(ctx, "INSERT INTO pinned_widgets (id, body, pinned) VALUES (?, ?, ?) ON CONFLICT (id) DO UPDATE SET body = excluded.body", widget.ID, string(body), widget.Pinned.UnixMilli())
		return err
	})
}

func (r *PinnedWidgets) Remove(ctx context.Context, id string) error {
	result, err := r.db.write.ExecContext(ctx, "DELETE FROM pinned_widgets WHERE id = ?", id)
	if err != nil {
		return err
	}
	if removed, err := result.RowsAffected(); err != nil || removed == 0 {
		if err != nil {
			return err
		}
		return store.ErrNotFound
	}
	return nil
}
