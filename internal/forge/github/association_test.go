package github

import (
	"strings"
	"testing"

	"github.com/napisani/muxsy/internal/vcs"
)

func TestForkBranchLookupDisambiguatesSameHeadName(t *testing.T) {
	runner := &fakeRunner{outputs: [][]byte{[]byte(`[{"number":1,"state":"OPEN","headRepositoryOwner":{"login":"other"}},{"number":2,"state":"OPEN","headRepositoryOwner":{"login":"contributor"}}]`), []byte(`[]`)}}
	pr, err := New(runner).OfLine(t.Context(), vcs.State{RemoteURL: "git@github.com:owner/project.git", Line: "local", UpstreamRemote: "git@github.com:contributor/project.git", UpstreamLine: "feature"})
	if err != nil || pr.ID != "2" {
		t.Fatalf("pr=%+v err=%v", pr, err)
	}
	if runner.outputCalls[0].args[5] != "feature" {
		t.Fatalf("args=%v", runner.outputCalls[0].args)
	}
}

func TestUnqualifiedAmbiguousBranchDoesNotGuessPR(t *testing.T) {
	runner := &fakeRunner{outputs: [][]byte{[]byte(`[{"number":1,"state":"OPEN"},{"number":2,"state":"OPEN"}]`)}}
	pr, err := New(runner).OfLine(t.Context(), onBranch("feature"))
	if err == nil || pr.Found() {
		t.Fatalf("pr=%+v err=%v", pr, err)
	}
}

// A stranger's branch of the same name is not this one's, however many match.
func TestAnotherForksBranchOfTheSameNameIsNotThisOnes(t *testing.T) {
	const stranger = `{"number":1,"state":"OPEN","isCrossRepository":true,"headRepositoryOwner":{"login":"stranger"}}`
	runner := &fakeRunner{outputs: [][]byte{[]byte("[" + stranger + "]")}}
	if pr, err := New(runner).OfLine(t.Context(), onBranch("patch-1")); err != nil || pr.Found() {
		t.Fatalf("pr=%+v err=%v", pr, err)
	}
	runner = &fakeRunner{outputs: [][]byte{[]byte("[" + stranger + `,{"number":2,"state":"OPEN"}]`), []byte(`[]`)}}
	if pr, err := New(runner).OfLine(t.Context(), onBranch("patch-1")); err != nil || pr.ID != "2" {
		t.Fatalf("beside its own: pr=%+v err=%v", pr, err)
	}
}

func TestEachServerHearsOnlyOfItsOwnRepositories(t *testing.T) {
	t.Setenv("GH_HOST", "github.corp.example")
	for name, test := range map[string]struct{ remote, upstream, want string }{
		"github.com beside a server gh is set to": {"https://github.com/o/r.git", "", "github.com/o/r"},
		"an ssh alias":                     {"git@github.com-work:o/r.git", "git@github.com:o/r.git", "github.com/o/r"},
		"that server":                      {"git@github.corp.example:o/r.git", "", "github.corp.example/o/r"},
		"an upstream on another forge":     {"https://github.com/o/r.git", "https://gitlab.com/secret/r.git", ""},
		"an upstream on the other server":  {"https://github.com/o/r.git", "git@github.corp.example:secret/r.git", ""},
		"an upstream that is a local path": {"https://github.com/o/r.git", "/srv/secret", ""},
	} {
		line := vcs.State{RemoteURL: test.remote, Line: "fix", UpstreamRemote: test.upstream, UpstreamLine: "private-name"}
		runner := &fakeRunner{outputs: [][]byte{[]byte(`[]`)}}
		if pr, err := New(runner).OfLine(t.Context(), line); err != nil || pr.Found() {
			t.Errorf("%s: %+v %v", name, pr, err)
		}
		var asked string
		if len(runner.outputCalls) > 0 {
			asked = runner.outputCalls[0].args[3]
		}
		if asked != test.want {
			t.Errorf("%s: asked about %q, want %q", name, asked, test.want)
		}
		published := &fakeRunner{outputs: [][]byte{[]byte(`[]`)}}
		_, _ = New(published).Published(t.Context(), line)
		if server, _, _ := strings.Cut(test.want, "/"); server == "" && len(published.outputCalls) > 0 || server != "" && published.outputCalls[0].args[2] != server {
			t.Errorf("%s: comparing asked %+v", name, published.outputCalls)
		}
	}
}
