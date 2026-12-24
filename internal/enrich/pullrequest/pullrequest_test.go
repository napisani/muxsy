package pullrequest

import (
	"errors"
	"testing"
	"time"

	"github.com/napisani/muxsy/internal/vcs"

	"github.com/napisani/muxsy/internal/enrich"
	"github.com/napisani/muxsy/internal/enrich/enrichtest"
	"github.com/napisani/muxsy/internal/enrich/project"
	"github.com/napisani/muxsy/internal/github"
	"github.com/napisani/muxsy/internal/metadata"
	"github.com/napisani/muxsy/internal/snapshot"
)

// fakeFinder is GitHub: it answers every search with pullRequest and records
// what it was asked.
type fakeFinder struct {
	pullRequest github.PullRequest
	err         error
	calls       int
	repo        string
	branch      string
	number      int
}

func (f *fakeFinder) FindPullRequest(repository, branch string) (github.PullRequest, error) {
	f.calls++
	f.repo, f.branch = repository, branch
	return f.pullRequest, f.err
}

func (f *fakeFinder) FindPullRequestByNumber(repository string, number int) (github.PullRequest, error) {
	f.calls++
	f.repo, f.number = repository, number
	return f.pullRequest, f.err
}

var fixedNow = time.Date(2026, 9, 5, 12, 0, 0, 0, time.UTC)

func fixture(facts vcs.State, finder *fakeFinder) (*Enricher, *enrichtest.Host) {
	h := enrichtest.NewHost(facts)
	e := New(finder)
	e.now = func() time.Time { return fixedNow }
	return e, h
}

func facts(remote, branch string) vcs.State {
	return vcs.State{RemoteURL: remote, Line: branch}
}

func seed(h *enrichtest.Host, record metadata.Record) {
	_ = metadata.SaveRecord(h, "$1", record)
}

func lookup(e *Enricher, h *enrichtest.Host, force bool) (enrich.Enrichment, error) {
	return e.Enrich(enrich.Input{Host: h, Session: enrichtest.Row("$1"), Force: force})
}

// pullRequestOf is the pull request the Enrichment writes into a bare row.
func pullRequestOf(enrichment enrich.Enrichment) github.PullRequest {
	row := enrichtest.Row("$1")
	if enrichment.Apply != nil {
		enrichment.Apply(&row)
	}
	return row.Metadata.PullRequest
}

func TestAGitPullRequestRefDoesNotReuseAnotherPRCache(t *testing.T) {
	finder := &fakeFinder{pullRequest: github.PullRequest{Found: true, Number: 12}}
	e, h := fixture(vcs.State{RemoteURL: "https://github.com/o/r.git", Line: "local-name", UpstreamRemote: "https://github.com/o/r.git", UpstreamRef: "refs/pull/12/head"}, finder)
	h.Options[metadata.Key("category")] = "Parked"
	enrichment, err := lookup(e, h, false)
	if err != nil || pullRequestOf(enrichment).Number != 12 || finder.number != 12 || finder.repo != "o/r" || finder.branch != "" {
		t.Fatalf("enrichment=%+v finder=%+v err=%v", enrichment, finder, err)
	}
	if h.Options[metadata.Key("category")] != "Parked" {
		t.Fatalf("enriching mutated the category: %v", h.Options)
	}
	h.Facts.UpstreamRef = "refs/pull/13/head"
	finder.pullRequest.Number = 13
	enrichment, err = lookup(e, h, false)
	if err != nil || pullRequestOf(enrichment).Number != 13 || finder.calls != 2 {
		t.Fatalf("enrichment=%+v calls=%d err=%v", enrichment, finder.calls, err)
	}
	h.FactsErr = errors.New("unreadable Git config")
	enrichment, err = lookup(e, h, false)
	if err == nil || enrichment.State != enrich.Failed || pullRequestOf(enrichment).Found || finder.calls != 2 {
		t.Fatalf("invalid tracking guessed a PR: %+v %v", enrichment, err)
	}
}

