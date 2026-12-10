package sqlite

import (
	"context"
	"database/sql"
	"errors"

	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/store"
)

type AgentEntries struct{ db *DB }

func (db *DB) AgentEntries() *AgentEntries { return &AgentEntries{db} }

var _ store.AgentEntries = (*AgentEntries)(nil)

func (r *AgentEntries) Remember(ctx context.Context, kind agents.Kind, conversation agents.Conversation, dir string) error {
	_, err := r.db.write.ExecContext(ctx, `
		INSERT INTO agent_entries (kind, conversation, transcript, dir) VALUES (?, ?, ?, ?)
		ON CONFLICT (kind, conversation) DO UPDATE SET
		  transcript = COALESCE(NULLIF(excluded.transcript, ''), agent_entries.transcript),
		  dir = COALESCE(NULLIF(excluded.dir, ''), agent_entries.dir)
		WHERE (excluded.transcript <> '' AND excluded.transcript <> agent_entries.transcript)
		   OR (excluded.dir <> '' AND excluded.dir <> agent_entries.dir)
	`, kind, conversation.ID, conversation.Transcript, dir)
	return err
}

func (r *AgentEntries) Find(ctx context.Context, kind agents.Kind, conversationID string) (store.AgentEntry, bool, error) {
	entry := store.AgentEntry{Kind: kind, Conversation: agents.Conversation{ID: conversationID}}
	err := r.db.read.QueryRowContext(ctx, `
		SELECT id, transcript, dir FROM agent_entries WHERE kind = ? AND conversation = ?
	`, kind, conversationID).Scan(&entry.ID, &entry.Conversation.Transcript, &entry.Dir)
	if errors.Is(err, sql.ErrNoRows) {
		return store.AgentEntry{}, false, nil
	}
	if err != nil {
		return store.AgentEntry{}, false, err
	}
	return entry, true, nil
}
