package store

import (
	"context"

	"github.com/napisani/muxsy/internal/agents"
)

// AgentEntry is the durable identity of an agent's work on this host.
// The tracker, not this record, knows whether a run is present.
type AgentEntry struct {
	ID           string
	Kind         agents.Kind
	Conversation agents.Conversation
	Dir          string
}

// AgentEntries keeps resumable conversations independently of their panes.
type AgentEntries interface {
	// Remember keeps the entry's ID and any previously known metadata omitted by the report.
	Remember(ctx context.Context, kind agents.Kind, conversation agents.Conversation, dir string) error
	Find(ctx context.Context, kind agents.Kind, conversationID string) (AgentEntry, bool, error)
}
