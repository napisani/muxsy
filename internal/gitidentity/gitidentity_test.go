package gitidentity

import (
	"errors"
	"testing"

	"github.com/napisani/muxsy/internal/vcs"

	"github.com/napisani/muxsy/internal/enrich"
)

type fakeFacts struct {
	facts vcs.State
	ok    bool
	err   error
	calls int
}

func (f *fakeFacts) CheckoutState(string) (vcs.State, bool, error) {
	f.calls++
	return f.facts, f.ok, f.err
}

func TestRepositoryPathSupportsCommonRemoteForms(t *testing.T) {
	for remote, want := range map[string]string{
		"https://github.com/loancrate/loancrate.git": "loancrate/loancrate",
		"ssh://git@github.com/napisani/muxsy.git":    "napisani/muxsy",
		"git@github.com:owner/repository.git":        "owner/repository",
		"not-a-remote":                               "",
	} {
		if got := RepositoryPath(remote); got != want {
			t.Errorf("RepositoryPath(%q)=%q want %q", remote, got, want)
		}
	}
}

func TestReadInterpretsTheCheckout(t *testing.T) {
	cases := []struct {
		name  string
		facts vcs.State
		want  Identity
	}{
		{"plain branch", vcs.State{RemoteURL: "git@github.com:loancrate/loancrate.git", Line: "nick/cache"},
			Identity{Project: "loancrate", Repository: "loancrate/loancrate", Branch: "nick/cache", LookupBranch: "nick/cache"}},
		{"upstream branch renames the lookup", vcs.State{RemoteURL: "git@github.com:o/r.git", Line: "local", UpstreamRemote: "git@github.com:o/r.git", UpstreamRef: "refs/heads/remote-name"},
			Identity{Project: "r", Repository: "o/r", Branch: "local", LookupBranch: "remote-name"}},
		{"branch tracked on a fork", vcs.State{RemoteURL: "git@github.com:o/r.git", Line: "local", UpstreamRemote: "git@github.com:fork/r.git", UpstreamRef: "refs/heads/topic"},
			Identity{Project: "r", Repository: "o/r", Branch: "local", LookupBranch: "fork:topic"}},
		{"pull request ref", vcs.State{RemoteURL: "https://github.com/o/r.git", Line: "local", UpstreamRemote: "https://github.com/up/stream.git", UpstreamRef: "refs/pull/12/head"},
			Identity{Project: "stream", Repository: "up/stream", Branch: "local", LookupBranch: "local", PRNumber: 12}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ok, err := Read(nil, &fakeFacts{facts: c.facts, ok: true}, "$1")
			if err != nil || !ok || got != c.want {
				t.Fatalf("Read() = %+v, %v, %v; want %+v", got, ok, err, c.want)
			}
		})
	}
}

func TestReadReportsNoCheckoutAndFailuresDistinctly(t *testing.T) {
	if _, ok, err := Read(nil, &fakeFacts{}, "$1"); ok || err != nil {
		t.Fatalf("not a checkout: ok=%v err=%v", ok, err)
	}
	if _, ok, err := Read(nil, &fakeFacts{facts: vcs.State{RemoteURL: "git@github.com:o/r.git"}, ok: true}, "$1"); ok || err != nil {
		t.Fatalf("detached head: ok=%v err=%v", ok, err)
	}
	unreachable := errors.New("cannot reach box")
	if _, _, err := Read(nil, &fakeFacts{err: unreachable}, "$1"); !errors.Is(err, unreachable) {
		t.Fatalf("err = %v, want the host failure", err)
	}
	bad := &fakeFacts{facts: vcs.State{RemoteURL: "git@github.com:o/r.git", Line: "b", UpstreamRef: "refs/pull/x/head"}, ok: true}
	if _, ok, err := Read(nil, bad, "$1"); ok || err == nil {
		t.Fatalf("invalid pull request ref: ok=%v err=%v", ok, err)
	}
	unreadable := &fakeFacts{ok: true, err: errors.New("unreadable Git config")}
	if _, ok, err := Read(nil, unreadable, "$1"); ok || err == nil {
		t.Fatalf("unreadable upstream: ok=%v err=%v", ok, err)
	}
}

func TestReadAsksTheHostOncePerLookup(t *testing.T) {
	facts := &fakeFacts{facts: vcs.State{RemoteURL: "git@github.com:o/r.git", Line: "main"}, ok: true}
	once := enrich.NewOnce()
	for range 3 {
		if _, ok, err := Read(once, facts, "$1"); !ok || err != nil {
			t.Fatalf("ok=%v err=%v", ok, err)
		}
	}
	if facts.calls != 1 {
		t.Fatalf("GitFacts ran %d times for one lookup, want 1", facts.calls)
	}
	if _, _, _ = Read(nil, facts, "$1"); facts.calls != 2 {
		t.Fatalf("a nil once must read every time, got %d calls", facts.calls)
	}
}
