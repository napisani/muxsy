package sqlite

import (
	"context"
	"database/sql"
	"errors"

	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/store"
)

// Viewers is the repository of other hosts' windows onto this host.
type Viewers struct{ db *DB }

func (db *DB) Viewers() *Viewers { return &Viewers{db} }

var _ store.Viewers = (*Viewers)(nil)

func scanViewer(row scanner) (string, store.Viewer, error) {
	var (
		id, session         string
		registered, missing int64
		viewer              store.Viewer
	)
	err := row.Scan(&id, &viewer.PID, &session, &registered, &missing)
	viewer.Session, viewer.Registered, viewer.Missing = mux.SessionID(session), timeOf(registered), timeOf(missing)
	return id, viewer, err
}

func (r *Viewers) All(ctx context.Context) (map[string]store.Viewer, error) {
	rows, err := r.db.read.QueryContext(ctx, "SELECT id, pid, session, registered, missing FROM viewers")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	viewers := make(map[string]store.Viewer)
	for rows.Next() {
		id, viewer, err := scanViewer(rows)
		if err != nil {
			return nil, err
		}
		viewers[id] = viewer
	}
	return viewers, rows.Err()
}

func (r *Viewers) Get(ctx context.Context, id string) (store.Viewer, bool, error) {
	_, viewer, err := scanViewer(r.db.read.QueryRowContext(ctx, "SELECT id, pid, session, registered, missing FROM viewers WHERE id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return store.Viewer{}, false, nil
	}
	return viewer, err == nil, err
}

const putViewer = `INSERT INTO viewers (id, pid, session, registered, missing) VALUES (?, ?, ?, ?, ?)
	ON CONFLICT (id) DO UPDATE SET pid = excluded.pid, session = excluded.session, registered = excluded.registered, missing = excluded.missing`

func (r *Viewers) Put(ctx context.Context, id string, viewer store.Viewer) error {
	_, err := r.db.write.ExecContext(ctx, putViewer, id, viewer.PID, string(viewer.Session), millis(viewer.Registered), millis(viewer.Missing))
	return err
}

func (r *Viewers) Update(ctx context.Context, id string, change func(*store.Viewer)) error {
	return r.db.inTx(ctx, func(tx *sql.Tx) error {
		_, viewer, err := scanViewer(tx.QueryRowContext(ctx, "SELECT id, pid, session, registered, missing FROM viewers WHERE id = ?", id))
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		change(&viewer)
		_, err = tx.ExecContext(ctx, putViewer, id, viewer.PID, string(viewer.Session), millis(viewer.Registered), millis(viewer.Missing))
		return err
	})
}

func (r *Viewers) Delete(ctx context.Context, id string) error {
	_, err := r.db.write.ExecContext(ctx, "DELETE FROM viewers WHERE id = ?", id)
	return err
}
