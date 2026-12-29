package github

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/napisani/muxsy/internal/forge"
	"github.com/napisani/muxsy/internal/vcs"
)

type commandCall struct {
	name string
	args []string
}

type fakeRunner struct {
	outputs     [][]byte
	outputErrs  []error
	outputCalls []commandCall
}

func (runner *fakeRunner) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	index := len(runner.outputCalls)
	runner.outputCalls = append(runner.outputCalls, commandCall{name: name, args: append([]string(nil), args...)})
	var output []byte
	if index < len(runner.outputs) {
		output = runner.outputs[index]
	}
	var err error
	if index < len(runner.outputErrs) {
		err = runner.outputErrs[index]
	}
	return output, err
}

func onBranch(line string) vcs.State {
	return vcs.State{RemoteURL: "https://github.com/owner/repo.git", Line: line, DefaultLine: "main"}
}

func TestFindPullRequestUsesGhCLIAndParsesEnrichment(t *testing.T) {
	runner := &fakeRunner{outputs: [][]byte{
		[]byte(`[{"number":42,"title":"Fix cache","url":"https://example.test/42","state":"OPEN","isDraft":true,"reviewDecision":"APPROVED","statusCheckRollup":[{"status":"COMPLETED","conclusion":"SUCCESS"}],"headRefName":"feature-b","headRefOid":"abc","baseRefName":"feature-a"}]`),
		[]byte(`[{"number":41,"url":"https://example.test/41","headRefName":"feature-a","baseRefName":"main"},{"number":42,"headRefName":"feature-b","baseRefName":"feature-a"},{"number":43,"url":"https://example.test/43","headRefName":"feature-c","baseRefName":"feature-b"},{"number":44,"headRefName":"feature-d","baseRefName":"feature-c"}]`),
		[]byte(`{"data":{"repository":{"pullRequest":{"reviewThreads":{"nodes":[{"isResolved":false},{"isResolved":true},{"isResolved":false}]}}}}}`),
	}}
	pr, err := New(runner).OfLine(t.Context(), onBranch("feature-b"))
	if err != nil {
		t.Fatal(err)
	}
	if pr.ID != "42" || pr.Label != "#42" || pr.Noun != "pull request" || pr.State != forge.Draft || pr.Checks != forge.ChecksPassing || pr.Verdict != forge.Approved || pr.Base != "feature-a" || pr.Head != "abc" || pr.Comments != 2 || *pr.Stack != (forge.Stack{
		Position: 2, Total: 4, Root: "41", Below: forge.Link{Label: "#41", URL: "https://example.test/41"}, Above: forge.Link{Label: "#43", URL: "https://example.test/43"},
	}) {
		t.Fatalf("pull request=%#v", pr)
	}
	wantPrimary := []string{"pr", "list", "--repo", "github.com/owner/repo", "--head", "feature-b", "--state", "all", "--limit", "100", "--json", "number,title,url,state,isDraft,reviewDecision,statusCheckRollup,headRefName,headRefOid,baseRefName,headRepositoryOwner,isCrossRepository"}
	wantStack := []string{"pr", "list", "--repo", "github.com/owner/repo", "--state", "open", "--limit", "1000", "--json", "number,headRefName,baseRefName,url"}
	if len(runner.outputCalls) != 3 || runner.outputCalls[0].name != "gh" || !reflect.DeepEqual(runner.outputCalls[0].args, wantPrimary) || !reflect.DeepEqual(runner.outputCalls[1].args, wantStack) {
		t.Fatalf("commands=%#v", runner.outputCalls)
	}
}

func TestFindPullRequestByNumberDoesNotInferFromHeadBranch(t *testing.T) {
	runner := &fakeRunner{outputs: [][]byte{
		[]byte(`{"number":12,"title":"Fork review","url":"https://github.com/o/r/pull/12","state":"OPEN","headRefName":"reused","baseRefName":"parent"}`),
		[]byte(`[]`),
	}}
	pr, err := New(runner).OfLine(t.Context(), vcs.State{RemoteURL: "https://github.com/o/r.git", Line: "reused", UpstreamRemote: "https://github.com/o/r.git", UpstreamRef: "refs/pull/12/head"})
	if err != nil || pr.ID != "12" {
		t.Fatalf("pr=%+v err=%v", pr, err)
	}
	want := []string{"pr", "view", "12", "--repo", "github.com/o/r", "--json", "number,title,url,state,isDraft,reviewDecision,statusCheckRollup,headRefName,headRefOid,baseRefName"}
	if !reflect.DeepEqual(runner.outputCalls[0].args, want) {
		t.Fatalf("args=%v", runner.outputCalls[0].args)
	}
}

