package sqlite

import (
	"context"
	"database/sql"
	"errors"

	"github.com/napisani/muxsy/internal/store"
)

// Peers is the repository of this daemon's tokens for other hosts' daemons.
type Peers struct{ db *DB }

func (db *DB) Peers() *Peers { return &Peers{db} }

var _ store.Peers = (*Peers)(nil)

func (r *Peers) Get(ctx context.Context, host string) (store.Peer, bool, error) {
	var peer store.Peer
	err := r.db.read.QueryRowContext(ctx, "SELECT token, target FROM peers WHERE host = ?", host).Scan(&peer.Token, &peer.Target)
	if errors.Is(err, sql.ErrNoRows) {
		return store.Peer{}, false, nil
	}
	return peer, err == nil, err
}

func (r *Peers) Put(ctx context.Context, host string, peer store.Peer) error {
	if peer.Token == "" {
		return errors.New("a peer needs a token")
	}
	_, err := r.db.write.ExecContext(ctx, "INSERT INTO peers (host, token, target) VALUES (?, ?, ?) ON CONFLICT (host) DO UPDATE SET token = excluded.token, target = excluded.target", host, peer.Token, peer.Target)
	return err
}

// UISettings is the repository of the settings each client keeps.
type UISettings struct{ db *DB }

func (db *DB) UISettings() *UISettings { return &UISettings{db} }

var _ store.UISettings = (*UISettings)(nil)

func (r *UISettings) Get(ctx context.Context, client string) (map[string]string, error) {
	rows, err := r.db.read.QueryContext(ctx, "SELECT key, value FROM ui_settings WHERE client = ?", client)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	settings := make(map[string]string)
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			return nil, err
		}
		settings[key] = value
	}
	return settings, rows.Err()
}

func (r *UISettings) Set(ctx context.Context, client, key, value string, limit int) error {
	return r.db.inTx(ctx, func(tx *sql.Tx) error {
		if value == "" {
			_, err := tx.ExecContext(ctx, "DELETE FROM ui_settings WHERE client = ? AND key = ?", client, key)
			return err
		}
		var kept int
		var known bool
		if err := tx.QueryRowContext(ctx, "SELECT count(*), coalesce(sum(key = ?), 0) FROM ui_settings WHERE client = ?", key, client).Scan(&kept, &known); err != nil {
			return err
		}
		if !known && kept >= limit {
			return store.ErrLimit
		}
		_, err := tx.ExecContext(ctx, "INSERT INTO ui_settings (client, key, value) VALUES (?, ?, ?) ON CONFLICT (client, key) DO UPDATE SET value = excluded.value", client, key, value)
		return err
	})
}

// RepoTrust is the repository of the repo files the user trusted.
type RepoTrust struct{ db *DB }

func (db *DB) RepoTrust() *RepoTrust { return &RepoTrust{db} }

var _ store.RepoTrust = (*RepoTrust)(nil)

func (r *RepoTrust) Get(ctx context.Context, path string) (store.Trust, bool, error) {
	var trust store.Trust
	err := r.db.read.QueryRowContext(ctx, "SELECT hash, content FROM repo_trust WHERE path = ?", path).Scan(&trust.Hash, &trust.Content)
	if errors.Is(err, sql.ErrNoRows) {
		return store.Trust{}, false, nil
	}
	return trust, err == nil, err
}

func (r *RepoTrust) Put(ctx context.Context, path string, trust store.Trust) error {
	_, err := r.db.write.ExecContext(ctx, "INSERT INTO repo_trust (path, hash, content) VALUES (?, ?, ?) ON CONFLICT (path) DO UPDATE SET hash = excluded.hash, content = excluded.content", path, trust.Hash, trust.Content)
	return err
}
