package sqlite_test

import (
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/store"
	"github.com/napisani/muxsy/internal/store/sqlite"
)

// Paging through recent entries visits each once, newest first, even when
// several were seen in the same millisecond.
func TestRecentEntriesPageWithoutGapsOrRepeats(t *testing.T) {
	ctx := t.Context()
	db, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "muxsy.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	entries := db.AgentEntries()
	at := time.UnixMilli(1_800_000_000_000)
	for index := range 7 {
		seen := at.Add(time.Duration(index/2) * time.Minute)
		if _, err := entries.Remember(ctx, store.AgentSighting{Kind: "pi", Conversation: agents.Conversation{ID: fmt.Sprint(index)}, At: seen}); err != nil {
			t.Fatal(err)
		}
	}
	var visited []string
	var after *store.AgentEntry
	for {
		page, err := entries.Recent(ctx, at, after, 3)
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range page {
			visited = append(visited, entry.Short)
		}
		if len(page) < 3 {
			break
		}
		after = &page[len(page)-1]
	}
	if want := []string{"g7", "g6", "g5", "g4", "g3", "g2", "g1"}; !slices.Equal(visited, want) {
		t.Fatalf("visited %v, want %v", visited, want)
	}
}

// An entry keeps the initiator and labels of the run that first reported it;
// a later run's launch fills them in only when the entry had none.
func TestAnAgentEntryKeepsItsFirstInitiatorAndLabels(t *testing.T) {
	ctx := t.Context()
	db, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "muxsy.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	entries := db.AgentEntries()
	at := time.UnixMilli(1_800_000_000_000)
	lead := agents.Initiator{Kind: agents.ByAgent, ID: "g9"}
	first, err := entries.Remember(ctx, store.AgentSighting{
		Kind: "pi", Conversation: agents.Conversation{ID: "abc"}, At: at, Initiator: lead, Labels: agents.Labels{"job": "x"},
	})
	if err != nil || first.Initiator != lead || first.Labels["job"] != "x" {
		t.Fatalf("first=%+v err=%v", first, err)
	}
	again, err := entries.Remember(ctx, store.AgentSighting{
		Kind: "pi", Conversation: agents.Conversation{ID: "abc"}, At: at.Add(time.Hour),
		Initiator: agents.Initiator{Kind: agents.ByPerson}, Labels: agents.Labels{"job": "y"},
	})
	if err != nil || again.Initiator != lead || len(again.Labels) != 1 || again.Labels["job"] != "x" {
		t.Fatalf("a later run replaced the initiator or labels: %+v err=%v", again, err)
	}
	if named, _, err := entries.Named(ctx, first.Short); err != nil || named.Initiator != lead || named.Labels["job"] != "x" {
		t.Fatalf("named=%+v err=%v", named, err)
	}

	bare, err := entries.Remember(ctx, store.AgentSighting{Kind: "pi", Conversation: agents.Conversation{ID: "def"}, At: at})
	if err != nil || bare.Initiator != (agents.Initiator{}) || bare.Labels != nil {
		t.Fatalf("bare=%+v err=%v", bare, err)
	}
	filled, err := entries.Remember(ctx, store.AgentSighting{
		Kind: "pi", Conversation: agents.Conversation{ID: "def"}, At: at, Initiator: lead, Labels: agents.Labels{"role": "worker"},
	})
	if err != nil || filled.Initiator != lead || filled.Labels["role"] != "worker" {
		t.Fatalf("an entry without an origin did not take one: %+v err=%v", filled, err)
	}
}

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
	recent, err := entries.Recent(ctx, at.Add(time.Minute), nil, 10)
	if err != nil || len(recent) != 1 || recent[0].Short != "g1" {
		t.Fatalf("recent=%+v err=%v", recent, err)
	}
	if all, err := entries.Recent(ctx, time.Time{}, nil, 1); err != nil || len(all) != 1 || all[0].Short != "g1" {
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
