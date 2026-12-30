package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/napisani/muxsy/internal/store"
)

// PluginValues is the repository of what plugins' backends keep.
type PluginValues struct{ db *DB }

func (db *DB) PluginValues() *PluginValues { return &PluginValues{db} }

var _ store.PluginValues = (*PluginValues)(nil)

// scopeOf is the session column of a short ID, null for the host's values.
func scopeOf(session string) (sql.NullInt64, error) {
	if session == "" {
		return sql.NullInt64{}, nil
	}
	no, ok := numberOf(session)
	if !ok {
		return sql.NullInt64{}, store.ErrNotFound
	}
	return sql.NullInt64{Int64: no, Valid: true}, nil
}

func (r *PluginValues) Get(ctx context.Context, plugin, session, key string) (json.RawMessage, bool, error) {
	scope, err := scopeOf(session)
	if err != nil {
		return nil, false, err
	}
	var value string
	err = r.db.read.QueryRowContext(ctx, "SELECT value FROM plugin_values WHERE plugin = ? AND coalesce(session, 0) = coalesce(?, 0) AND key = ?", plugin, scope, key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	return json.RawMessage(value), err == nil, err
}

func (r *PluginValues) Set(ctx context.Context, plugin, session, key string, value json.RawMessage, limit store.PluginLimit) error {
	scope, err := scopeOf(session)
	if err != nil {
		return err
	}
	return r.db.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM plugin_values WHERE plugin = ? AND coalesce(session, 0) = coalesce(?, 0) AND key = ?", plugin, scope, key); err != nil || value == nil {
			return err
		}
		if scope.Valid {
			var known bool
			if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM sessions WHERE no = ?)", scope).Scan(&known); err != nil {
				return err
			}
			if !known {
				return store.ErrNotFound
			}
		}
		var values, bytes int
		if err := tx.QueryRowContext(ctx, "SELECT count(*), coalesce(sum(length(value)), 0) FROM plugin_values WHERE plugin = ?", plugin).Scan(&values, &bytes); err != nil {
			return err
		}
		if values >= limit.Values || bytes+len(value) > limit.Bytes {
			return store.ErrLimit
		}
		_, err := tx.ExecContext(ctx, "INSERT INTO plugin_values (plugin, session, key, value) VALUES (?, ?, ?, ?)", plugin, scope, key, string(value))
		return err
	})
}

func (r *PluginValues) Keys(ctx context.Context, plugin, session, prefix string) ([]string, error) {
	scope, err := scopeOf(session)
	if err != nil {
		return nil, err
	}
	rows, err := r.db.read.QueryContext(ctx, "SELECT key FROM plugin_values WHERE plugin = ? AND coalesce(session, 0) = coalesce(?, 0) AND substr(key, 1, length(?)) = ? ORDER BY key", plugin, scope, prefix, prefix)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	keys := []string{}
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return nil, err
		}
		keys = append(keys, key)
	}
	return keys, rows.Err()
}
