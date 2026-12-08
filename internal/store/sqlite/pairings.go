package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/napisani/muxsy/internal/store"
)

// Pairings is the repository of the hosts paired with this daemon.
type Pairings struct{ db *DB }

func (db *DB) Pairings() *Pairings { return &Pairings{db} }

var _ store.Pairings = (*Pairings)(nil)

// pairingID is the id a pairing's number is shown as.
func pairingID(no int64) string { return "p" + strconv.FormatInt(no, 10) }

func pairingNumber(id string) (int64, bool) {
	digits, ok := strings.CutPrefix(id, "p")
	if !ok {
		return 0, false
	}
	no, err := strconv.ParseInt(digits, 10, 64)
	return no, err == nil && no > 0
}

func (r *Pairings) Add(ctx context.Context, pairing store.Pairing) (string, error) {
	if pairing.TokenHash == "" {
		return "", errors.New("a pairing needs a token")
	}
	result, err := r.db.write.ExecContext(ctx, "INSERT INTO pairings (label, token_hash, created, kind) VALUES (?, ?, ?, ?)", pairing.Label, pairing.TokenHash, millis(pairing.Created), pairing.Kind)
	if err != nil {
		return "", err
	}
	no, err := result.LastInsertId()
	return pairingID(no), err
}

func (r *Pairings) List(ctx context.Context) ([]store.Pairing, error) {
	rows, err := r.db.read.QueryContext(ctx, "SELECT no, label, token_hash, created, kind FROM pairings ORDER BY no")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var pairings []store.Pairing
	for rows.Next() {
		pairing, err := scanPairing(rows)
		if err != nil {
			return nil, err
		}
		pairings = append(pairings, pairing)
	}
	return pairings, rows.Err()
}

func scanPairing(row scanner) (store.Pairing, error) {
	var (
		pairing store.Pairing
		no      int64
		created int64
	)
	err := row.Scan(&no, &pairing.Label, &pairing.TokenHash, &created, &pairing.Kind)
	pairing.ID, pairing.Created = pairingID(no), timeOf(created)
	return pairing, err
}

func (r *Pairings) Get(ctx context.Context, id string) (store.Pairing, bool, error) {
	no, ok := pairingNumber(id)
	if !ok {
		return store.Pairing{}, false, nil
	}
	pairing, err := scanPairing(r.db.read.QueryRowContext(ctx, "SELECT no, label, token_hash, created, kind FROM pairings WHERE no = ?", no))
	if errors.Is(err, sql.ErrNoRows) {
		return store.Pairing{}, false, nil
	}
	return pairing, err == nil, err
}

func (r *Pairings) Remove(ctx context.Context, id string) error {
	no, ok := pairingNumber(id)
	if !ok {
		return fmt.Errorf("pairing %q: %w", id, store.ErrNotFound)
	}
	result, err := r.db.write.ExecContext(ctx, "DELETE FROM pairings WHERE no = ?", no)
	if err != nil {
		return err
	}
	if removed, err := result.RowsAffected(); err != nil || removed == 0 {
		return errors.Join(err, fmt.Errorf("pairing %q: %w", id, store.ErrNotFound))
	}
	return nil
}
