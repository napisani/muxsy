package git

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/napisani/muxsy/internal/comparison"
	"github.com/napisani/muxsy/internal/forge"
	"github.com/napisani/muxsy/internal/vcs"
)

type published struct {
	pr    forge.Published
	calls int
}

func (f *published) Published(context.Context, vcs.State) (forge.Published, error) {
	f.calls++
	return f.pr, nil
}

func TestPRReviewExplainsUnsupportedGitOptions(t *testing.T) {
	bin := t.TempDir()
	const oldGit = `#!/bin/sh
echo 'unknown option: --no-lazy-fetch' >&2
exit 129
`
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(oldGit), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	_, err := (LocalReviews{}).CommonAncestor(t.Context(), bin, strings.Repeat("1", 40), strings.Repeat("2", 40))
	if !errors.Is(err, errReviewGit) {
		t.Fatalf("expected upgrade advice without a fetch suggestion, got %v", err)
	}
}

func TestLiveReviewDoesNotFetchMissingBaseBlobs(t *testing.T) {
	origin := repo(t)
	before := run(t, origin, "rev-parse", "HEAD")
	commit(t, origin, "README", "new text\n", "new version")
	run(t, origin, "config", "uploadpack.allowFilter", "true")
	dir := t.TempDir()
	run(t, dir, "clone", "-q", "--filter=blob:none", "file://"+origin, "partial")
	root := filepath.Join(dir, "partial")
	missing := func() bool {
		return strings.Contains(run(t, root, "--no-lazy-fetch", "rev-list", "--objects", "--all", "--missing=print"), "\n?")
	}
	if !missing() {
		t.Fatal("partial clone already has all blobs")
	}
	versions := vcs.Range{Base: vcs.Baseline{Root: root, Version: before}, Live: true}
	if _, err := (LocalReviews{}).Diff(t.Context(), versions, vcs.DiffQuery{}); err == nil || !missing() {
		t.Fatal("live comparison fetched or substituted a missing blob")
	}
}

func TestStackedReviewKeepsPublishedAndLocalWorkSeparate(t *testing.T) {
	root := repo(t)
	run(t, root, "remote", "add", "origin", "https://github.com/org/app.git")
	run(t, root, "switch", "-qc", "parent")
	commit(t, root, "parent", "lower PR\n", "parent")
	fork := run(t, root, "rev-parse", "HEAD")
	run(t, root, "switch", "-qc", "topic")
	commit(t, root, "feature", "pushed\n", "published")
	head := run(t, root, "rev-parse", "HEAD")
	run(t, root, "switch", "-q", "parent")
	commit(t, root, "later", "not in this PR\n", "advance parent")
	base := run(t, root, "rev-parse", "HEAD")
	run(t, root, "switch", "-q", "topic")
	commit(t, root, "feature", "local commit\n", "unpublished")
	if err := os.WriteFile(filepath.Join(root, "draft"), []byte("dirty\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	publisher := &published{pr: forge.Published{Repository: "org/app", ID: "42", BaseLine: "parent", HeadLine: "topic", HeadRepository: "org/app", Base: base, Head: head}}
	open := func(local bool) comparison.Review {
		t.Helper()
		r, err := comparison.OpenPublished(t.Context(), LocalReviews{}, publisher, root, local)
		if err != nil {
			t.Fatal(err)
		}
		if r.Versions().Base.Version != fork {
			t.Fatalf("expected stacked fork %s, got %+v", fork, r.Versions())
		}
		return r
	}
	pinned, live := open(false), open(true)
	check := func(r comparison.Review, want int, text string) {
		t.Helper()
		got, err := r.Read(t.Context(), vcs.DiffQuery{})
		if err != nil || len(got.Files) != want || got.Files[0].Path != "feature" || !strings.Contains(got.Files[0].Patch, "+"+text) {
			t.Fatalf("review: %+v %v", got, err)
		}
	}
	check(pinned, 1, "pushed")
	check(live, 2, "local commit")
	publisher.pr.Head = run(t, root, "rev-parse", "HEAD")
	check(pinned, 1, "pushed")
	if publisher.calls != 2 {
		t.Fatal("an open review re-resolved the PR")
	}
	updated := open(false)
	check(updated, 1, "local commit")
	localKey := open(true).Key("owner", "pr-local")
	run(t, root, "commit", "--allow-empty", "-qm", "advance tip without changing the patch")
	if open(true).Key("owner", "pr-local") == localKey {
		t.Fatal("a different verified local tip reused the old review key")
	}
	if open(false).Key("owner", "published") != updated.Key("owner", "published") {
		t.Fatal("a local commit changed the published review key")
	}
	if pinned.Key("owner", "published") == updated.Key("owner", "published") {
		t.Fatal("new head reused old review identity")
	}
	run(t, root, "switch", "-qc", "unrelated", fork)
	commit(t, root, "feature", "diverged\n", "diverged")
	publisher.pr.Head = run(t, root, "rev-parse", "HEAD")
	check(pinned, 1, "pushed")
	if _, err := live.Read(t.Context(), vcs.DiffQuery{}); err == nil {
		t.Fatal("live PR silently followed a branch switch")
	}
	run(t, root, "switch", "-q", "topic")
	check(open(false), 1, "diverged")
	if _, err := comparison.OpenPublished(t.Context(), LocalReviews{}, publisher, root, true); !errors.Is(err, comparison.ErrBehind) {
		t.Fatalf("accepted diverged local checkout: %v", err)
	}
	run(t, root, "switch", "-q", "parent")
	publisher.pr.Head = head
	run(t, root, "switch", "-qc", "behind", fork)
	if _, err := comparison.OpenPublished(t.Context(), LocalReviews{}, publisher, root, true); !errors.Is(err, comparison.ErrBehind) {
		t.Fatalf("accepted checkout behind published head: %v", err)
	}
	publisher.pr.Head = strings.Repeat("1", len(head))
	if _, err := comparison.OpenPublished(t.Context(), LocalReviews{}, publisher, root, false); err == nil {
		t.Fatalf("missing published object: %v", err)
	}
}
