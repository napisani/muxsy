package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/store"
)

// Sessions is the repository of multiplexer sessions' short ids and settings.
type Sessions struct{ db *DB }

func (db *DB) Sessions() *Sessions { return &Sessions{db} }

var _ store.Sessions = (*Sessions)(nil)

const sessionColumns = "no, instance, mux_id, created, category, alert, remove_blocked, project, review, work, labels"

func scanSession(row scanner) (store.Session, error) {
	var (
		session store.Session
		no      int64
		inst    string
		muxID   string
	)
	err := row.Scan(&no, &inst, &muxID, &session.Created, &session.Category, &session.Alert, &session.RemoveBlocked, &session.Project, &session.Review, &session.Work, &session.Labels)
	session.ShortID, session.Instance, session.MuxID = shortID(no), mux.InstanceID(inst), mux.SessionID(muxID)
	return session, err
}

// shortID is the id a session's number is shown as.
func shortID(no int64) string { return "s" + strconv.FormatInt(no, 36) }

// numberOf is the number a short id shows, or false for text that is not one.
func numberOf(short string) (int64, bool) {
	digits, ok := strings.CutPrefix(short, "s")
	if !ok {
		return 0, false
	}
	no, err := strconv.ParseInt(digits, 36, 64)
	return no, err == nil && no > 0
}

func (r *Sessions) Mint(ctx context.Context, instance mux.InstanceID, live map[mux.SessionID]string) (map[mux.SessionID]string, error) {
	// Most refreshes change nothing, so they only read.
	stored, err := r.instanceSessions(ctx, r.db.read, instance)
	if err != nil {
		return nil, err
	}
	if known, current := minted(stored, live); current {
		return known, nil
	}
	var known map[mux.SessionID]string
	err = r.db.inTx(ctx, func(tx *sql.Tx) error {
		stored, err := r.instanceSessions(ctx, tx, instance)
		if err != nil {
			return err
		}
		var current bool
		known, current = minted(stored, live)
		if current {
			return nil
		}
		for _, session := range stored {
			if created, reused := live[session.MuxID]; reused && created != session.Created {
				if err := deleteSession(ctx, tx, session.ShortID); err != nil {
					return err
				}
			}
		}
		for _, id := range slices.Sorted(maps.Keys(live)) {
			if _, ok := known[id]; ok {
				continue
			}
			result, err := tx.ExecContext(ctx, "INSERT INTO sessions (instance, mux_id, created) VALUES (?, ?, ?)", string(instance), string(id), live[id])
			if err != nil {
				return err
			}
			no, err := result.LastInsertId()
			if err != nil {
				return err
			}
			known[id] = shortID(no)
		}
		return nil
	})
	return known, err
}

func (r *Sessions) Forget(ctx context.Context, shortIDs []string) error {
	if len(shortIDs) == 0 {
		return nil
	}
	return r.db.inTx(ctx, func(tx *sql.Tx) error {
		for _, short := range shortIDs {
			if err := deleteSession(ctx, tx, short); err != nil {
				return err
			}
		}
		return nil
	})
}

func deleteSession(ctx context.Context, tx *sql.Tx, short string) error {
	no, _ := numberOf(short)
	_, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE no = ?", no)
	return err
}

// minted is the short id of each running session that is already stored with
// the creation time it has now, and whether that is every one of live.
func minted(stored []store.Session, live map[mux.SessionID]string) (map[mux.SessionID]string, bool) {
	known := make(map[mux.SessionID]string, len(live))
	for _, session := range stored {
		if created, running := live[session.MuxID]; running && created == session.Created {
			known[session.MuxID] = session.ShortID
		}
	}
	return known, len(known) == len(live)
}

// queryer is a *sql.DB or a *sql.Tx.
type queryer interface {
	// CONTRACT: database/sql's QueryContext takes its arguments as ...any.
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	// CONTRACT: database/sql's QueryRowContext takes its arguments as ...any.
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func (r *Sessions) instanceSessions(ctx context.Context, from queryer, instance mux.InstanceID) ([]store.Session, error) {
	return r.query(ctx, from, "SELECT "+sessionColumns+" FROM sessions WHERE instance = ? ORDER BY no", string(instance))
}

// CONTRACT: args are database/sql's query arguments, ...any.
func (r *Sessions) query(ctx context.Context, from queryer, query string, args ...any) ([]store.Session, error) {
	rows, err := from.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var sessions []store.Session
	for rows.Next() {
		session, err := scanSession(rows)
		if err != nil {
			return nil, err
		}
		sessions = append(sessions, session)
	}
	return sessions, rows.Err()
}

func (r *Sessions) List(ctx context.Context) ([]store.Session, error) {
	return r.query(ctx, r.db.read, "SELECT "+sessionColumns+" FROM sessions ORDER BY no")
}

func (r *Sessions) ShortID(ctx context.Context, instance mux.InstanceID, id mux.SessionID) (string, bool, error) {
	var no int64
	err := r.db.read.QueryRowContext(ctx, "SELECT no FROM sessions WHERE instance = ? AND mux_id = ?", string(instance), string(id)).Scan(&no)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return shortID(no), err == nil, err
}

func (r *Sessions) Get(ctx context.Context, short string) (store.Session, bool, error) {
	no, ok := numberOf(short)
	if !ok {
		return store.Session{}, false, nil
	}
	session, err := scanSession(r.db.read.QueryRowContext(ctx, "SELECT "+sessionColumns+" FROM sessions WHERE no = ?", no))
	if errors.Is(err, sql.ErrNoRows) {
		return store.Session{}, false, nil
	}
	return session, err == nil, err
}

// sessionColumn is the column that holds each setting.
var sessionColumn = map[store.SessionField]string{
	store.SessionCategory: "category", store.SessionAlert: "alert", store.SessionRemoveBlocked: "remove_blocked",
	store.SessionProject: "project", store.SessionReview: "review", store.SessionWork: "work",
	store.SessionLabels: "labels",
}

func (r *Sessions) Set(ctx context.Context, short string, field store.SessionField, value string) error {
	column, ok := sessionColumn[field]
	if !ok {
		return fmt.Errorf("a session has no setting %q", field)
	}
	no, valid := numberOf(short)
	if !valid {
		return fmt.Errorf("session %q: %w", short, store.ErrNotFound)
	}
	result, err := r.db.write.ExecContext(ctx, "UPDATE sessions SET "+column+" = ? WHERE no = ?", value, no)
	if err != nil {
		return err
	}
	if changed, err := result.RowsAffected(); err != nil || changed == 0 {
		return errors.Join(err, fmt.Errorf("session %q: %w", short, store.ErrNotFound))
	}
	return nil
}
