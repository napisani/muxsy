package daemon

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/snapshot"
	"github.com/napisani/muxsy/internal/vcs"
)

func TestDiffContextRequiresALocalPerson(t *testing.T) {
	s := &Server{}
	for _, test := range []struct {
		name string
		ctx  context.Context
	}{
		{name: "no local provenance", ctx: t.Context()},
		{name: "network", ctx: context.WithValue(context.WithValue(t.Context(), peerKey{}, []int{1}), connectionKey{}, 1)},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := s.sessionDiffContext(test.ctx, api.SessionDiffParams{})
			var refused *api.Error
			if !errors.As(err, &refused) || refused.Code != api.CodeForbidden {
				t.Fatalf("diff context was not denied: %v", err)
			}
		})
	}
}

func TestDiffAgentNeverSubstitutesAnotherRun(t *testing.T) {
	pi := agents.Agent{ID: "a1", Pane: "%1", Kind: "pi", Session: "chosen", PID: 12, State: agents.Settled}
	other := agents.Agent{ID: "a2", Pane: "%2", Kind: "pi", Session: "other", PID: 13, State: agents.Settled}
	if got, ok := diffAgent([]agents.Agent{other, pi}, api.SessionDiffParams{Pane: "%1", Agent: "a1"}); !ok || got.Session != "chosen" {
		t.Fatalf("the chosen run was not returned: %+v, %v", got, ok)
	}
	for _, test := range []struct {
		name   string
		params api.SessionDiffParams
		runs   []agents.Agent
	}{
		{
			name:   "run belongs to another pane",
			params: api.SessionDiffParams{Pane: "%1", Agent: "a2"},
			runs:   []agents.Agent{other, pi},
		},
		{
			name:   "selected run disappeared",
			params: api.SessionDiffParams{Pane: "%2", Agent: "missing"},
			runs:   []agents.Agent{other},
		},
		{
			name:   "recovered run hasn't reported yet",
			params: api.SessionDiffParams{Pane: "%1"},
			runs:   []agents.Agent{{ID: "a1", Pane: "%1", Session: "saved", PID: 12, Restored: true}},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, ok := diffAgent(test.runs, test.params); ok {
				t.Fatal("unverified agent was associated with the diff")
			}
		})
	}
}

type reviewSource struct {
	current vcs.Baseline
	read    vcs.Range
}

func (s *reviewSource) Root(context.Context, string) (string, error) {
	return s.current.Root, nil
}

func (s *reviewSource) Current(context.Context, string) (vcs.Baseline, error) {
	return s.current, nil
}

func (s *reviewSource) Diff(_ context.Context, versions vcs.Range, _ vcs.DiffQuery) (vcs.Diff, error) {
	s.read = versions
	return vcs.Diff{}, nil
}

