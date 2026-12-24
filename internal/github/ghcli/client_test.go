package ghcli

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/napisani/muxsy/internal/github"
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

func TestFindPullRequestUsesGhCLIAndParsesEnrichment(t *testing.T) {
	runner := &fakeRunner{outputs: [][]byte{
		[]byte(`[{"number":42,"title":"Fix cache","url":"https://example.test/42","state":"OPEN","isDraft":true,"reviewDecision":"APPROVED","statusCheckRollup":[{"status":"COMPLETED","conclusion":"SUCCESS"}],"headRefName":"feature-b","baseRefName":"feature-a"}]`),
		[]byte(`[{"number":41,"headRefName":"feature-a","baseRefName":"main"},{"number":42,"headRefName":"feature-b","baseRefName":"feature-a"},{"number":43,"headRefName":"feature-c","baseRefName":"feature-b"},{"number":44,"headRefName":"feature-d","baseRefName":"feature-c"}]`),
	}}
	pr, err := New(runner).FindPullRequest("owner/repo", "feature-b")
	if err != nil {
		t.Fatal(err)
	}
	if !pr.Found || pr.Number != 42 || pr.State != "OPEN" || !pr.Draft || pr.Checks != github.ChecksPassing || pr.Review != github.ReviewApproved || pr.StackPosition != 2 || pr.StackTotal != 4 || pr.StackRoot != 41 {
		t.Fatalf("pull request=%#v", pr)
	}
	wantPrimary := []string{"pr", "list", "--repo", "owner/repo", "--head", "feature-b", "--state", "all", "--limit", "100", "--json", "number,title,url,state,isDraft,reviewDecision,statusCheckRollup,headRefName,baseRefName,headRepositoryOwner"}
	wantStack := []string{"pr", "list", "--repo", "owner/repo", "--state", "open", "--limit", "1000", "--json", "number,headRefName,baseRefName"}
	if len(runner.outputCalls) != 2 || runner.outputCalls[0].name != "gh" || !reflect.DeepEqual(runner.outputCalls[0].args, wantPrimary) || !reflect.DeepEqual(runner.outputCalls[1].args, wantStack) {
		t.Fatalf("commands=%#v", runner.outputCalls)
	}
}

func TestFindPullRequestByNumberDoesNotInferFromHeadBranch(t *testing.T) {
	runner := &fakeRunner{outputs: [][]byte{
		[]byte(`{"number":12,"title":"Fork review","url":"https://github.com/o/r/pull/12","state":"OPEN","headRefName":"reused","baseRefName":"parent"}`),
		[]byte(`[]`),
	}}
	pr, err := New(runner).FindPullRequestByNumber("github.com/o/r", 12)
	if err != nil || !pr.Found || pr.Number != 12 {
		t.Fatalf("pr=%+v err=%v", pr, err)
	}
	want := []string{"pr", "view", "12", "--repo", "github.com/o/r", "--json", "number,title,url,state,isDraft,reviewDecision,statusCheckRollup,headRefName,baseRefName"}
	if !reflect.DeepEqual(runner.outputCalls[0].args, want) {
		t.Fatalf("args=%v", runner.outputCalls[0].args)
	}
}

func TestStackPosition(t *testing.T) {
	relations := []pullRequestRelation{
		{Number: 1, Head: "feature-a", Base: "main"},
		{Number: 2, Head: "feature-b", Base: "feature-a"},
		{Number: 3, Head: "feature-c", Base: "feature-b"},
		{Number: 4, Head: "unrelated", Base: "main"},
	}
	position, total, root := stackPosition(relations[1], relations)
	if position != 2 || total != 3 || root != 1 {
		t.Fatalf("position=%d total=%d root=%d", position, total, root)
	}
	if position, total, root := stackPosition(relations[3], relations); position != 0 || total != 0 || root != 0 {
		t.Fatalf("unrelated position=%d total=%d root=%d", position, total, root)
	}
}

func TestAggregateChecks(t *testing.T) {
	for _, test := range []struct {
		name   string
		checks []checkRollup
		want   github.CheckStatus
	}{
		{name: "none", want: github.ChecksNone},
		{
			name:   "passing",
			checks: []checkRollup{{Conclusion: "SUCCESS"}, {State: "SUCCESS"}},
			want:   github.ChecksPassing,
		},
		{
			name:   "pending",
			checks: []checkRollup{{Conclusion: "SUCCESS"}, {Status: "IN_PROGRESS"}},
			want:   github.ChecksPending,
		},
		{
			name:   "failing takes precedence",
			checks: []checkRollup{{Status: "IN_PROGRESS"}, {Conclusion: "FAILURE"}},
			want:   github.ChecksFailing,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := aggregateChecks(test.checks); got != test.want {
				t.Fatalf("status=%q want=%q", got, test.want)
			}
		})
	}
}

func TestReviewStatus(t *testing.T) {
	for input, want := range map[string]github.ReviewStatus{
		"":                  github.ReviewNone,
		"REVIEW_REQUIRED":   github.ReviewRequired,
		"APPROVED":          github.ReviewApproved,
		"CHANGES_REQUESTED": github.ReviewChangesRequested,
	} {
		if got := reviewStatus(input); got != want {
			t.Errorf("reviewStatus(%q)=%q want=%q", input, got, want)
		}
	}
}

func TestFindPullRequestReturnsCoreMetadataWhenStackLookupFails(t *testing.T) {
	runner := &fakeRunner{
		outputs:    [][]byte{[]byte(`[{"number":42,"title":"Fix cache","state":"OPEN","headRefName":"feature","baseRefName":"main"}]`)},
		outputErrs: []error{nil, errors.New("offline")},
	}
	pr, err := New(runner).FindPullRequest("owner/repo", "feature")
	if err != nil || !pr.Found || pr.Number != 42 || pr.StackTotal != 0 {
		t.Fatalf("pull request=%#v err=%v", pr, err)
	}
}

func TestFindPullRequestReturnsEmptyWhenBranchHasNone(t *testing.T) {
	pr, err := New(&fakeRunner{outputs: [][]byte{[]byte(`[]`)}}).FindPullRequest("owner/repo", "feature")
	if err != nil || pr.Found {
		t.Fatalf("pull request=%#v err=%v", pr, err)
	}
}

func TestFindPullRequestWrapsCommandAndDecodeErrors(t *testing.T) {
	for _, runner := range []*fakeRunner{
		{outputErrs: []error{errors.New("offline")}},
		{outputs: [][]byte{[]byte(`not json`)}},
	} {
		if _, err := New(runner).FindPullRequest("owner/repo", "feature"); err == nil {
			t.Fatal("error was ignored")
		}
	}
}

func TestOpenPullRequestUsesGhWebView(t *testing.T) {
	runner := &fakeRunner{}
	if err := New(runner).OpenPullRequest("https://example.test/42"); err != nil {
		t.Fatal(err)
	}
	if len(runner.outputCalls) != 1 || runner.outputCalls[0].name != "gh" || !reflect.DeepEqual(runner.outputCalls[0].args, []string{"pr", "view", "https://example.test/42", "--web"}) {
		t.Fatalf("commands=%#v", runner.outputCalls)
	}

	failed := errors.New("failed")
	runner = &fakeRunner{outputErrs: []error{failed}}
	if err := New(runner).OpenPullRequest("https://example.test/42"); !errors.Is(err, failed) {
		t.Fatalf("error=%v", err)
	}
}
