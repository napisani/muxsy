package sqlite

import (
	"context"
	"database/sql"
	"errors"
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

const entryColumns = "id, short, kind, conversation, transcript, dir, session, session_name, seen_at, last_run, pinned"

func scanEntry(row scanner) (store.AgentEntry, error) {
	var entry store.AgentEntry
	var seen int64
	err := row.Scan(&entry.ID, &entry.Short, &entry.Kind, &entry.Conversation.ID, &entry.Conversation.Transcript,
		&entry.Dir, &entry.Session, &entry.SessionName, &seen, &entry.Run, &entry.Pinned)
	if seen > 0 {
		entry.Seen = timeOf(seen)
	}
	return entry, err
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
			}
			return tx.QueryRowContext(ctx, `
				INSERT INTO agent_entries (short, kind, conversation, transcript, dir, session, session_name, seen_at, last_run)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING id
			`, entry.Short, entry.Kind, entry.Conversation.ID, entry.Conversation.Transcript, entry.Dir,
				entry.Session, entry.SessionName, millis(entry.Seen), entry.Run).Scan(&entry.ID)
		}
		if err != nil {
			return err
		}
		entry = merged(found, sighting)
		if entry == found {
			return nil
		}
		_, err = tx.ExecContext(ctx, `
			UPDATE agent_entries SET transcript = ?, dir = ?, session = ?, session_name = ?, seen_at = ?, last_run = ? WHERE id = ?
		`, entry.Conversation.Transcript, entry.Dir, entry.Session, entry.SessionName, millis(entry.Seen), entry.Run, entry.ID)
		return err
	})
	return entry, err
}

// merged is found with what sighting adds: a field it omits stays, and a
// time within seenEvery of the last does not move it.
func merged(found store.AgentEntry, sighting store.AgentSighting) store.AgentEntry {
	entry := found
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
	return entry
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

func (r *AgentEntries) Recent(ctx context.Context, since time.Time, limit int) ([]store.AgentEntry, error) {
	rows, err := r.db.read.QueryContext(ctx, "SELECT "+entryColumns+" FROM agent_entries WHERE seen_at >= ? ORDER BY seen_at DESC, short DESC LIMIT ?", millis(since), limit)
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
