package worktrees_test

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/e2e/sandbox"
)

func TestNewWorktreeBranchesOffWithoutTrackingOrMovingItsSource(t *testing.T) {
	s := sandbox.New(t)
	root := newRepo(t, s, `return {}`)
	git(t, s, root, "switch", "-q", "-c", "release/2.x")
	commit(t, s, root, "changes", "source\n")
	tip := git(t, s, root, "rev-parse", "HEAD")
	write(t, filepath.Join(root, "changes"), "unsaved source edits\n")
	params := api.WorktreeCreateParams{Dir: root, CreateWorktree: api.CreateWorktree{
		Start: api.Start{Derive: &api.StartDerive{Line: "fix/version", Source: api.CheckoutSource{Branch: "release/2.x"}}},
	}}
	created, err := s.Client().WorktreeCreate(t.Context(), params)
	if err != nil {
		t.Fatal(err)
	}
	path := created.Worktree.Path
	if got := git(t, s, path, "rev-parse", "HEAD"); got != tip || created.Worktree.Line != "fix/version" {
		t.Fatalf("new line=%q tip=%q, want fix/version at %s", created.Worktree.Line, got, tip)
	}
	if err := s.Command("git", "-C", path, "rev-parse", "--verify", "@{upstream}").Run(); err == nil {
		t.Fatal("the derived branch tracks an upstream")
	}
	if line := git(t, s, root, "branch", "--show-current"); line != "release/2.x" {
		t.Fatalf("the main checkout switched to %s", line)
	}
	if status := git(t, s, root, "status", "--short"); status != "M changes" {
		t.Fatalf("the main checkout lost its edits: %q", status)
	}
	if _, err := s.Client().WorktreeCreate(t.Context(), params); !errors.Is(err, api.ErrExists) {
		t.Fatalf("reusing the derived branch: %v", err)
	}
}

func TestOpenFromBranchReusesMatchingCheckoutOrMakesAnIsolatedOne(t *testing.T) {
	s := sandbox.New(t)
	root := newRepo(t, s, `return {}`)
	git(t, s, root, "switch", "-q", "-c", "release")
	commit(t, s, root, "versions", "release\n")
	tip := git(t, s, root, "rev-parse", "HEAD")
	git(t, s, root, "branch", "patch")
	write(t, filepath.Join(root, "versions"), "unsaved\n")
	params := api.RepoOpenParams{Dir: root, Name: "inspect-release", Source: api.CheckoutSource{Branch: "release"}}
	opened, err := s.Client().RepoOpen(t.Context(), params)
	if err != nil || !opened.Reused || opened.Path != root || opened.Line != "release" || opened.SessionName != params.Name {
		t.Fatalf("opening the checked-out branch: %+v, %v", opened, err)
	}
	params.Name, params.Source.Branch = "inspect-patch", "patch"
	isolated, err := s.Client().RepoOpen(t.Context(), params)
	if err != nil || isolated.Reused || isolated.Path == root || isolated.Line != "patch" || isolated.SessionName != params.Name {
		t.Fatalf("opening the unchecked branch: %+v, %v", isolated, err)
	}
	if got := git(t, s, isolated.Path, "rev-parse", "HEAD"); got != tip {
		t.Fatalf("isolated tip=%s, want %s", got, tip)
	}
	params.Name = "inspect-patch-again"
	again, err := s.Client().RepoOpen(t.Context(), params)
	if err != nil || !again.Reused || again.Path != isolated.Path || again.Session == isolated.Session {
		t.Fatalf("opening a second session: %+v, %v", again, err)
	}
	if line, status := git(t, s, root, "branch", "--show-current"), git(t, s, root, "status", "--short"); line != "release" || status != "M versions" {
		t.Fatalf("main checkout changed: %q %q", line, status)
	}
}

