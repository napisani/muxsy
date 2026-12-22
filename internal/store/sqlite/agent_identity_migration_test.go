package sqlite

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/store"
)

// Entries remembered before agents had short IDs get them in order, and new
// ones continue the count.
func TestRememberedAgentsGetShortIDsWhenTheSchemaAddsThem(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "muxsy.db")
	writer, err := sql.Open("sqlite", dsn(path, true))
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	scripts, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Exec(fmt.Sprintf("PRAGMA application_id = %d", applicationID)); err != nil {
		t.Fatal(err)
	}
	if err := (&DB{path: path, write: writer}).apply(ctx, scripts[:5]); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Exec(`
		INSERT INTO agent_entries (id, kind, conversation, dir) VALUES ('aa', 'pi', 'one', '/a'), ('bb', 'claude', 'two', '/b');
	`); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	upgraded := openAt(t, path)
	entries := upgraded.AgentEntries()
	for short, conversation := range map[string]string{"g1": "one", "g2": "two"} {
		if entry, ok, err := entries.Named(ctx, short); err != nil || !ok || entry.Conversation.ID != conversation {
			t.Errorf("%s=%+v found=%t err=%v", short, entry, ok, err)
		}
	}
	if refused, err := entries.Remember(ctx, store.AgentSighting{Kind: "codex"}); err == nil {
		t.Fatalf("an entry without a conversation was kept: %+v", refused)
	}
	next, err := entries.Remember(ctx, store.AgentSighting{Kind: "codex", Conversation: agents.Conversation{ID: "three"}})
	if err != nil || next.Short != "g3" {
		t.Fatalf("next=%+v err=%v", next, err)
	}
}