func TestStackPosition(t *testing.T) {
	relations := []relation{
		{Number: 1, Head: "feature-a", Base: "main"},
		{Number: 2, Head: "feature-b", Base: "feature-a"},
		{Number: 3, Head: "feature-c", Base: "feature-b"},
		{Number: 4, Head: "unrelated", Base: "main"},
	}
	if stack := stackOf(relations[1], relations); stack == nil || *stack != (forge.Stack{Position: 2, Total: 3, Root: "1", Below: forge.Link{Label: "#1"}, Above: forge.Link{Label: "#3"}}) {
		t.Fatalf("stack=%+v", stack)
	}
	if stack := stackOf(relations[3], relations); stack != nil {
		t.Fatalf("unrelated: %+v", stack)
	}
}

func TestAggregateChecks(t *testing.T) {
	for _, test := range []struct {
		name    string
		checks  []checkRollup
		want    forge.Checks
		failing []string
	}{
		{name: "none", want: forge.NoChecks},
		{
			name:   "passing",
			checks: []checkRollup{{Conclusion: "SUCCESS"}, {State: "SUCCESS"}},
			want:   forge.ChecksPassing,
		},
		{
			name:   "pending",
			checks: []checkRollup{{Conclusion: "SUCCESS"}, {Status: "IN_PROGRESS"}},
			want:   forge.ChecksPending,
		},
		{
			name:    "failing takes precedence",
			checks:  []checkRollup{{Status: "IN_PROGRESS"}, {Name: "unit", Conclusion: "FAILURE"}, {Context: "deploy", State: "ERROR"}, {Name: "unit", Conclusion: "FAILURE"}, {Name: "lint", Conclusion: "SUCCESS"}},
			want:    forge.ChecksFailing,
			failing: []string{"deploy", "unit"},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got, failing := checksOf(test.checks); got != test.want || !reflect.DeepEqual(failing, test.failing) {
				t.Fatalf("status=%q failing=%q, want %q %q", got, failing, test.want, test.failing)
			}
		})
	}
}

func TestReviewStatus(t *testing.T) {
	for input, want := range map[string]forge.Verdict{
		"":                  forge.NoVerdict,
		"REVIEW_REQUIRED":   forge.ReviewNeeded,
		"APPROVED":          forge.Approved,
		"CHANGES_REQUESTED": forge.ChangesRequested,
	} {
		if got := verdictOf(input); got != want {
			t.Errorf("verdictOf(%q)=%q want=%q", input, got, want)
		}
	}
}

func TestFindPullRequestReturnsCoreMetadataWhenStackLookupFails(t *testing.T) {
	runner := &fakeRunner{
		outputs:    [][]byte{[]byte(`[{"number":42,"title":"Fix cache","state":"OPEN","headRefName":"feature","baseRefName":"main"}]`)},
		outputErrs: []error{nil, errors.New("offline")},
	}
	pr, err := New(runner).OfLine(t.Context(), onBranch("feature"))
	if err != nil || pr.ID != "42" || pr.Stack != nil {
		t.Fatalf("pull request=%#v err=%v", pr, err)
	}
}

func TestFindPullRequestReturnsEmptyWhenBranchHasNone(t *testing.T) {
	pr, err := New(&fakeRunner{outputs: [][]byte{[]byte(`[]`)}}).OfLine(t.Context(), onBranch("feature"))
	if err != nil || pr.Found() {
		t.Fatalf("pull request=%#v err=%v", pr, err)
	}
}

func TestFindPullRequestWrapsCommandAndDecodeErrors(t *testing.T) {
	for _, runner := range []*fakeRunner{
		{outputErrs: []error{errors.New("offline")}},
		{outputs: [][]byte{[]byte(`not json`)}},
	} {
		if _, err := New(runner).OfLine(t.Context(), onBranch("feature")); err == nil {
			t.Fatal("error was ignored")
		}
	}
}

