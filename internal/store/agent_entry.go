package store

import (
	"context"
	"time"

	"github.com/napisani/muxsy/internal/agents"
)

// AgentEntry is the durable identity of an agent's work on this host: one
// conversation of one program, across every run that reported it.
// The tracker, not this record, knows whether a run is present.
type AgentEntry struct {
	ID string
	// Short is the agent's ID a person names it by, such as g3.
	Short        string
	Kind         agents.Kind
	Conversation agents.Conversation
	Dir          string
	// Session and SessionName are the session, by short ID, its latest run
	// reported from; Seen is when a run last reported, to the minute.
	Session     string
	SessionName string
	Seen        time.Time
	// Run is the latest run, such as a12, that reported this conversation.
	Run string
	// Pinned is a person's pin, which each new run of the agent takes.
	Pinned bool
	// Initiator and Labels are the first run's, kept for every later run.
	Initiator agents.Initiator
	Labels    agents.Labels
}

// AgentSighting is a run's report of an agent: its conversation, and where
// and when the run was.
type AgentSighting struct {
	Kind         agents.Kind
	Conversation agents.Conversation
	Dir          string
	Session      string
	SessionName  string
	Run          string
	At           time.Time
	// Initiator and Labels are what the run's launch asked for; an entry
	// takes them only when it has none.
	Initiator agents.Initiator
	Labels    agents.Labels
}

// AgentEntries keeps resumable conversations independently of their panes.
type AgentEntries interface {
	// Remember records a sighting and returns its entry. It keeps the
	// entry's IDs and any previously known metadata the sighting omits.
	Remember(ctx context.Context, sighting AgentSighting) (AgentEntry, error)
	Find(ctx context.Context, kind agents.Kind, conversationID string) (AgentEntry, bool, error)
	// Named finds an entry by its short ID.
	Named(ctx context.Context, short string) (AgentEntry, bool, error)
	// Pin keeps a person's pin on the agent short for its later runs.
	Pin(ctx context.Context, short string, pinned bool) error
	// ForRun finds the entry whose latest run is run.
	ForRun(ctx context.Context, run string) (AgentEntry, bool, error)
	// Recent is up to limit entries seen at or after since, newest first,
	// starting after after when it is set: the last entry of the page before.
	Recent(ctx context.Context, since time.Time, after *AgentEntry, limit int) ([]AgentEntry, error)
}
