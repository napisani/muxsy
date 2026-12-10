package sqlite_test

import (
	"path/filepath"
	"testing"

	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/store/sqlite"
)

func TestAgentEntriesKeepTheirIdentityAndMetadataAcrossDatabaseReopens(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "muxsy.db")
	db, err := sqlite.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	conversation := agents.Conversation{ID: "abc", Transcript: "/home/dev/old.jsonl"}
	if err := db.AgentEntries().Remember(ctx, "pi", conversation, "/home/dev/project"); err != nil {
		t.Fatal(err)
	}
	first, ok, err := db.AgentEntries().Find(ctx, "pi", conversation.ID)
	if err != nil || !ok || first.ID == "" {
		t.Fatalf("first entry=%+v found=%t err=%v", first, ok, err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := sqlite.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	entries := reopened.AgentEntries()
	if err := entries.Remember(ctx, "pi", agents.Conversation{ID: conversation.ID}, ""); err != nil {
		t.Fatal(err)
	}
	if got, ok, err := entries.Find(ctx, "pi", conversation.ID); err != nil || !ok || got != first {
		t.Fatalf("reopened entry=%+v found=%t err=%v, want %+v", got, ok, err, first)
	}

	conversation.Transcript = "/home/dev/new.jsonl"
	if err := entries.Remember(ctx, "pi", conversation, ""); err != nil {
		t.Fatal(err)
	}
	if got, ok, err := entries.Find(ctx, "pi", conversation.ID); err != nil || !ok || got.ID != first.ID || got.Dir != first.Dir || got.Conversation != conversation {
		t.Fatalf("updated entry=%+v found=%t err=%v", got, ok, err)
	}
	if err := entries.Remember(ctx, "codex", agents.Conversation{ID: conversation.ID}, ""); err != nil {
		t.Fatal(err)
	}
	if got, ok, err := entries.Find(ctx, "codex", conversation.ID); err != nil || !ok || got.ID == first.ID {
		t.Fatalf("other program's entry=%+v found=%t err=%v", got, ok, err)
	}
}
