package daemon

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/store"
	"github.com/napisani/muxsy/internal/store/sqlite"
)

// A caller that gives up while another decision holds the gate stops
// waiting, and acts on nothing once the gate opens.
func TestACallerThatGivesUpStopsWaitingForTheGate(t *testing.T) {
	c := &continuity{gate: make(chan struct{}, 1)}
	release, err := c.hold(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	waiting, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := c.hold(waiting); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("a caller waited past its deadline: %v", err)
	}
	release()
	again, err := c.hold(context.Background())
	if err != nil {
		t.Fatalf("the gate stayed shut: %v", err)
	}
	again()
}

// A selective stopped list finds matches however many newer identities
// come before them.
func TestASelectiveStoppedListReadsTheWholeWindow(t *testing.T) {
	ctx := t.Context()
	db, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	entries := db.AgentEntries()
	now := time.Now()
	old, err := entries.Remember(ctx, store.AgentSighting{
		Kind: "pi", Conversation: agents.Conversation{ID: "old"}, At: now.Add(-time.Hour), Labels: agents.Labels{"job": "x"},
	})
	if err != nil {
		t.Fatal(err)
	}
	for index := range 2*stoppedPage + 7 {
		if _, err := entries.Remember(ctx, store.AgentSighting{Kind: "pi", Conversation: agents.Conversation{ID: fmt.Sprint(index)}, At: now}); err != nil {
			t.Fatal(err)
		}
	}
	c := &continuity{entries: entries}
	got, err := c.stopped(ctx, &api.Selector{Labels: map[string]string{"job": "x"}})
	if err != nil || len(got) != 1 || got[0].Short != old.Short {
		t.Fatalf("stopped job=x: %+v err=%v", got, err)
	}
	if all, err := c.stopped(ctx, nil); err != nil || len(all) != api.StoppedLimit {
		t.Fatalf("unfiltered: %d err=%v", len(all), err)
	}
}
