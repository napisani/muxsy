// Package daemontest runs a daemon over an in-memory multiplexer, wired as
// the real one is but without Lua.
package daemontest

import (
	"context"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/napisani/muxsy/api/apiclient"
	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/delivery"
	"github.com/napisani/muxsy/internal/agents/kinds"
	"github.com/napisani/muxsy/internal/auth"
	"github.com/napisani/muxsy/internal/command"
	"github.com/napisani/muxsy/internal/daemon"
	"github.com/napisani/muxsy/internal/hook"
	"github.com/napisani/muxsy/internal/host"
	"github.com/napisani/muxsy/internal/lifecycle"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/mux/muxtest"
	"github.com/napisani/muxsy/internal/snapshot"
	"github.com/napisani/muxsy/internal/spawn"
	"github.com/napisani/muxsy/internal/store/sqlite"
	"github.com/napisani/muxsy/internal/store/sqlite/sqlitetest"
	"github.com/napisani/muxsy/internal/vcs/git"
	"github.com/napisani/muxsy/internal/worktrees"
)

// Deps serves backend as the local Host, running hooks, with a database in a
// temporary directory.
func Deps(t testing.TB, backend *muxtest.Backend, hooks hook.Runner) daemon.Deps {
	t.Helper()
	return DepsFrom(backend, hooks, sqlitetest.Open(t))
}

// DepsFrom is Deps resuming from db, as a restarted daemon does.
func DepsFrom(backend *muxtest.Backend, hooks hook.Runner, db *sqlite.DB) daemon.Deps {
	logger := slog.New(slog.DiscardHandler)
	ctx := context.Background()
	programs := kinds.All()
	saved, err := db.Agents().Load(ctx)
	if err != nil {
		panicOn(err)
	}
	tracked := agents.NewTracker(programs, saved.Agents, saved.Next, time.Now)
	sessions := daemon.NewSessions(db.Sessions(), backend.Instance(), func() []string { return nil })
	local := host.NewCommandHost(host.Local, noCommands{}, func(command.Runner) mux.Backend { return backend }, git.New(noCommands{}))
	loader := snapshot.NewLocalLoader(sessions.Source(local), logger)
	viewers := daemon.NewViewers(backend, db.Viewers(), logger)
	spawner := &spawn.Spawner{Backend: backend, Programs: programs, Agents: tracked, Find: command.Find}
	names := lifecycle.NewNames(backend)
	spawner.Names = names
	trees := worktrees.New(worktrees.Deps{
		VCS: git.New(command.Local{}), Worktrees: db.Worktrees(), RepoTrust: db.RepoTrust(), Backend: backend, Agents: spawner, Names: names,
		Runner: command.Local{}, Host: "testhost", Logger: logger,
	})
	spawner.Worktrees = trees
	sessionLifecycle := lifecycle.NewManager(lifecycle.Deps{
		Multiplexer: backend, Snapshots: loader, Hooks: hooks, Logger: logger,
		Blocks: sessions, Viewers: viewers, Worktrees: trees, Names: names,
	})
	book, err := daemon.NewStoreBook(ctx, db.Deliveries(), tracked)
	if err != nil {
		panicOn(err)
	}
	deliverer := delivery.New(book, backend, tracked, programs, logger)
	if err := deliverer.Restore(); err != nil {
		panicOn(err)
	}
	spawner.Deliver = deliverer.Enqueue
	return daemon.Deps{
		Deliverer: deliverer,
		Spawner:   spawner,
		Worktrees: trees,
		Backend:   backend, Snapshots: loader, Lifecycle: sessionLifecycle,
		Sessions: sessions, Self: "testhost", Problem: func() string { return "" }, Logger: logger, Version: "test",
		Pairings: auth.New(db.Pairings(), time.Now), Agents: tracked,
		AgentStore: db.Agents(), AgentEntries: db.AgentEntries(), AgentPrograms: programs,
		AutomationStore: db.Automations(), UIStore: db.UISettings(), Pinned: db.PinnedWidgets(), WaitStore: db.Waits(), Audit: db.AuditLog(),
		Viewers: viewers, Windows: daemon.NewWindows(backend, "testhost", Attach), CheckoutState: local.CheckoutState, Standing: local.Standing,
	}
}

// panicOn fails the test that called it: test support is called where no
// testing.TB may fail, such as in a daemon's goroutine.
//
// PANICS: see above; a setup that cannot be made is a test that cannot run.
func panicOn(err error) { panic(err) }

// Attach is the program a test's host window runs: nothing does, so a test
// registers the window's client itself.
func Attach(peer host.Name, _, id string) ([]string, error) {
	return []string{"attach", string(peer), id}, nil
}

// noCommands refuses the commands a hook or Enricher would run.
type noCommands struct{}

func (noCommands) Run(context.Context, string, ...string) ([]byte, error) {
	return nil, command.ErrUnreachable
}

// Build makes a Server from deps, for daemon.Run.
func Build(deps daemon.Deps) func() (*daemon.Server, error) {
	return func() (*daemon.Server, error) { return daemon.New(deps), nil }
}

// ShortPaths is a runtime directory under /tmp: a test's own temporary
// directory can exceed the socket path limit on macOS.
func ShortPaths(t testing.TB) apiclient.Paths {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "mxd")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return apiclient.Paths{Dir: dir + "/run"}
}

// Serve runs a daemon on paths until the test ends, returning once it
// answers.
func Serve(t testing.TB, paths apiclient.Paths, deps daemon.Deps) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- daemon.Run(ctx, paths, Build(deps)) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("daemon: %v", err)
		}
	})
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if _, err := apiclient.FetchHello(context.Background(), paths.Socket()); err == nil {
			return
		}
	}
	t.Fatal("the daemon did not listen")
}
