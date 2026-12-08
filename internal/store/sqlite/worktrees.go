package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/store"
)

// Worktrees is the repository of the worktrees muxsy tracks.
type Worktrees struct{ db *DB }

func (db *DB) Worktrees() *Worktrees { return &Worktrees{db} }

var _ store.Worktrees = (*Worktrees)(nil)

const worktreeColumns = "path, repo, repo_root, name, line, base, origin, created_line, profile, state, reason, instance, fork_pr, fork_reviewed"

func scanWorktree(row scanner) (string, store.Worktree, error) {
	var (
		path, origin, state, instance string
		worktree                      store.Worktree
		createdLine                   int
	)
	err := row.Scan(&path, &worktree.Repo, &worktree.RepoRoot, &worktree.Name, &worktree.Line, &worktree.Base, &origin, &createdLine, &worktree.Profile, &state, &worktree.Reason, &instance, &worktree.ForkPR, &worktree.ForkReviewed)
	worktree.Origin, worktree.State = store.WorktreeOrigin(origin), store.WorktreeState(state)
	worktree.CreatedLine, worktree.Instance = createdLine != 0, mux.InstanceID(instance)
	return path, worktree, err
}

// withSessions adds the sessions muxsy opened for each worktree.
func withSessions(ctx context.Context, from queryer, worktrees map[string]store.Worktree) error {
	rows, err := from.QueryContext(ctx, "SELECT path, mux_id FROM worktree_sessions ORDER BY path, position")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var path, id string
		if err := rows.Scan(&path, &id); err != nil {
			return err
		}
		if worktree, ok := worktrees[path]; ok {
			worktree.Sessions = append(worktree.Sessions, mux.SessionID(id))
			worktrees[path] = worktree
		}
	}
	return rows.Err()
}

// load reads the worktrees where selects, with their sessions, through from.
// The two reads must see one version of the database, so from is a
// transaction.
//
// CONTRACT: args are database/sql's query arguments, ...any.
func load(ctx context.Context, from queryer, where string, args ...any) (map[string]store.Worktree, error) {
	rows, err := from.QueryContext(ctx, "SELECT "+worktreeColumns+" FROM worktrees "+where, args...)
	if err != nil {
		return nil, err
	}
	worktrees := make(map[string]store.Worktree)
	for rows.Next() {
		path, worktree, err := scanWorktree(rows)
		if err != nil {
			_ = rows.Close()
			return nil, err
		}
		worktrees[path] = worktree
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	return worktrees, withSessions(ctx, from, worktrees)
}

func (r *Worktrees) All(ctx context.Context) (map[string]store.Worktree, error) {
	var worktrees map[string]store.Worktree
	err := r.db.inReadTx(ctx, func(tx *sql.Tx) (err error) {
		worktrees, err = load(ctx, tx, "")
		return err
	})
	return worktrees, err
}

func (r *Worktrees) Get(ctx context.Context, path string) (store.Worktree, bool, error) {
	var worktree store.Worktree
	var found bool
	err := r.db.inReadTx(ctx, func(tx *sql.Tx) error {
		loaded, err := load(ctx, tx, "WHERE path = ?", path)
		worktree, found = loaded[path]
		return err
	})
	return worktree, found, err
}

func (r *Worktrees) Put(ctx context.Context, path string, worktree store.Worktree) error {
	return r.db.inTx(ctx, func(tx *sql.Tx) error { return putWorktree(ctx, tx, path, worktree) })
}

func putWorktree(ctx context.Context, tx *sql.Tx, path string, worktree store.Worktree) error {
	created := 0
	if worktree.CreatedLine {
		created = 1
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO worktrees (`+worktreeColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (path) DO UPDATE SET repo = excluded.repo, repo_root = excluded.repo_root, name = excluded.name, line = excluded.line,
		base = excluded.base, origin = excluded.origin, created_line = excluded.created_line, profile = excluded.profile,
		state = excluded.state, reason = excluded.reason, instance = excluded.instance,
		fork_pr = excluded.fork_pr, fork_reviewed = excluded.fork_reviewed`,
		path, worktree.Repo, worktree.RepoRoot, worktree.Name, worktree.Line, worktree.Base, string(worktree.Origin), created,
		worktree.Profile, string(worktree.State), worktree.Reason, string(worktree.Instance), worktree.ForkPR, worktree.ForkReviewed)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM worktree_sessions WHERE path = ?", path); err != nil {
		return err
	}
	for position, session := range worktree.Sessions {
		if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO worktree_sessions (path, mux_id, position) VALUES (?, ?, ?)", path, string(session), position); err != nil {
			return err
		}
	}
	return nil
}

func (r *Worktrees) Update(ctx context.Context, path string, change func(*store.Worktree)) (store.Worktree, error) {
	var changed store.Worktree
	err := r.db.inTx(ctx, func(tx *sql.Tx) error {
		loaded, err := load(ctx, tx, "WHERE path = ?", path)
		if err != nil {
			return err
		}
		worktree, ok := loaded[path]
		if !ok {
			return fmt.Errorf("%s: %w", path, store.ErrNotFound)
		}
		change(&worktree)
		changed = worktree
		return putWorktree(ctx, tx, path, worktree)
	})
	return changed, err
}

func (r *Worktrees) Delete(ctx context.Context, path string) error {
	_, err := r.db.write.ExecContext(ctx, "DELETE FROM worktrees WHERE path = ?", path)
	return err
}
