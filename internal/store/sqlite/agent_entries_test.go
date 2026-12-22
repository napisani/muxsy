package sqlite_test

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/store"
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
	at := time.UnixMilli(1_800_000_000_000)
	conversation := agents.Conversation{ID: "abc", Transcript: "/home/dev/old.jsonl"}
	first, err := db.AgentEntries().Remember(ctx, store.AgentSighting{
		Kind: "pi", Conversation: conversation, Dir: "/home/dev/project", Session: "s4", SessionName: "app", At: at,
	})
	if err != nil || first.ID == "" || first.Short != "g1" || first.Session != "s4" || !first.Seen.Equal(at) {
		t.Fatalf("first entry=%+v err=%v", first, err)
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
	soon := at.Add(10 * time.Second)
	if got, err := entries.Remember(ctx, store.AgentSighting{Kind: "pi", Conversation: agents.Conversation{ID: conversation.ID}, At: soon}); err != nil ||
		got.ID != first.ID || got.Short != first.Short || got.Dir != first.Dir || got.Conversation != conversation || got.SessionName != "app" || !got.Seen.Equal(at) {
		t.Fatalf("a report omitting metadata within a minute changed the entry: %+v err=%v", got, err)
	}

	later := at.Add(2 * time.Minute)
	conversation.Transcript = "/home/dev/new.jsonl"
	moved, err := entries.Remember(ctx, store.AgentSighting{Kind: "pi", Conversation: conversation, Session: "s9", SessionName: "review", At: later})
	if err != nil || moved.Short != "g1" || moved.Dir != first.Dir || moved.Conversation != conversation || moved.Session != "s9" || !moved.Seen.Equal(later) {
		t.Fatalf("updated entry=%+v err=%v", moved, err)
	}
	if got, ok, err := entries.Named(ctx, "g1"); err != nil || !ok || got.Conversation != conversation {
		t.Fatalf("named g1=%+v found=%t err=%v", got, ok, err)
	}
	other, err := entries.Remember(ctx, store.AgentSighting{Kind: "codex", Conversation: agents.Conversation{ID: conversation.ID}, At: at})
	if err != nil || other.ID == first.ID || other.Short != "g2" {
		t.Fatalf("other program's entry=%+v err=%v", other, err)
	}
	recent, err := entries.Recent(ctx, at.Add(time.Minute), 10)
	if err != nil || len(recent) != 1 || recent[0].Short != "g1" {
		t.Fatalf("recent=%+v err=%v", recent, err)
	}
	if all, err := entries.Recent(ctx, time.Time{}, 1); err != nil || len(all) != 1 || all[0].Short != "g1" {
		t.Fatalf("newest one=%+v err=%v", all, err)
	}
	if err := entries.Pin(ctx, "g1", true); err != nil {
		t.Fatal(err)
	}
	if pinned, err := entries.Remember(ctx, store.AgentSighting{Kind: "pi", Conversation: conversation, Run: "a7", At: later}); err != nil || !pinned.Pinned || pinned.Run != "a7" {
		t.Fatalf("pinned=%+v err=%v", pinned, err)
	}
	if byRun, ok, err := entries.ForRun(ctx, "a7"); err != nil || !ok || byRun.Short != "g1" {
		t.Fatalf("for run a7=%+v found=%t err=%v", byRun, ok, err)
	}
	if _, ok, err := entries.Named(ctx, "g9"); err != nil || ok {
		t.Fatalf("an unknown agent was found: %t %v", ok, err)
	}
}
