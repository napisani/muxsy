package daemon_test

import (
	"context"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/daemon/daemontest"
	"github.com/napisani/muxsy/internal/enrich"
	"github.com/napisani/muxsy/internal/enrich/review"
	"github.com/napisani/muxsy/internal/forge"
	"github.com/napisani/muxsy/internal/forge/forgetest"
	"github.com/napisani/muxsy/internal/vcs"
)

// Work is read when a session is opened and when a turn ends there, and never
// for a session nobody has asked about.
func TestWorkIsReadWhenASessionIsOpenedAndWhenATurnEnds(t *testing.T) {
	t.Parallel()
	merge := forgetest.MergeRequest()
	merge.Base, merge.Head = "release", "abc"
	backend := agentBackend()
	deps := daemontest.Deps(t, backend, nil)
	deps.CheckoutState = func(string) (vcs.State, bool, error) {
		return vcs.State{RemoteURL: forgetest.Remote, Line: "fix", DefaultLine: "main"}, true, nil
	}
	deps.Enrichers = []enrich.Enricher{review.New(forge.Set{&forgetest.Elsewhere{Review: merge}})}
	type question struct{ base, published string }
	asked := make(chan question, 8)
	edits := make(chan int, 1)
	edits <- 0
	deps.Standing = func(_ context.Context, _, base, published string) (vcs.Standing, error) {
		count := <-edits + 1
		edits <- count
		asked <- question{base, published}
		return vcs.Standing{Base: base, Uncommitted: count}, nil
	}
	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, deps)
	client := dial(t, paths)
	row := func() api.Session {
		t.Helper()
		list, err := client.ListSessions(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return list.All[0]
	}
	shown := func(edits int) {
		t.Helper()
		select {
		case got := <-asked:
			if got != (question{"release", "abc"}) {
				t.Fatalf("compared with %+v", got)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("the work was not read")
		}
		for deadline := time.Now().Add(5 * time.Second); row().Metadata.Work.Uncommitted != edits; time.Sleep(5 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("work=%+v, want %d edits", row().Metadata.Work, edits)
			}
		}
	}

	opened := row()
	if opened.Metadata.Work != (api.Work{}) || len(asked) != 0 {
		t.Fatalf("read before anyone asked: %+v", opened.Metadata)
	}
	open := api.SessionEnrichParams{Host: api.LocalHost, ShortID: opened.ShortID, Name: opened.Name}
	if _, err := client.EnrichSession(t.Context(), open); err != nil {
		t.Fatal(err)
	}
	shown(1)
	if got := row().Facets[api.FacetOnlyHere]; len(got) != 1 {
		t.Fatalf("a session with edits is not marked: %v", got)
	}

	// Opening it again at once finds the answer still good.
	if _, err := client.EnrichSession(t.Context(), open); err != nil {
		t.Fatal(err)
	}
	report(t, paths, claudeLine("%$1", "SessionStart", `,"detail":"startup"`),
		claudeLine("%$1", "UserPromptSubmit", `,"turn":"p1"`), claudeLine("%$1", "Stop", `,"turn":"p1"`))
	shown(2)
}

// slowForge answers nothing until its caller gives up.
type slowForge struct{ asked chan struct{} }

func (f slowForge) OfLine(ctx context.Context, _ vcs.State) (forge.Review, error) {
	f.asked <- struct{}{}
	<-ctx.Done()
	return forge.Review{}, ctx.Err()
}

// The daemon also stops while the forge is still being asked, which Serve's
// cleanup waits for.
func TestASlowForgeDoesNotHoldBackTheWork(t *testing.T) {
	t.Parallel()
	deps := daemontest.Deps(t, agentBackend(), nil)
	deps.CheckoutState = func(string) (vcs.State, bool, error) {
		return vcs.State{RemoteURL: forgetest.Remote, Line: "fix", DefaultLine: "main"}, true, nil
	}
	slow := slowForge{asked: make(chan struct{}, 8)}
	deps.Enrichers = []enrich.Enricher{review.New(slow)}
	deps.Standing = func(context.Context, string, string, string) (vcs.Standing, error) {
		return vcs.Standing{Ahead: 1}, nil
	}
	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, deps)
	report(t, paths, claudeLine("%$1", "SessionStart", `,"detail":"startup"`),
		claudeLine("%$1", "UserPromptSubmit", `,"turn":"p1"`), claudeLine("%$1", "Stop", `,"turn":"p1"`))
	select {
	case <-slow.asked:
	case <-time.After(5 * time.Second):
		t.Fatal("the review was not looked up")
	}
	client := dial(t, paths)
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		list, err := client.ListSessions(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if list.All[0].Metadata.Work.Ahead == 1 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the work waits for the forge")
		}
	}
}