func TestTheDefaultBranchHasNoPullRequest(t *testing.T) {
	finder := &fakeFinder{pullRequest: github.PullRequest{Found: true, Number: 7, State: "CLOSED"}}
	on := facts("git@github.com:o/r.git", "trunk")
	on.DefaultLine = "trunk"
	e, h := fixture(on, finder)
	seed(h, metadata.Record{Schema: metadata.CacheSchema - 1, Repository: "o/r", Branch: "trunk", LookupBranch: "trunk", CheckedAt: fixedNow, Found: true, Number: 7})
	enrichment, err := lookup(e, h, false)
	if err != nil || enrichment.State != enrich.Absent || pullRequestOf(enrichment).Found || finder.calls != 0 {
		t.Fatalf("enrichment=%+v calls=%d err=%v", enrichment, finder.calls, err)
	}
	if cached, ok := metadata.LoadRecord(h, "$1"); !ok || cached.Found {
		t.Fatalf("the next launch would show it again: %+v", cached)
	}
	h.Facts.Line = "feature"
	if enrichment, err := lookup(e, h, false); err != nil || pullRequestOf(enrichment).Number != 7 {
		t.Fatalf("a branch off it: %+v %v", enrichment, err)
	}
	h.Facts.Line, h.Facts.UpstreamRemote, h.Facts.UpstreamRef = "trunk", "https://github.com/o/r.git", "refs/pull/7/head"
	if enrichment, err := lookup(e, h, false); err != nil || pullRequestOf(enrichment).Number != 7 || finder.calls != 2 {
		t.Fatalf("a checkout of the pull request itself: %+v %v", enrichment, err)
	}
}

func TestEnrichDiscoversTheIdentityAndCachesTheCompleteAnswer(t *testing.T) {
	finder := &fakeFinder{pullRequest: github.PullRequest{Found: true, Number: 42, Title: "Fix cache", URL: "https://example.test/42", State: "OPEN"}}
	e, h := fixture(facts("git@github.com:loancrate/loancrate.git", "nick/cache-lifecycle"), finder)
	enrichment, err := e.Enrich(enrich.Input{Host: h, Session: enrichtest.Row("$2")})
	if err != nil || enrichment.State != enrich.Present || pullRequestOf(enrichment) != finder.pullRequest {
		t.Fatalf("enrichment=%+v err=%v", enrichment, err)
	}
	cached, ok := metadata.LoadRecord(h, "$2")
	if !ok || cached.Repository != "loancrate/loancrate" || cached.Branch != "nick/cache-lifecycle" || cached.CheckedAt != fixedNow {
		t.Fatalf("cached=%#v ok=%v", cached, ok)
	}
	if finder.repo != "loancrate/loancrate" || finder.branch != "nick/cache-lifecycle" {
		t.Fatalf("GitHub was asked for %q %q", finder.repo, finder.branch)
	}
}

func TestEnrichAddsNoProjectOrBranch(t *testing.T) {
	e, h := fixture(facts("git@github.com:o/r.git", "feature"), &fakeFinder{pullRequest: github.PullRequest{Found: true, Number: 1}})
	enrichment, _ := lookup(e, h, false)
	row := enrichtest.Row("$1")
	row.Metadata = metadata.Result{Project: "kept", Branch: "kept-branch"}
	enrichment.Apply(&row)
	if row.Metadata.Project != "kept" || row.Metadata.Branch != "kept-branch" || row.Metadata.PullRequest.Number != 1 {
		t.Fatalf("metadata=%+v: this Enricher owns the pull request only", row.Metadata)
	}
}

func TestEnrichCachesPositiveAndNegativeResultsWithinTheTTL(t *testing.T) {
	for _, test := range []struct {
		name        string
		pullRequest github.PullRequest
		want        enrich.State
	}{
		{"found", github.PullRequest{Found: true, Number: 1, Title: "Fix picker", URL: "https://example.test/1", State: "OPEN"}, enrich.Present},
		{"missing", github.PullRequest{}, enrich.Absent},
	} {
		t.Run(test.name, func(t *testing.T) {
			finder := &fakeFinder{pullRequest: test.pullRequest}
			e, h := fixture(facts("git@github.com:o/r.git", "feature"), finder)
			first, err := lookup(e, h, false)
			if err != nil || first.State != test.want {
				t.Fatalf("first=%+v err=%v", first, err)
			}
			second, _ := lookup(e, h, false)
			if finder.calls != 1 || second.State != test.want {
				t.Fatalf("calls=%d second=%+v", finder.calls, second)
			}
		})
	}
}

