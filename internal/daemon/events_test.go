package daemon_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
	"github.com/napisani/muxsy/internal/daemon"
	"github.com/napisani/muxsy/internal/daemon/daemontest"
	"github.com/napisani/muxsy/internal/mux/muxtest"
)

// next waits for the next event, failing the test after a second.
func next(t *testing.T, subscription *apiclient.Subscription) api.Event {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	event, err := subscription.Next(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return event
}

func TestASubscriberSeesNumberedChangesSoonAfterANotify(t *testing.T) {
	backend := muxtest.New(muxtest.Session("$1", "alpha"))
	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, daemontest.Deps(t, backend, nil))
	ctx := context.Background()
	result, subscription, err := dial(t, paths).Subscribe(ctx, api.SubscribeParams{})
	if err != nil || result.List == nil || len(result.List.All) != 1 {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	alpha := result.List.All[0].ShortID

	backend.SetSessions(muxtest.Session("$1", "alpha"), muxtest.Session("$2", "beta"))
	started := time.Now()
	if err := apiclient.Notify(ctx, paths.Socket()); err != nil {
		t.Fatal(err)
	}
	added := next(t, subscription)
	if added.Type != api.EventSessionAdded || added.Session.Name != "beta" || added.Seq != result.Seq+1 {
		t.Fatalf("event=%+v", added)
	}
	if elapsed := time.Since(started); elapsed > 300*time.Millisecond {
		t.Fatalf("the change arrived after %s", elapsed)
	}

	backend.SetSessions(muxtest.Session("$2", "beta"))
	_ = apiclient.Notify(ctx, paths.Socket())
	if removed := next(t, subscription); removed.Type != api.EventSessionRemoved || removed.Session.ShortID != alpha || removed.Seq != added.Seq+1 {
		t.Fatalf("event=%+v", removed)
	}
}

func TestAnActionRefreshesWithoutAHook(t *testing.T) {
	backend := muxtest.New(muxtest.Session("$1", "alpha"))
	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, daemontest.Deps(t, backend, nil))
	client := dial(t, paths)
	ctx := context.Background()
	_, subscription, err := client.Subscribe(ctx, api.SubscribeParams{})
	if err != nil {
		t.Fatal(err)
	}
	if err := dial(t, paths).SetSession(ctx, api.SessionSetParams{Session: "alpha", Setting: "category", Value: "PR"}); err != nil {
		t.Fatal(err)
	}
	if changed := next(t, subscription); changed.Type != api.EventSessionChanged || changed.Session.Category != "PR" {
		t.Fatalf("event=%+v", changed)
	}
}

func TestThePollCatchesWhatNoHookReports(t *testing.T) {
	backend := muxtest.New(muxtest.Session("$1", "alpha"))
	deps := daemontest.Deps(t, backend, nil)
	deps.PollInterval = func() time.Duration { return 50 * time.Millisecond }
	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, deps)
	_, subscription, err := dial(t, paths).Subscribe(context.Background(), api.SubscribeParams{})
	if err != nil {
		t.Fatal(err)
	}
	backend.SetSessions(muxtest.Session("$1", "alpha"), muxtest.Session("$2", "beta"))
	added := next(t, subscription)
	if added.Type != api.EventSessionAdded || added.Session.Name != "beta" {
		t.Fatalf("event=%+v", added)
	}
	backend.SetSessions(muxtest.Session("$1", "alpha"))
	if removed := next(t, subscription); removed.Type != api.EventSessionRemoved || removed.Session.Host != added.Session.Host || removed.Session.ShortID != added.Session.ShortID {
		t.Fatalf("poll didn't remove beta: %+v", removed)
	}
}

func TestResumingReplaysOnlyTheMissedEvents(t *testing.T) {
	backend := muxtest.New(muxtest.Session("$1", "alpha"))
	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, daemontest.Deps(t, backend, nil))
	ctx := context.Background()
	first, subscription, err := dial(t, paths).Subscribe(ctx, api.SubscribeParams{})
	if err != nil {
		t.Fatal(err)
	}
	backend.SetSessions(muxtest.Session("$1", "alpha"), muxtest.Session("$2", "beta"))
	_ = apiclient.Notify(ctx, paths.Socket())
	seen := next(t, subscription)
	backend.SetSessions(muxtest.Session("$1", "alpha"), muxtest.Session("$2", "beta"), muxtest.Session("$3", "gamma"))
	_ = apiclient.Notify(ctx, paths.Socket())
	missed := next(t, subscription)

	resumed, _, err := dial(t, paths).Subscribe(ctx, api.SubscribeParams{After: seen.Seq, Generation: first.Generation})
	if err != nil || resumed.List != nil || len(resumed.Events) != 1 || resumed.Events[0].Seq != missed.Seq || resumed.Seq != missed.Seq {
		t.Fatalf("resumed=%+v err=%v", resumed, err)
	}
	mirror := apiclient.NewMirror(*first.List, first.Seq)
	mirror.Apply(seen)
	for _, event := range resumed.Events {
		mirror.Apply(event)
	}
	if len(mirror.List().Visible()) != 3 {
		t.Fatalf("mirror=%+v", mirror.List().All)
	}

	stale, _, err := dial(t, paths).Subscribe(ctx, api.SubscribeParams{After: missed.Seq + 100, Generation: first.Generation})
	if err != nil || stale.List == nil || len(stale.List.All) != 3 || len(stale.Events) != 0 {
		t.Fatalf("an unknown number did not get a snapshot: %+v err=%v", stale, err)
	}
}

func TestHooksFollowTheServerAcrossRestarts(t *testing.T) {
	backend := muxtest.New(muxtest.Session("$1", "alpha"))
	backend.Supports.Events, backend.Supports.BootID = true, true
	deps := daemontest.Deps(t, backend, nil)
	deps.PollInterval = func() time.Duration { return 20 * time.Millisecond }
	deps.NotifyCommand = func(socket string) []string { return []string{"/bin/muxsy", "internal", "notify", socket} }
	paths := daemontest.ShortPaths(t)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- daemon.Run(ctx, paths, daemontest.Build(deps)) }()
	waitFor := func(what string, ok func() bool) {
		t.Helper()
		for deadline := time.Now().Add(3 * time.Second); !ok(); time.Sleep(10 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("%s; operations=%q", what, backend.Log())
			}
		}
	}
	notifies := func() int {
		count := 0
		for _, operation := range backend.Log() {
			if strings.HasPrefix(operation, "notify ") {
				count++
			}
		}
		return count
	}

	// No server runs yet, so there is nothing to install hooks in.
	time.Sleep(100 * time.Millisecond)
	if backend.Notified() != 0 {
		t.Fatal("hooks were installed with no server")
	}
	backend.SetBoot("100:1")
	waitFor("hooks were not installed once a server started", func() bool { return backend.Notified() == 1 })
	backend.SetBoot("200:2")
	waitFor("hooks were not installed in the restarted server", func() bool { return notifies() == 2 })
	// The old server's hooks are removed, not left beside the new ones.
	waitFor("the old server's hooks were left installed", func() bool { return backend.Notified() == 1 })
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if backend.Notified() != 0 {
		t.Fatalf("hooks left installed: %q", backend.Notifiers)
	}
}
