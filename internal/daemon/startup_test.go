package daemon_test

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/daemon/daemontest"
	"github.com/napisani/muxsy/internal/mux/muxtest"
	"github.com/napisani/muxsy/internal/restore"
	"github.com/napisani/muxsy/internal/store/sqlite/sqlitetest"
)

// slowLayouts holds the first look at the saved layout until released.
type slowLayouts struct {
	restore.Snapshots
	release chan struct{}
	pinned  atomic.Bool
}

func (l *slowLayouts) Current(ctx context.Context) (restore.Saved, bool, error) {
	<-l.release
	return l.Snapshots.Current(ctx)
}

func (l *slowLayouts) Pin(ctx context.Context) error {
	l.pinned.Store(true)
	return l.Snapshots.Pin(ctx)
}

// On a busy machine saving the layout takes seconds. A starting daemon
// answers before it, and discarding the last run's layout still finds it.
func TestAStartingDaemonAnswersBeforeItSavesTheLayout(t *testing.T) {
	backend := muxtest.New(muxtest.Session("$1", "alpha"))
	backend.Supports.BootID, backend.Boot = true, "second"
	db := sqlitetest.Open(t)
	layouts := &slowLayouts{Snapshots: db.Layouts(), release: make(chan struct{})}
	release := sync.OnceFunc(func() { close(layouts.release) })
	saved := restore.Saved{BootID: "first", TakenAt: time.Now().Add(-time.Hour), Sessions: []restore.SavedSession{{Name: "lost"}}}
	if err := db.Layouts().Save(t.Context(), saved); err != nil {
		t.Fatal(err)
	}
	deps := daemontest.DepsFrom(backend, nil, db)
	deps.Layouts = layouts
	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, deps)
	t.Cleanup(release)
	list, err := dial(t, paths).ListSessions(t.Context())
	if err != nil || len(list.All) != 1 {
		t.Fatalf("list=%+v err=%v", list, err)
	}
	if layouts.pinned.Load() {
		t.Fatal("the layout was looked at before the daemon answered")
	}
	client := dial(t, paths)
	discarded := make(chan error, 1)
	go func() {
		discarded <- client.Call(context.Background(), api.MethodRestoreDiscard, api.RestoreDiscardParams{}, nil)
	}()
	select {
	case err := <-discarded:
		t.Fatalf("discarded before the last run's layout was known: %v", err)
	case <-time.After(200 * time.Millisecond):
	}
	release()
	if err := <-discarded; err != nil {
		t.Fatal(err)
	}
	if _, kept, err := db.Layouts().Previous(t.Context()); err != nil || kept || !layouts.pinned.Load() {
		t.Fatalf("after discarding: kept=%v pinned=%v err=%v", kept, layouts.pinned.Load(), err)
	}
}