func TestEnrichRefreshesExpiredChangedAndForcedCaches(t *testing.T) {
	for _, test := range []struct {
		name   string
		cached metadata.Record
		remote string
		branch string
		force  bool
	}{
		{"expired", metadata.Record{Schema: metadata.CacheSchema, Repository: "o/r", Branch: "old", CheckedAt: fixedNow.Add(-16 * time.Minute)}, "git@github.com:o/r.git", "old", false},
		{"branch changed", metadata.Record{Schema: metadata.CacheSchema, Repository: "o/r", Branch: "old", CheckedAt: fixedNow}, "git@github.com:o/r.git", "new", false},
		{"repository changed", metadata.Record{Schema: metadata.CacheSchema, Repository: "o/old", Branch: "main", CheckedAt: fixedNow}, "git@github.com:o/new.git", "main", false},
		{"schema changed", metadata.Record{Schema: metadata.CacheSchema - 1, Repository: "o/r", Branch: "feature", CheckedAt: fixedNow}, "git@github.com:o/r.git", "feature", false},
		{"forced", metadata.Record{Schema: metadata.CacheSchema, Repository: "o/r", Branch: "feature", CheckedAt: fixedNow, Found: true, Number: 10}, "git@github.com:o/r.git", "feature", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			finder := &fakeFinder{}
			e, h := fixture(facts(test.remote, test.branch), finder)
			seed(h, test.cached)
			enrichment, err := lookup(e, h, test.force)
			if err != nil || finder.calls != 1 || pullRequestOf(enrichment).Found || enrichment.State != enrich.Absent {
				t.Fatalf("enrichment=%+v calls=%d err=%v", enrichment, finder.calls, err)
			}
		})
	}
}

func TestEnrichPreservesPullRequestStatusAndStack(t *testing.T) {
	for _, test := range []struct {
		name  string
		state string
		draft bool
	}{
		{name: "open", state: "OPEN"},
		{
			name:  "draft",
			state: "OPEN",
			draft: true,
		},
		{name: "merged", state: "MERGED"},
		{name: "closed", state: "CLOSED"},
	} {
		t.Run(test.name, func(t *testing.T) {
			finder := &fakeFinder{pullRequest: github.PullRequest{
				Found: true, Number: 7, Title: "Status", URL: "https://example.test/7",
				State: test.state, Draft: test.draft,
				Checks: github.ChecksPassing, Review: github.ReviewApproved,
				StackPosition: 2, StackTotal: 4, StackRoot: 5,
			}}
			e, h := fixture(facts("git@github.com:o/r.git", "feature"), finder)
			enrichment, err := lookup(e, h, false)
			if err != nil || pullRequestOf(enrichment) != finder.pullRequest {
				t.Fatalf("pull request=%#v err=%v", pullRequestOf(enrichment), err)
			}
		})
	}
}

func TestEnrichKeepsAMatchingCachedAnswerAsStaleWhenGitHubFails(t *testing.T) {
	finder := &fakeFinder{err: errors.New("offline")}
	e, h := fixture(facts("git@github.com:o/r.git", "feature"), finder)
	seed(h, metadata.Record{Schema: metadata.CacheSchema - 1, Repository: "o/r", Branch: "feature", CheckedAt: fixedNow.Add(-time.Hour), Found: true, Number: 10})
	enrichment, err := lookup(e, h, false)
	if err == nil || enrichment.State != enrich.Stale || pullRequestOf(enrichment).Number != 10 {
		t.Fatalf("enrichment=%+v err=%v", enrichment, err)
	}
	seed(h, metadata.Record{Schema: metadata.CacheSchema, Repository: "o/other", Branch: "feature", CheckedAt: fixedNow.Add(-time.Hour), Found: true, Number: 11})
	enrichment, err = lookup(e, h, false)
	if err == nil || enrichment.State != enrich.Failed || pullRequestOf(enrichment).Found {
		t.Fatalf("a cache for another identity must not stand in: %+v err=%v", enrichment, err)
	}
}

func TestEnrichRetainsTheCachedAnswerWhenThereIsNoGitIdentity(t *testing.T) {
	finder := &fakeFinder{}
	e, h := fixture(vcs.State{}, finder)
	h.FactsOK = false
	seed(h, metadata.Record{Schema: metadata.CacheSchema, Repository: "o/r", Branch: "feature", Found: true, Number: 10})
	enrichment, err := lookup(e, h, false)
	if err != nil || enrichment.State != enrich.Present || pullRequestOf(enrichment).Number != 10 || finder.calls != 0 {
		t.Fatalf("enrichment=%+v calls=%d err=%v", enrichment, finder.calls, err)
	}
	delete(h.Options, metadata.PRKey)
	enrichment, err = lookup(e, h, false)
	if err != nil || enrichment.State != enrich.Absent || enrichment.Apply != nil {
		t.Fatalf("nothing cached: %+v err=%v", enrichment, err)
	}
}

