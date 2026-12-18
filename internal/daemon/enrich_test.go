package daemon_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/napisani/muxsy/internal/vcs"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/daemon/daemontest"
	"github.com/napisani/muxsy/internal/enrich"
	"github.com/napisani/muxsy/internal/enrich/project"
	"github.com/napisani/muxsy/internal/mux/muxtest"
)

func TestALookupIsKeptWithTheSessionAndShownWithItsRow(t *testing.T) {
	backend := muxtest.New(muxtest.Session("$1", "web"), muxtest.Session("$2", "_muxsy_landing"))
	deps := daemontest.Deps(t, backend, nil)
	var mu sync.Mutex
	var reads int
	deps.CheckoutState = func(string) (vcs.State, bool, error) {
		mu.Lock()
		defer mu.Unlock()
		reads++
		return vcs.State{RemoteURL: "git@github.com:napisani/muxsy.git", Line: "s13"}, true, nil
	}
	deps.Enrichers = []enrich.Enricher{project.New()}
	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, deps)
	client := dial(t, paths)
	ctx := context.Background()
	list, err := client.ListSessions(ctx)
	if err != nil || len(list.All) != 1 || list.All[0].Name != "web" {
		t.Fatalf("list=%+v err=%v", list.All, err)
	}
	web := list.All[0]
	result, err := client.EnrichSession(ctx, api.SessionEnrichParams{Host: api.LocalHost, ShortID: web.ShortID, Name: "web"})
	if err != nil || !result.Lookups[0].Applied || result.Metadata.Project != "muxsy" || result.Metadata.Branch != "s13" {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	list, err = client.ListSessions(ctx)
	if err != nil || list.All[0].Metadata.Project != "muxsy" {
		t.Fatalf("the cached project is not on the row: %+v err=%v", list.All, err)
	}
	_, err = client.EnrichSession(ctx, api.SessionEnrichParams{Host: api.LocalHost, ShortID: web.ShortID, Name: "renamed"})
	if !errors.Is(err, api.ErrRenamed) {
		t.Fatalf("a renamed session: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if reads != 1 {
		t.Fatalf("git read %d times", reads)
	}
}

func TestMetadataRefreshPacesLookupsAndRejectsAnotherPass(t *testing.T) {
	backend := muxtest.New(muxtest.Session("$1", "one"), muxtest.Session("$2", "two"))
	deps := daemontest.Deps(t, backend, nil)
	deps.Enrichers = []enrich.Enricher{project.New()}
	started := make(chan time.Time, 2)
	release := make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	deps.CheckoutState = func(id string) (vcs.State, bool, error) {
		started <- time.Now()
		<-release
		if id == "$1" {
			return vcs.State{}, false, errors.New("cannot read checkout")
		}
		return vcs.State{RemoteURL: "git@github.com:example/app.git", Line: "main"}, true, nil
	}
	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, deps)
	client := dial(t, paths)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	var pass api.MetadataRefresh
	go func() {
		var err error
		pass, err = client.RefreshMetadata(ctx)
		done <- err
	}()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	other, err := dial(t, paths).RefreshMetadata(ctx)
	if err != nil || !other.AlreadyRunning || len(other.Sessions) != 0 {
		t.Fatalf("overlapping pass: %+v, %v", other, err)
	}
	first := time.Now()
	unblock()
	if err := <-done; err != nil || len(pass.Sessions) != 2 || pass.Failed != 1 {
		t.Fatalf("pass: %+v, %v", pass, err)
	}
	select {
	case second := <-started:
		if second.Sub(first) < 240*time.Millisecond {
			t.Fatalf("lookups only %s apart", second.Sub(first))
		}
	default:
		t.Fatal("missing second lookup")
	}
}

func TestCachedLookupsAreShownWithoutControlCharacters(t *testing.T) {
	backend := muxtest.New(muxtest.Session("$1", "web"))
	deps := daemontest.Deps(t, backend, nil)
	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, deps)
	client := dial(t, paths)
	ctx := context.Background()
	list, err := client.ListSessions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// Another host's daemon keeps the answers it looked up here.
	params := api.SessionCacheParams{Session: list.All[0].ShortID, Name: "web", Key: api.CachePullRequest, Value: `{"schema":8,"repository":"o/r","branch":"b","found":true,"number":7,"title":"fix\u001b]52;c;x\u0007"}`}
	if err := client.CacheSession(ctx, params); err != nil {
		t.Fatal(err)
	}
	list, err = client.ListSessions(ctx)
	if err != nil || list.All[0].Metadata.PullRequest.Title != "fix]52;c;x" {
		t.Fatalf("title=%q err=%v", list.All[0].Metadata.PullRequest.Title, err)
	}
}

func TestASwitchToAHostNotInTheListIsRefused(t *testing.T) {
	backend := muxtest.New(muxtest.Session("$1", "web"))
	backend.Client = "/dev/ttys004"
	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, daemontest.Deps(t, backend, nil))
	err := dial(t, paths).SwitchSession(context.Background(), api.SessionSwitchParams{Session: "$1", Host: "gone", ShortID: "s1", Name: "web", Caller: api.Caller{Pane: "%1"}})
	if !errors.Is(err, api.ErrUnknownHost) || len(backend.Log()) != 0 {
		t.Fatalf("err=%v operations=%q", err, backend.Log())
	}
}

// A caller in one multiplexer is refused by a daemon watching another, whose
// panes and clients its ids do not name.
func TestACallerOfAnotherMultiplexerIsRefused(t *testing.T) {
	backend := muxtest.New(muxtest.Session("$1", "web"))
	backend.Multiplexer = "tmux"
	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, daemontest.Deps(t, backend, nil))
	err := dial(t, paths).SwitchSession(context.Background(), api.SessionSwitchParams{Session: "$1", Caller: api.Caller{Pane: "block:1", Client: "client:1", Multiplexer: "rex"}})
	var rpcErr *api.Error
	if !errors.As(err, &rpcErr) || rpcErr.Code != api.CodeUnsupported || !strings.Contains(rpcErr.Message, "rex") || len(backend.Log()) != 0 {
		t.Fatalf("err=%v operations=%q", err, backend.Log())
	}
}