func TestOriginSourcesUseTheCurrentTipAndRequireAnExplicitMergeTarget(t *testing.T) {
	s := sandbox.New(t)
	root := newRepo(t, s, `return { merge = { into = "main" } }`)
	origin := filepath.Join(s.Root, "origin.git")
	git(t, s, root, "clone", "-q", "--bare", root, origin)
	git(t, s, root, "remote", "add", "origin", origin)
	git(t, s, root, "switch", "-q", "-c", "release")
	commit(t, s, root, "release", "origin\n")
	tip := git(t, s, root, "rev-parse", "HEAD")
	git(t, s, root, "push", "-q", origin, "release")
	git(t, s, root, "switch", "-q", "main")
	git(t, s, root, "branch", "-D", "release")

	opened, err := s.Client().RepoOpen(t.Context(), api.RepoOpenParams{
		Dir: root, Name: "inspect-release", Source: api.CheckoutSource{Branch: "release"},
	})
	if err != nil || opened.Reused || opened.Path == root || opened.Line != "release" {
		t.Fatalf("opening the origin branch: %+v, %v", opened, err)
	}
	if got := git(t, s, opened.Path, "rev-parse", "HEAD"); got != tip {
		t.Fatalf("fetched tip=%s, want %s", got, tip)
	}
	if line := git(t, s, root, "branch", "--show-current"); line != "main" {
		t.Fatalf("main checkout switched to %s", line)
	}
	git(t, s, root, "branch", "origin/release", tip)
	git(t, s, root, "switch", "-q", "-c", "publisher", tip)
	commit(t, s, root, "latest", "next origin tip\n")
	latest := git(t, s, root, "rev-parse", "HEAD")
	git(t, s, root, "push", "-q", origin, "HEAD:refs/heads/release")
	git(t, s, root, "switch", "-q", "main")
	derived, err := s.Client().WorktreeCreate(t.Context(), api.WorktreeCreateParams{Dir: root, CreateWorktree: api.CreateWorktree{
		Start: api.Start{Derive: &api.StartDerive{Line: "fix", Source: api.CheckoutSource{Branch: "origin/release"}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if got := git(t, s, derived.Worktree.Path, "rev-parse", "HEAD"); got != latest || derived.Worktree.Base != "refs/remotes/origin/release" {
		t.Fatalf("derived tip=%s, base=%s; want fetched tip %s and its remote ref", got, derived.Worktree.Base, latest)
	}
	if got := git(t, s, root, "rev-parse", "refs/heads/origin/release"); got != tip {
		t.Fatalf("same-named local branch moved to %s", got)
	}
	var rpcErr *api.Error
	if _, err := s.Client().WorktreeMerge(t.Context(), api.WorktreeMergeParams{Worktree: "fix", Keep: true}); !errors.As(err, &rpcErr) || rpcErr.Code != api.CodeInvalidParams {
		t.Fatalf("implicit merge target: %v", err)
	}
	if merged := merge(t, s, "fix", "--into", "main", "--keep"); merged.Into != "main" {
		t.Fatalf("explicit target: %+v", merged)
	}
	git(t, s, origin, "update-ref", "-d", "refs/heads/release")
	if _, err := s.Client().RepoOpen(t.Context(), api.RepoOpenParams{Dir: root, Name: "deleted", Source: api.CheckoutSource{Branch: "origin/release"}}); err == nil {
		t.Fatal("a deleted source silently reused a cached or local ref")
	}
}

func TestOpeningAPullRequestDoesNotReuseAStaleTrackingCheckout(t *testing.T) {
	s := sandbox.New(t)
	root := newRepo(t, s, `return {}`)
	origin := filepath.Join(s.Root, "origin.git")
	git(t, s, root, "clone", "-q", "--bare", root, origin)
	git(t, s, root, "remote", "add", "origin", origin)
	git(t, s, root, "switch", "-q", "-c", "feature")
	old := git(t, s, root, "rev-parse", "HEAD")
	commit(t, s, root, "latest", "current PR head\n")
	tip := git(t, s, root, "rev-parse", "HEAD")
	git(t, s, root, "push", "-q", "origin", "HEAD:refs/pull/7/head", "feature")
	git(t, s, root, "switch", "-q", "main")
	git(t, s, root, "branch", "-f", "feature", old)
	git(t, s, root, "branch", "--set-upstream-to=origin/feature", "feature")
	stale := filepath.Join(s.Root, "stale")
	git(t, s, root, "worktree", "add", "-q", stale, "feature")
	fakeGH(t, s, `{"number":7,"headRefName":"feature","baseRefName":"main","isCrossRepository":false,"headRepositoryOwner":{"login":"o"},"headRepository":{"name":"app"}}`)

	opened, err := s.Client().RepoOpen(t.Context(), api.RepoOpenParams{
		Dir: root, Name: "inspect-current", Source: api.CheckoutSource{PullRequest: "7"},
	})
	if err != nil || opened.Reused || opened.Path == stale {
		t.Fatalf("opening current PR: %+v, %v", opened, err)
	}
	if got := git(t, s, opened.Path, "rev-parse", "HEAD"); got != tip {
		t.Fatalf("opened PR tip=%s, want %s", got, tip)
	}
	if got := git(t, s, stale, "rev-parse", "HEAD"); got != old {
		t.Fatalf("the existing checkout moved to %s", got)
	}
}

func TestBranchingOffAForkPullRequestWaitsForReviewBeforeRunningItsLayout(t *testing.T) {
	s := sandbox.New(t)
	root := newRepo(t, s, `return {
  files = { copy = { ".env" } }, setup = { commands = { "touch ran" } },
  prepare_layout = { panes = { { command = "touch ran-layout" }, { agent = "pi", split = "horizontal" } } },
}`)
	origin := filepath.Join(s.Root, "origin.git")
	git(t, s, root, "clone", "-q", "--bare", root, origin)
	git(t, s, root, "remote", "add", "origin", origin)
	git(t, s, root, "switch", "-q", "-c", "patch")
	commit(t, s, root, "patch", "from fork\n")
	tip := git(t, s, root, "rev-parse", "HEAD")
	git(t, s, root, "push", "-q", "origin", "HEAD:refs/pull/9/head")
	git(t, s, root, "switch", "-q", "main")
	fakeGH(t, s, `{"number":9,"headRefName":"patch","baseRefName":"main","isCrossRepository":true,"headRepositoryOwner":{"login":"friend"},"headRepository":{"name":"app"}}`)

	params := api.WorktreeCreateParams{Dir: root, CreateWorktree: api.CreateWorktree{
		Start: api.Start{Derive: &api.StartDerive{Line: "follow-up", Source: api.CheckoutSource{PullRequest: "9"}}},
	}}
	created, err := s.Client().WorktreeCreate(t.Context(), params)
	if err != nil {
		t.Fatal(err)
	}
	path := created.Worktree.Path
	if got := git(t, s, path, "rev-parse", "HEAD"); got != tip || created.Worktree.Base != "main" || created.Worktree.Line != "follow-up" {
		t.Fatalf("tip=%s, created=%+v", got, created)
	}
	if panes := strings.Fields(s.Tmux("list-panes", "-s", "-t", created.Session, "-F", "#{pane_id}")); len(panes) != 1 {
		t.Fatalf("unreviewed checkout started its configured panes: %v", panes)
	}
	if exists(filepath.Join(path, ".env")) || exists(filepath.Join(path, "ran")) || exists(filepath.Join(path, "ran-layout")) || len(created.Warnings) == 0 {
		t.Fatalf("fork safeguards not applied: %+v", created)
	}
	if err := s.Command("git", "-C", path, "rev-parse", "--verify", "@{upstream}").Run(); err == nil {
		t.Fatal("the derived branch tracks an upstream")
	}

	git(t, s, root, "branch", "muxsy/pr-9")
	open := api.RepoOpenParams{Dir: root, Name: "inspect-pr", Source: api.CheckoutSource{PullRequest: "9"}}
	isolated, err := s.Client().RepoOpen(t.Context(), open)
	if err != nil || isolated.Reused || isolated.Path == root || isolated.Path == path || isolated.Line != "muxsy/pr-9-2" || len(isolated.Warnings) == 0 {
		t.Fatalf("opening the fork PR: %+v, %v", isolated, err)
	}
	s.StopDaemon()
	open.Name, open.Agent, open.Prompt = "inspect-pr-again", "pi", "inspect this checkout"
	again, err := s.Client().RepoOpen(t.Context(), open)
	if err != nil || !again.Reused || again.Path != isolated.Path || again.Agent == "" || again.Send == "" || len(again.Warnings) == 0 {
		t.Fatalf("opening the fork PR again with an explicit prompt: %+v, %v", again, err)
	}
	if panes := strings.Fields(s.Tmux("list-panes", "-s", "-t", again.Session, "-F", "#{pane_id}")); len(panes) != 1 {
		t.Fatalf("unreviewed checkout started more than the requested agent: %v", panes)
	}
	muxsy(t, s, "worktree", "setup", "--files", api.WorktreeName(isolated.Line))
	open.Name, open.Agent, open.Prompt = "reviewed-pr", "", ""
	reviewed, err := s.Client().RepoOpen(t.Context(), open)
	if err != nil || !reviewed.Reused || len(reviewed.Warnings) > 0 {
		t.Fatalf("opening the reviewed checkout: %+v, %v", reviewed, err)
	}
	s.Eventually(5*time.Second, func() (bool, string) {
		return exists(filepath.Join(reviewed.Path, "ran-layout")), "the approved layout command has not run"
	})

	git(t, s, root, "worktree", "add", "-qb", "muxsy/pr-9-3", filepath.Join(s.Root, "another-checkout"), tip)
	open.Name = "ambiguous-pr"
	var rpcErr *api.Error
	if _, err := s.Client().RepoOpen(t.Context(), open); !errors.As(err, &rpcErr) || rpcErr.Code != api.CodeInvalidParams {
		t.Fatalf("opening an ambiguous PR checkout: %v", err)
	}
}