func TestACacheWriteFailureIsAWarningThatDoesNotHideTheAnswer(t *testing.T) {
	finder := &fakeFinder{pullRequest: github.PullRequest{Found: true, Number: 12}}
	e, h := fixture(facts("git@github.com:o/r.git", "main"), finder)
	h.SetErr = errors.New("tmux failed")
	enrichment, err := lookup(e, h, false)
	if !errors.Is(err, h.SetErr) || enrichment.State != enrich.Present || pullRequestOf(enrichment).Number != 12 {
		t.Fatalf("enrichment=%+v err=%v", enrichment, err)
	}
}

func TestEnrichReportsAnUnreachableHostInsteadOfNoCheckout(t *testing.T) {
	unreachable := errors.New("cannot reach supermicro")
	finder := &fakeFinder{}
	e, h := fixture(vcs.State{}, finder)
	h.FactsErr = unreachable
	enrichment, err := e.Enrich(enrich.Input{Host: h, Session: snapshot.Session{Host: "supermicro", ID: "$3"}})
	if !errors.Is(err, unreachable) || enrichment.State != enrich.Failed || finder.calls != 0 {
		t.Fatalf("enrichment=%+v err=%v gh calls=%d", enrichment, err, finder.calls)
	}
}

func TestTheTitleOfAnotherHostsPullRequestHasNoControlCharacters(t *testing.T) {
	finder := &fakeFinder{pullRequest: github.PullRequest{Found: true, Number: 1, Title: "fix\x1b[2Jit"}}
	e, h := fixture(facts("git@github.com:o/r.git", "feature"), finder)
	enrichment, _ := lookup(e, h, false)
	if got := pullRequestOf(enrichment).Title; got != "fix[2Jit" {
		t.Fatalf("title=%q", got)
	}
}

func TestTheProjectAndPullRequestEnrichersReadTheCheckoutOnceBetweenThem(t *testing.T) {
	finder := &fakeFinder{pullRequest: github.PullRequest{Found: true, Number: 3}}
	h := enrichtest.NewHost(facts("git@github.com:o/r.git", "feature"))
	input := enrich.Input{Host: h, Session: enrichtest.Row("$1"), Once: enrich.NewOnce()}

	if _, err := project.New().Enrich(input); err != nil {
		t.Fatal(err)
	}
	if _, err := New(finder).Enrich(input); err != nil {
		t.Fatal(err)
	}
	if h.FactsCalls != 1 {
		t.Fatalf("the Git state was read %d times for one lookup, want 1", h.FactsCalls)
	}

	// A new lookup reads it again.
	input.Once = enrich.NewOnce()
	if _, err := New(finder).Enrich(input); err != nil {
		t.Fatal(err)
	}
	if h.FactsCalls != 2 {
		t.Fatalf("reads after a second lookup = %d, want 2", h.FactsCalls)
	}
}

func TestAFailedLookupForAChangedIdentityClearsThePullRequestInsteadOfKeepingTheOldOne(t *testing.T) {
	finder := &fakeFinder{err: errors.New("offline")}
	e, h := fixture(facts("git@github.com:o/r.git", "new-branch"), finder)
	// The cache is for the branch the Session used to be on.
	seed(h, metadata.Record{Schema: metadata.CacheSchema, Repository: "o/r", Branch: "old-branch", CheckedAt: fixedNow, Found: true, Number: 9, URL: "https://example.test/9"})

	enrichment, err := lookup(e, h, true)
	if err == nil || enrichment.State != enrich.Failed {
		t.Fatalf("enrichment=%+v err=%v, want a failure", enrichment, err)
	}
	apply := enrichment.Apply
	if apply == nil {
		t.Fatal("Apply is nil, so the Core would restore the old branch's pull request")
	}
	row := enrichtest.Row("$1")
	row.Metadata.PullRequest = github.PullRequest{Found: true, Number: 9, URL: "https://example.test/9"}
	apply(&row)
	if row.Metadata.PullRequest.Found || row.Metadata.PullRequest.URL != "" {
		t.Fatalf("the old branch's pull request survived: %+v", row.Metadata.PullRequest)
	}
}

func TestAFailedLookupForTheSameIdentityStillKeepsTheCachedAnswer(t *testing.T) {
	finder := &fakeFinder{err: errors.New("offline")}
	e, h := fixture(facts("git@github.com:o/r.git", "feature"), finder)
	seed(h, metadata.Record{Schema: metadata.CacheSchema, Repository: "o/r", Branch: "feature", CheckedAt: fixedNow.Add(-time.Hour), Found: true, Number: 10})
	enrichment, err := lookup(e, h, false)
	if err == nil || enrichment.State != enrich.Stale || pullRequestOf(enrichment).Number != 10 {
		t.Fatalf("enrichment=%+v err=%v", enrichment, err)
	}
}
