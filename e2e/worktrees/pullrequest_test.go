package worktrees_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/e2e/sandbox"
)

func TestAPullRequestCanBeCheckedOutWithoutReviewMetadata(t *testing.T) {
	s := sandbox.New(t)
	s.WriteConfig(`capabilities = { vcs = { review_metadata = false } }`)
	root := newRepo(t, s, `return {}`)
	origin := filepath.Join(s.Root, "origin.git")
	git(t, s, root, "clone", "-q", "--bare", root, origin)
	git(t, s, root, "remote", "add", "origin", origin)
	git(t, s, root, "fetch", "-q", "origin")
	git(t, s, root, "checkout", "-q", "-b", "feature-x")
	commit(t, s, root, "x", "x\n")
	git(t, s, root, "push", "-q", "origin", "feature-x")
	git(t, s, root, "checkout", "-q", "main")
	git(t, s, root, "branch", "-q", "-D", "feature-x")
	fakeGH(t, s, `{"number":7,"headRefName":"feature-x","baseRefName":"main","isCrossRepository":false,"headRepositoryOwner":{"login":"o"},"headRepository":{"name":"app"}}`)

	created := create(t, s, root, "--pr", "7", "--no-setup")
	if created.Worktree.Name != "feature-x" || created.Worktree.Line != "feature-x" || created.Worktree.Base != "main" {
		t.Fatalf("created=%+v", created)
	}
	if upstream := git(t, s, created.Worktree.Path, "rev-parse", "--abbrev-ref", "@{upstream}"); upstream != "origin/feature-x" {
		t.Fatalf("upstream=%s", upstream)
	}
	if subject := git(t, s, created.Worktree.Path, "log", "-1", "--format=%s"); subject != "add x" {
		t.Fatalf("head=%s", subject)
	}
	var enriched api.SessionEnrichResult
	params := api.SessionEnrichParams{ShortID: created.Session, Force: true}
	if err := s.Client().Call(context.Background(), api.MethodSessionEnrich, params, &enriched); err != nil {
		t.Fatal(err)
	}
	if len(enriched.Lookups) != 1 || enriched.Lookups[0].Name != "project" || enriched.Lookups[0].Error != "" {
		t.Fatalf("expected project enrichment only: %+v", enriched)
	}
}

func TestAForksPullRequestGetsALineNamedForItsOwnerAndWaitsToBeSetUp(t *testing.T) {
	s := sandbox.New(t)
	root := newRepo(t, s, `return { files = { copy = { ".env" } }, setup = { commands = { "touch ran" } } }`)
	fork := filepath.Join(s.Root, "fork.git")
	git(t, s, root, "clone", "-q", "--bare", root, fork)
	git(t, s, root, "remote", "add", "origin", fork)
	git(t, s, root, "checkout", "-q", "-b", "patch")
	commit(t, s, root, "p", "p\n")
	git(t, s, root, "push", "-q", fork, "patch")
	git(t, s, root, "checkout", "-q", "main")
	git(t, s, root, "branch", "-q", "-D", "patch")
	// The fork's GitHub URL leads to the local copy.
	git(t, s, root, "config", "url."+fork+".insteadOf", "https://github.com/friend/app.git")
	fakeGH(t, s, `{"number":9,"headRefName":"patch","baseRefName":"main","isCrossRepository":true,"headRepositoryOwner":{"login":"friend"},"headRepository":{"name":"app"}}`)

	created := create(t, s, root, "--pr", "9")
	if created.Worktree.Line != "friend-patch" || created.Worktree.Base != "main" {
		t.Fatalf("created=%+v", created)
	}
	if upstream := git(t, s, created.Worktree.Path, "rev-parse", "--abbrev-ref", "@{upstream}"); upstream != "friend/patch" {
		t.Fatalf("upstream=%s", upstream)
	}
	// A fork's code runs nothing, and gets no secrets, until set up by hand.
	if created.Worktree.State != "ready" || exists(filepath.Join(created.Worktree.Path, ".env")) || len(created.Warnings) == 0 {
		t.Fatalf("created=%+v", created)
	}
	muxsy(t, s, "worktree", "setup", "--files", created.Worktree.Name)
	if !exists(filepath.Join(created.Worktree.Path, "ran")) || !exists(filepath.Join(created.Worktree.Path, ".env")) {
		t.Fatal("setup by hand did not run, or copied no files")
	}
}
