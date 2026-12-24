package daemon

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/kinds"
	"github.com/napisani/muxsy/internal/restore"
	"github.com/napisani/muxsy/internal/store"
	"github.com/napisani/muxsy/internal/store/sqlite"
)

func TestRestoreResolvesOnlyThePinnedConversationAndRefusesALiveRun(t *testing.T) {
	ctx := t.Context()
	db, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	conversation := agents.Conversation{ID: "pair", Transcript: "/saved/transcript"}
	entries := db.AgentEntries()
	if _, err := entries.Remember(ctx, store.AgentSighting{Kind: "pi", Conversation: conversation, Dir: "/checkout"}); err != nil {
		t.Fatal(err)
	}
	tracker := agents.NewTracker(kinds.All(), nil, 0, time.Now)
	server := &Server{deps: Deps{Agents: tracker, AgentEntries: entries}}
	server.continuity = server.newContinuity()
	pane := restore.SavedAgent{Kind: "pi", Conversation: "pair"}
	if got, err := server.restoreConversation(ctx, pane); err != nil || got != conversation {
		t.Fatalf("resolved %+v: %v", got, err)
	}
	conflict := pane
	conflict.Transcript = "/different"
	if _, err := server.restoreConversation(ctx, conflict); err == nil {
		t.Fatal("disagreeing transcripts accepted")
	}
	tracker.Observe(agents.Event{Agent: "pi", Pane: "%1", Session: "pair", PID: os.Getpid(), Event: "session_start"})
	if _, err := server.restoreConversation(ctx, pane); err == nil {
		t.Fatal("live conversation accepted")
	}
}
