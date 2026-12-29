package github

import (
	"slices"
	"testing"

	"github.com/napisani/muxsy/internal/forge"
	"github.com/napisani/muxsy/internal/vcs"
)

const forkReview = `{"number":17,"state":"open","base":{"ref":"parent","sha":"base-id","repo":{"full_name":"org/app"}},"head":{"ref":"topic","sha":"head-id","repo":{"full_name":"friend/fork"}}}`

func TestResolvePullRequestChecksTheHeadRepositoryAndTrackedNumber(t *testing.T) {
	state := vcs.State{RemoteURL: "git@github.com:org/app.git", Line: "friend-topic", UpstreamRemote: "https://github.com/friend/fork.git", UpstreamRef: "refs/heads/topic", UpstreamLine: "topic"}
	want := forge.Published{Repository: "org/app", ID: "17", Label: "#17", Noun: "pull request", HeadRepository: "friend/fork", HeadLine: "topic", BaseLine: "parent", Base: "base-id", Head: "head-id"}
	runner := &fakeRunner{outputs: [][]byte{[]byte("[" + forkReview + "]"), []byte(forkReview)}}
	client := New(runner)
	if got, err := client.Published(t.Context(), state); err != nil || got != want || !slices.Contains(runner.outputCalls[0].args, "head=friend:topic") {
		t.Fatalf("fork: %+v %v, calls=%v", got, err, runner.outputCalls)
	}
	state.UpstreamRef, state.UpstreamLine, state.UpstreamRemote = "refs/pull/17/head", "", state.RemoteURL
	if got, err := client.Published(t.Context(), state); err != nil || got != want || !slices.Contains(runner.outputCalls[1].args, "repos/org/app/pulls/17") {
		t.Fatalf("tracked pull: %+v %v, calls=%v", got, err, runner.outputCalls)
	}
}

func TestResolvePullRequestRejectsUnrelatedOrAmbiguousResults(t *testing.T) {
	state := vcs.State{RemoteURL: "https://github.com/org/app.git", Line: "topic"}
	for _, payload := range []string{"[]", "[" + forkReview + "]", "[" + forkReview + "," + forkReview + "]", "[{}]"} {
		client := New(&fakeRunner{outputs: [][]byte{[]byte(payload)}})
		if _, err := client.Published(t.Context(), state); err == nil {
			t.Fatalf("accepted unrelated or ambiguous result %s", payload)
		}
	}
	state.RemoteURL = "https://elsewhere.example/org/app.git"
	runner := &fakeRunner{}
	if _, err := New(runner).Published(t.Context(), state); err == nil || len(runner.outputCalls) != 0 {
		t.Fatal("sent a non-GitHub repository to gh")
	}
}
