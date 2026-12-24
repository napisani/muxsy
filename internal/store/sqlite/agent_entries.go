package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"strconv"
	"time"

	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/store"
)

type AgentEntries struct{ db *DB }

func (db *DB) AgentEntries() *AgentEntries { return &AgentEntries{db} }

var _ store.AgentEntries = (*AgentEntries)(nil)

// seenEvery bounds how often reports rewrite an entry only to move its time.
const seenEvery = time.Minute

const entryColumns = "id, short, kind, conversation, transcript, dir, session, session_name, seen_at, last_run, pinned, initiator_kind, initiator_id, labels"

func scanEntry(row scanner) (store.AgentEntry, error) {
	var entry store.AgentEntry
	var seen int64
	var labels string
	err := row.Scan(&entry.ID, &entry.Short, &entry.Kind, &entry.Conversation.ID, &entry.Conversation.Transcript,
		&entry.Dir, &entry.Session, &entry.SessionName, &seen, &entry.Run, &entry.Pinned,
		&entry.Initiator.Kind, &entry.Initiator.ID, &labels)
	if err != nil {
		return entry, err
	}
	if seen > 0 {
		entry.Seen = timeOf(seen)
	}
	if err := json.Unmarshal([]byte(labels), &entry.Labels); err != nil {
		return entry, err
	}
	if len(entry.Labels) == 0 {
		entry.Labels = nil
	}
	return entry, nil
}

func labelsText(labels agents.Labels) (string, error) {
	if len(labels) == 0 {
		return "{}", nil
	}
	text, err := json.Marshal(labels)
	return string(text), err
}

func (r *AgentEntries) Remember(ctx context.Context, sighting store.AgentSighting) (store.AgentEntry, error) {
	var entry store.AgentEntry
	err := r.db.inTx(ctx, func(tx *sql.Tx) error {
		found, err := scanEntry(tx.QueryRowContext(ctx, "SELECT "+entryColumns+" FROM agent_entries WHERE kind = ? AND conversation = ?",
			sighting.Kind, sighting.Conversation.ID))
		if errors.Is(err, sql.ErrNoRows) {
			n, err := bump(ctx, tx, "agent_entries")
			if err != nil {
				return err
			}
			entry = store.AgentEntry{
				Short: "g" + strconv.FormatUint(n, 10), Kind: sighting.Kind, Conversation: sighting.Conversation,
				Dir: sighting.Dir, Session: sighting.Session, SessionName: sighting.SessionName, Seen: sighting.At, Run: sighting.Run,
				Initiator: sighting.Initiator, Labels: maps.Clone(sighting.Labels),
			}
			labels, err := labelsText(entry.Labels)
			if err != nil {
				return err
			}
			return tx.QueryRowContext(ctx, `
				INSERT INTO agent_entries (short, kind, conversation, transcript, dir, session, session_name, seen_at, last_run,
					initiator_kind, initiator_id, labels)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING id
			`, entry.Short, entry.Kind, entry.Conversation.ID, entry.Conversation.Transcript, entry.Dir,
				entry.Session, entry.SessionName, millis(entry.Seen), entry.Run,
				entry.Initiator.Kind, entry.Initiator.ID, labels).Scan(&entry.ID)
		}
		if err != nil {
			return err
		}
		var changed bool
		entry, changed = merged(found, sighting)
		if !changed {
			return nil
		}
		labels, err := labelsText(entry.Labels)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `
			UPDATE agent_entries SET transcript = ?, dir = ?, session = ?, session_name = ?, seen_at = ?, last_run = ?,
				initiator_kind = ?, initiator_id = ?, labels = ? WHERE id = ?
		`, entry.Conversation.Transcript, entry.Dir, entry.Session, entry.SessionName, millis(entry.Seen), entry.Run,
			entry.Initiator.Kind, entry.Initiator.ID, labels, entry.ID)
		return err
	})
	return entry, err
}

// merged is found with what sighting adds, and whether that changed it: a
// field it omits stays, a time within seenEvery of the last does not move
// it, and an initiator and labels fill in only an entry that has none, such
// as one remembered before muxsy kept them.
func merged(found store.AgentEntry, sighting store.AgentSighting) (store.AgentEntry, bool) {
	entry := found
	changed := false
	if found.Initiator == (agents.Initiator{}) && sighting.Initiator != (agents.Initiator{}) {
		entry.Initiator, changed = sighting.Initiator, true
	}
	if len(found.Labels) == 0 && len(sighting.Labels) > 0 {
		entry.Labels, changed = maps.Clone(sighting.Labels), true
	}
	if sighting.Conversation.Transcript != "" {
		entry.Conversation.Transcript = sighting.Conversation.Transcript
	}
	if sighting.Dir != "" {
		entry.Dir = sighting.Dir
	}
	if sighting.Session != "" {
		entry.Session, entry.SessionName = sighting.Session, sighting.SessionName
	}
	if sighting.Run != "" {
		entry.Run = sighting.Run
	}
	if sighting.At.Sub(found.Seen) >= seenEvery {
		entry.Seen = sighting.At
	}
	changed = changed || entry.Conversation != found.Conversation || entry.Dir != found.Dir || entry.Session != found.Session ||
		entry.SessionName != found.SessionName || entry.Run != found.Run || !entry.Seen.Equal(found.Seen)
	return entry, changed
}

func (r *AgentEntries) Find(ctx context.Context, kind agents.Kind, conversationID string) (store.AgentEntry, bool, error) {
	return found(scanEntry(r.db.read.QueryRowContext(ctx, "SELECT "+entryColumns+" FROM agent_entries WHERE kind = ? AND conversation = ?", kind, conversationID)))
}

func (r *AgentEntries) Named(ctx context.Context, short string) (store.AgentEntry, bool, error) {
	return found(scanEntry(r.db.read.QueryRowContext(ctx, "SELECT "+entryColumns+" FROM agent_entries WHERE short = ?", short)))
}

func (r *AgentEntries) Pin(ctx context.Context, short string, pinned bool) error {
	_, err := r.db.write.ExecContext(ctx, "UPDATE agent_entries SET pinned = ? WHERE short = ?", pinned, short)
	return err
}

func (r *AgentEntries) ForRun(ctx context.Context, run string) (store.AgentEntry, bool, error) {
	if run == "" {
		return store.AgentEntry{}, false, nil
	}
	return found(scanEntry(r.db.read.QueryRowContext(ctx, "SELECT "+entryColumns+" FROM agent_entries WHERE last_run = ?", run)))
}

func found(entry store.AgentEntry, err error) (store.AgentEntry, bool, error) {
	if errors.Is(err, sql.ErrNoRows) {
		return store.AgentEntry{}, false, nil
	}
	if err != nil {
		return store.AgentEntry{}, false, err
	}
	return entry, true, nil
}

func (r *AgentEntries) Recent(ctx context.Context, since time.Time, after *store.AgentEntry, limit int) ([]store.AgentEntry, error) {
	query, args := "SELECT "+entryColumns+" FROM agent_entries WHERE seen_at >= ?", []any{millis(since)}
	if after != nil {
		query += " AND (seen_at < ? OR (seen_at = ? AND short < ?))"
		args = append(args, millis(after.Seen), millis(after.Seen), after.Short)
	}
	rows, err := r.db.read.QueryContext(ctx, query+" ORDER BY seen_at DESC, short DESC LIMIT ?", append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var entries []store.AgentEntry
	for rows.Next() {
		entry, err := scanEntry(rows)
		if err != nil {
			return nil, err
		}
		entries = append(entries, entry)
	}
	return entries, rows.Err()
}