func TestComparisonReadsStayOnTheOpeningHostAndBase(t *testing.T) {
	here, owner, _, _ := linked(api.Current)
	panes := []snapshot.Pane{{ID: "%1", Dir: "/repo"}, {ID: "%2", Dir: "/repo"}}
	sessions := fakeSnapshots{All: []snapshot.Session{{ID: "$1", ShortID: "s1", Windows: []snapshot.Window{{Panes: panes}}}}}
	original := vcs.Baseline{Root: "/repo", Version: "original"}
	source := &reviewSource{current: original}
	owner.deps.Snapshots, here.deps.Snapshots = sessions, sessions
	owner.deps.Reviews, here.deps.Reviews = source, source
	open := api.SessionChangesParams{Host: "supermicro", Session: "s1", Pane: "%1", Comparison: "worktree"}
	read := func(p api.SessionChangesParams) api.Review {
		t.Helper()
		answer, err := call(here, api.MethodSessionChanges, p)
		got, ok := answer.(api.SessionChanges)
		if err != nil || !ok || got.Review == nil || got.Review.Handle == "" || got.Review.Key == "" {
			t.Fatalf("read: %+v, %v", answer, err)
		}
		return *got.Review
	}
	first, second := read(open), read(open)
	want := api.Review{Handle: first.Handle, Key: first.Key, Comparison: "worktree", Before: original.Version, Live: true}
	if first != want || first.Handle == second.Handle || first.Key != second.Key {
		t.Fatalf("review identity: %+v, %+v", first, second)
	}
	source.current.Version = "new"
	panes[0].Dir = "/repo/src"
	next := open
	next.Comparison, next.Handle, next.Path, next.FullContext = "", first.Handle, "file", true
	if got := read(next); got != first || source.read != (vcs.Range{Base: original, Live: true}) {
		t.Fatalf("follow-up drifted: %+v %+v", got, source.read)
	}
	if got := read(open); got.Key == first.Key || source.read != (vcs.Range{Base: source.current, Live: true}) {
		t.Fatalf("refresh reused a stale base: %+v", got)
	}

	reject := func(p api.SessionChangesParams) {
		t.Helper()
		source.read = vcs.Range{}
		_, err := call(here, api.MethodSessionChanges, p)
		if err == nil || source.read != (vcs.Range{}) {
			t.Fatalf("read outside comparison scope: %+v, %v", p, err)
		}
	}
	bad := next
	bad.Host = "local"
	reject(bad)
	bad = next
	bad.Pane = "%2"
	reject(bad)
	bad = next
	bad.Comparison = "worktree"
	reject(bad)
	bad = open
	bad.Comparison = "unknown"
	reject(bad)
	panes[0].Dead = true
	reject(next)
	panes[0].Dead = false
	source.current.Root = "/elsewhere"
	reject(next)
	source.current.Root = "/repo"
	restarted := New(owner.deps)
	if _, err := restarted.sessionChanges(t.Context(), next); err == nil || !strings.Contains(strings.ToLower(err.Error()), "refresh") {
		t.Fatalf("restart did not ask for refresh: %v", err)
	}
}

func TestReviewEvictionKeepsActiveHandles(t *testing.T) {
	var cache reviewCache
	scope := reviewScope{pane: "%1"}
	cache.add(openReview{scope: scope, info: api.Review{Handle: "active"}})
	cache.add(openReview{scope: scope, info: api.Review{Handle: "idle"}})
	for range maxReviews - 2 {
		cache.add(openReview{})
	}
	cache.lookup(scope, "active")
	cache.add(openReview{})
	if _, ok := cache.lookup(scope, "idle"); ok {
		t.Fatal("an idle review outlived eviction")
	}
	if _, ok := cache.lookup(scope, "active"); !ok {
		t.Fatal("active review was evicted")
	}
}

func TestWorktreeOnlyPeerRejectsPullRequestSelections(t *testing.T) {
	here, _, _, sent := linked(api.Protocol{Major: 3, Minor: 27})
	for _, mode := range []string{api.ComparePublished, api.CompareEverything} {
		p := api.SessionChangesParams{Host: "supermicro", Comparison: mode}
		var rpcErr *api.Error
		if _, err := call(here, api.MethodSessionChanges, p); !errors.As(err, &rpcErr) || rpcErr.Code != api.CodeUnsupported || len(*sent) != 0 {
			t.Fatalf("mode=%s sent=%v err=%v", mode, *sent, err)
		}
	}
}

func TestAnOldPeerCannotIgnoreAComparison(t *testing.T) {
	here, _, _, sent := linked(api.Protocol{Major: 3, Minor: 26})
	for _, p := range []api.SessionChangesParams{{Comparison: "worktree"}, {Handle: "opaque", FullContext: true}} {
		p.Host = "supermicro"
		var rpcErr *api.Error
		if _, err := call(here, api.MethodSessionChanges, p); !errors.As(err, &rpcErr) || rpcErr.Code != api.CodeUnsupported || len(*sent) != 0 {
			t.Fatalf("comparison: sent=%v err=%v", *sent, err)
		}
	}
	if (api.SessionChangesParams{}).RequiredProtocol().Minor != 18 || (api.SessionChangesParams{FullContext: true}).RequiredProtocol().Minor != 24 {
		t.Fatal("legacy worktree reads require a new daemon")
	}
}
