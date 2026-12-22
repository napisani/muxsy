package sqlite

import (
	"context"
	"database/sql"
	"slices"
	"strings"
	"time"

	"github.com/napisani/muxsy/internal/audit"
)

// What the audit log keeps: the newest entries, and none older than a while.
const (
	auditKeptEntries = 50000
	auditKeptFor     = 90 * 24 * time.Hour
)

// AuditLog is the repository of what agents did.
type AuditLog struct {
	db  *DB
	now func() time.Time
}

func (db *DB) AuditLog() *AuditLog { return &AuditLog{db: db, now: time.Now} }

var _ audit.Log = (*AuditLog)(nil)

func (r *AuditLog) Append(ctx context.Context, entry audit.Entry) error {
	entry = entry.Bounded()
	return r.db.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "INSERT INTO audit (at, agent, kind, pane, action, target, detail, error) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
			millis(entry.Time), entry.Agent, entry.Kind, entry.Pane, entry.Action, entry.Target, entry.Detail, entry.Error); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "DELETE FROM audit WHERE at < ? OR no <= (SELECT max(no) FROM audit) - ?", r.now().Add(-auditKeptFor).UnixMilli(), auditKeptEntries)
		return err
	})
}

func (r *AuditLog) Query(ctx context.Context, filter audit.Filter) ([]audit.Entry, error) {
	var where []string
	var args []any
	if filter.ExcludeFeedback {
		where = append(where, "action NOT LIKE 'feedback.%'")
	}
	if filter.Agent != "" {
		where, args = append(where, "agent = ?"), append(args, filter.Agent)
	}
	if filter.Action != "" {
		where = append(where, "(action = ? OR action LIKE ? ESCAPE '\\')")
		args = append(args, filter.Action, escapeLike(filter.Action)+".%")
	}
	if !filter.Since.IsZero() {
		where, args = append(where, "at >= ?"), append(args, millis(filter.Since))
	}
	query := "SELECT at, agent, kind, pane, action, target, detail, error FROM audit"
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	query += " ORDER BY at DESC, no DESC"
	if filter.Limit > 0 {
		query += " LIMIT ?"
		args = append(args, filter.Limit)
	}
	rows, err := r.db.read.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var entries []audit.Entry
	for rows.Next() {
		var entry audit.Entry
		var at int64
		if err := rows.Scan(&at, &entry.Agent, &entry.Kind, &entry.Pane, &entry.Action, &entry.Target, &entry.Detail, &entry.Error); err != nil {
			return nil, err
		}
		entry.Time = timeOf(at)
		entries = append(entries, entry)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	slices.Reverse(entries)
	return entries, nil
}

// escapeLike makes text match itself in a LIKE pattern.
func escapeLike(text string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(text)
}