// What GitHub says is asked for by owner and name alone, so a repository of
// the same name on another server must never reach it.
func TestARemoteIsReadWithItsServer(t *testing.T) {
	t.Setenv("GH_HOST", "github.acme.example")
	forge := New(nil)
	for remote, want := range map[string]struct {
		path string
		owns bool
	}{
		"https://github.com/loancrate/loancrate.git": {"loancrate/loancrate", true},
		"ssh://git@github.com/napisani/muxsy.git":    {"napisani/muxsy", true},
		"git@github.com:owner/repository.git":        {"owner/repository", true},
		"git@github.com-work:owner/repository.git":   {"owner/repository", true},
		"https://github.acme.example/o/r":            {"o/r", true},
		"https://gitlab.com/loancrate/loancrate.git": {"loancrate/loancrate", false},
		"git@notgithub.com:o/r.git":                  {"o/r", false},
		"https://github.com.evil.example/o/r":        {"o/r", false},
		"/srv/git/o/r.git":                           {"", false},
		"not-a-remote":                               {"", false},
	} {
		if got := repositoryOf(remote).path; got != want.path || forge.Owns(remote) != want.owns {
			t.Errorf("%s: path %q, owned %v; want %+v", remote, got, forge.Owns(remote), want)
		}
	}
}

func TestWhatALineTracks(t *testing.T) {
	const origin = "git@github.com:o/r.git"
	for name, test := range map[string]struct {
		line vcs.State
		want tracked
	}{
		"plain branch":       {vcs.State{RemoteURL: origin, Line: "nick/cache"}, tracked{repository: repositoryOf(origin), branch: "nick/cache"}},
		"renamed upstream":   {vcs.State{RemoteURL: origin, Line: "local", UpstreamRemote: origin, UpstreamLine: "remote-name"}, tracked{repository: repositoryOf(origin), branch: "remote-name"}},
		"a fork's branch":    {vcs.State{RemoteURL: origin, Line: "local", UpstreamRemote: "git@github.com:fork/r.git", UpstreamLine: "topic"}, tracked{repository: repositoryOf(origin), branch: "topic", fork: "fork"}},
		"a pull request":     {vcs.State{RemoteURL: origin, Line: "local", UpstreamRemote: "https://github.com/up/stream.git", UpstreamRef: "refs/pull/12/head"}, tracked{repository: repositoryOf("https://github.com/up/stream.git"), branch: "local", number: 12}},
		"the default branch": {vcs.State{RemoteURL: origin, Line: "main", DefaultLine: "main"}, tracked{repository: repositoryOf(origin), branch: "main", onDefault: true}},
	} {
		if got, ok, err := trackedOf(test.line); err != nil || !ok || got != test.want {
			t.Errorf("%s: %+v %v %v, want %+v", name, got, ok, err, test.want)
		}
	}
	if _, ok, err := trackedOf(vcs.State{RemoteURL: origin, Line: "b", UpstreamRef: "refs/pull/x/head"}); ok || err == nil {
		t.Errorf("an invalid ref was read: %v", err)
	}
}

func TestParseReadsANumberOrThisRepositorysAddress(t *testing.T) {
	const remote = "https://github.com/org/app.git"
	for text, want := range map[string]string{
		"17": "17", "#17": "17", "https://github.com/org/app/pull/17": "17", "https://github.com/ORG/app/pull/17/files": "17",
		"0": "", "https://github.com/other/app/pull/17": "", "https://github.com/org/app/issues/17": "", "https://gitlab.com/org/app/pull/17": "", "http://github.com/org/app/pull/17": "",
	} {
		if got, err := New(nil).Parse(text, remote); got != want || (err == nil) != (want != "") {
			t.Errorf("Parse(%q) = %q, %v; want %q", text, got, err, want)
		}
	}
}

func TestAForksHeadIsFetchedAsItsParentIs(t *testing.T) {
	const answer = `{"number":7,"headRefName":"topic","baseRefName":"main","isCrossRepository":true,"headRepositoryOwner":{"login":"friend"},"headRepository":{"name":"app"}}`
	for remote, want := range map[string]string{
		"git@github.com:org/app.git":       "git@github.com:friend/app.git",
		"git@github.com-work:org/app.git":  "git@github.com-work:friend/app.git",
		"https://github.com/org/app.git":   "https://github.com/friend/app.git",
		"ssh://git@github.com/org/app.git": "ssh://git@github.com/friend/app.git",
	} {
		head, err := New(&fakeRunner{outputs: [][]byte{[]byte(answer)}}).Head(t.Context(), remote, "7")
		if err != nil || head.RemoteURL != want || !head.Fork || head.LocalLine() != "friend-topic" || head.Ref != "refs/pull/7/head" || head.Name != "pull request #7" {
			t.Errorf("%s: %+v %v", remote, head, err)
		}
	}
}
