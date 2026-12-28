package config

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/napisani/muxsy/internal/command"
	"github.com/napisani/muxsy/internal/hook"
	"github.com/napisani/muxsy/internal/host"
	"github.com/napisani/muxsy/internal/lifecycle"
	"github.com/napisani/muxsy/internal/snapshot"
)

// gateRunner blocks every command until the test opens the gate.
type gateRunner struct {
	started chan struct{}
	gate    chan struct{}
}

func (r gateRunner) Run(context.Context, string, ...string) ([]byte, error) {
	r.started <- struct{}{}
	<-r.gate
	return nil, nil
}

func newLive(t *testing.T, runner command.Runner, lua string) (*Live, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "init.lua")
	write(t, path, lua)
	return NewLive(path, Deps{
		Runner: func(host.Name) (command.Runner, error) { return runner, nil },
		Logger: slog.New(slog.DiscardHandler), Events: testEvents, Settings: testSettings,
	}), path
}

// write replaces the file with a modification time that differs from the
// last write, as an editor's save would.
func write(t *testing.T, path, lua string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(lua), 0o644); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Duration(len(lua)) * time.Second)
	if err := os.Chtimes(path, later, later); err != nil {
		t.Fatal(err)
	}
}

const hideScratch = `on("session.listing", function(ev) return ev.session.name ~= "scratch" end)`

func shown(live *Live) []bool {
	var listed []bool
	for _, result := range snapshot.Listing.Fire(live, snapshot.Session{Name: "main"}, snapshot.Session{Name: "scratch"}) {
		listed = append(listed, result.Veto == "")
	}
	return listed
}

func TestAnEditIsLoadedAndABrokenOneKeepsTheLastGoodConfig(t *testing.T) {
	live, path := newLive(t, nil, hideScratch)
	if got := shown(live); !got[0] || got[1] || live.Problem() != "" {
		t.Fatalf("shown=%v problem=%q", got, live.Problem())
	}
	if live.Reload() {
		t.Fatal("reloaded an unchanged file")
	}

	write(t, path, `on("session.listing", function(ev) return true)`)
	if !live.Reload() {
		t.Fatal("missed an edit")
	}
	if problem := live.Problem(); !strings.Contains(problem, "init.lua") || !strings.Contains(problem, "still in use") {
		t.Fatalf("problem=%q", problem)
	}
	if got := shown(live); got[1] {
		t.Fatal("the broken edit replaced the last good config")
	}

	write(t, path, `on("session.listing", function(ev) return true end)`)
	live.Reload()
	if got := shown(live); !got[1] || live.Problem() != "" {
		t.Fatalf("fixed edit: shown=%v problem=%q", got, live.Problem())
	}

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	live.Reload()
	if got := shown(live); !got[0] || !got[1] || live.Problem() != "" {
		t.Fatalf("removed file: shown=%v problem=%q", got, live.Problem())
	}
}

func TestABrokenFileAtStartIsAProblemWithNoConfig(t *testing.T) {
	live, _ := newLive(t, nil, "this is not lua")
	if live.Problem() == "" || strings.Contains(live.Problem(), "still in use") {
		t.Fatalf("problem=%q", live.Problem())
	}
	if result := fire(live, lifecycle.SessionRemoving, subject()); result.Veto != "" {
		t.Fatalf("result=%+v", result)
	}
}

func TestAHookRunningDuringAReloadFinishesOnItsEngine(t *testing.T) {
	runner := gateRunner{started: make(chan struct{}), gate: make(chan struct{})}
	live, path := newLive(t, runner, `
		on("session.removing", function(ev)
			run_command(ev.host, {"wait"})
			return false, "old config"
		end, {mode = "blocking"})`)
	finished := make(chan hook.Result, 1)
	go func() { finished <- fire(live, lifecycle.SessionRemoving, subject()) }()
	<-runner.started

	write(t, path, `on("session.removing", function() return false, "new config" end, {mode = "blocking"})`)
	if !live.Reload() {
		t.Fatal("missed an edit")
	}
	close(runner.gate)
	if result := <-finished; result.Veto != "old config" {
		t.Fatalf("running hook result=%+v", result)
	}
	if result := fire(live, lifecycle.SessionRemoving, subject()); result.Veto != "new config" {
		t.Fatalf("next hook result=%+v", result)
	}
}

func TestWatchReloadsAnEdit(t *testing.T) {
	live, path := newLive(t, nil, hideScratch)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	reloads := make(chan struct{}, 4)
	go live.Watch(ctx, 10*time.Millisecond, func() { reloads <- struct{}{} })
	write(t, path, `on("session.listing", function(ev) return true end)`)
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if shown(live)[1] {
			<-reloads
			return
		}
	}
	t.Fatal("the edit was not loaded")
}

func TestWatchFollowsAtomicSavesThroughASymlink(t *testing.T) {
	live, path := newLive(t, nil, hideScratch)
	source := filepath.Join(t.TempDir(), "declarations.lua")
	if err := os.Rename(path, source); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(source, path); err != nil {
		t.Fatal(err)
	}
	events := make(chan struct{}, 2)
	go live.Watch(t.Context(), time.Hour, func() { events <- struct{}{} })
	for _, lua := range []string{"-- edit", hideScratch} {
		replacement := source + ".tmp"
		write(t, replacement, lua)
		if err := os.Rename(replacement, source); err != nil {
			t.Fatal(err)
		}
		select {
		case <-events:
			if got := shown(live); got[1] != (lua != hideScratch) {
				t.Fatalf("shown=%v", got)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("waited for fallback poll instead of a file notification")
		}
	}
}

func TestAnUnreadableFileIsRetriedUntilItCanBeRead(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root reads any file")
	}
	live, path := newLive(t, nil, hideScratch)
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(path, later, later); err != nil {
		t.Fatal(err)
	}
	live.Reload()
	if live.Problem() == "" || !shown(live)[0] || shown(live)[1] {
		t.Fatalf("unreadable: problem=%q shown=%v", live.Problem(), shown(live))
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	if !live.Reload() || live.Problem() != "" {
		t.Fatalf("readable again: problem=%q", live.Problem())
	}
}
