package worktrees_test

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/e2e/sandbox"
)

// commit commits a new file name in dir.
func commit(t *testing.T, s *sandbox.Sandbox, dir, name, content string) {
	t.Helper()
	write(t, filepath.Join(dir, name), content)
	git(t, s, dir, "add", name)
	git(t, s, dir, "commit", "-q", "-m", "add "+name)
}

func merge(t *testing.T, s *sandbox.Sandbox, args ...string) api.WorktreeMerged {
	t.Helper()
	var merged api.WorktreeMerged
	if err := json.Unmarshal([]byte(muxsy(t, s, append([]string{"worktree", "merge", "--json"}, args...)...)), &merged); err != nil {
		t.Fatal(err)
	}
	return merged
}

func TestAMergeGoesIntoTheBaseThenRemovesTheWorktreeAndItsLine(t *testing.T) {
	s := sandbox.New(t)
	root := newRepo(t, s, `return {}`)
	created := create(t, s, root, "feat")
	commit(t, s, created.Worktree.Path, "feature", "x\n")
	merged := merge(t, s, "feat")
	if merged.Into != "main" || merged.Removed == nil || merged.Removed.Line != "deleted" {
		t.Fatalf("merged=%+v", merged)
	}
	if git(t, s, root, "log", "-1", "--format=%s", "main") != "add feature" || exists(created.Worktree.Path) {
		t.Fatal("main lacks the work, or the worktree stayed")
	}

	kept := create(t, s, root, "kept")
	commit(t, s, kept.Worktree.Path, "more", "y\n")
	merge(t, s, "kept", "--keep")
	if !exists(kept.Worktree.Path) || git(t, s, root, "branch", "--list", "kept") == "" {
		t.Fatal("--keep did not keep the worktree and its line")
	}
}

func TestATargetCheckedOutNowhereIsMergedWithoutSwitchingAnyCheckout(t *testing.T) {
	s := sandbox.New(t)
	root := newRepo(t, s, `return {}`)
	git(t, s, root, "branch", "release")
	created := create(t, s, root, "fix", "--base", "release")
	commit(t, s, created.Worktree.Path, "fix", "x\n")
	merged := merge(t, s, created.Worktree.Path, "--keep")
	if merged.Into != "release" || git(t, s, root, "log", "-1", "--format=%s", "release") != "add fix" {
		t.Fatalf("merged=%+v", merged)
	}
	if line := git(t, s, root, "branch", "--show-current"); line != "main" || git(t, s, root, "log", "-1", "--format=%s") != "first" {
		t.Fatalf("the main checkout moved to %s", line)
	}
}

func TestASquashNeedsAMessageAndMakesOneCommit(t *testing.T) {
	s := sandbox.New(t)
	root := newRepo(t, s, `return {}`)
	created := create(t, s, root, "feat")
	commit(t, s, created.Worktree.Path, "a", "a\n")
	commit(t, s, created.Worktree.Path, "b", "b\n")
	if stderr := fails(t, s, "worktree", "merge", "feat", "--squash"); !strings.Contains(stderr, "--message") {
		t.Fatalf("stderr=%s", stderr)
	}
	if stderr := fails(t, s, "worktree", "merge", "feat", "--message", "x"); !strings.Contains(stderr, "only for a squash") {
		t.Fatalf("stderr=%s", stderr)
	}
	merged := merge(t, s, "feat", "--squash", "--message", "feat: a and b")
	if git(t, s, root, "log", "-1", "--format=%s", "main") != "feat: a and b" || git(t, s, root, "rev-list", "--count", "main") != "2" {
		t.Fatalf("merged=%+v", merged)
	}
	if merged.Removed == nil || git(t, s, root, "branch", "--list", "feat") != "" {
		t.Fatal("the squashed line stayed")
	}
}

func TestARebaseConflictIsLeftInTheWorktreeAndAMergeConflictChangesNothing(t *testing.T) {
	s := sandbox.New(t)
	root := newRepo(t, s, `return {}`)
	created := create(t, s, root, "feat")
	commit(t, s, created.Worktree.Path, "README", "feat\n")
	commit(t, s, root, "README", "main\n")
	before := git(t, s, root, "rev-parse", "main")
	if stderr := fails(t, s, "worktree", "merge", "feat"); !strings.Contains(stderr, "conflicts in README") || !strings.Contains(stderr, "nothing was merged") {
		t.Fatalf("stderr=%s", stderr)
	}
	if git(t, s, root, "rev-parse", "main") != before || git(t, s, root, "status", "--porcelain") != "" {
		t.Fatal("a failed merge changed main")
	}
	if stderr := fails(t, s, "worktree", "merge", "feat", "--rebase"); !strings.Contains(stderr, "resolve them in "+created.Worktree.Path) {
		t.Fatalf("stderr=%s", stderr)
	}
	if status := git(t, s, created.Worktree.Path, "status"); !strings.Contains(status, "rebase") {
		t.Fatalf("status=%s", status)
	}
	git(t, s, created.Worktree.Path, "rebase", "--abort")
	write(t, filepath.Join(created.Worktree.Path, "dirty"), "x\n")
	if stderr := fails(t, s, "worktree", "merge", "feat"); !strings.Contains(stderr, "has changes") {
		t.Fatalf("stderr=%s", stderr)
	}
}

func TestAFailingCheckStopsTheMerge(t *testing.T) {
	s := sandbox.New(t)
	root := newRepo(t, s, `return { merge = { commands = { "test -f ok" } } }`)
	created := create(t, s, root, "feat")
	commit(t, s, created.Worktree.Path, "feature", "x\n")
	if stderr := fails(t, s, "worktree", "merge", "feat"); !strings.Contains(stderr, `"test -f ok" failed`) {
		t.Fatalf("stderr=%s", stderr)
	}
	if git(t, s, root, "log", "-1", "--format=%s", "main") != "first" {
		t.Fatal("a failing check let the merge through")
	}
	merge(t, s, "feat", "--no-checks")
}

func TestRebaseWillNotRewriteADifferentBranchInTheManagedCheckout(t *testing.T) {
	s := sandbox.New(t)
	root := newRepo(t, s, `return {}`)
	tree := create(t, s, root, "feat").Worktree.Path
	commit(t, s, tree, "feature", "original\n")
	git(t, s, tree, "switch", "-c", "scratch")
	commit(t, s, tree, "notes", "other work\n")
	commit(t, s, root, "independent", "base advanced\n")
	before := git(t, s, root, "rev-parse", "scratch", "main", "feat")
	result := s.Muxsy("worktree", "merge", "feat", "--rebase", "--keep")
	if result.Code == 0 || git(t, s, root, "rev-parse", "scratch", "main", "feat") != before || git(t, s, tree, "branch", "--show-current") != "scratch" {
		t.Fatalf("merge of feat with scratch checked out: %+v", result)
	}
}

func TestARebaseFastForwardsTheTarget(t *testing.T) {
	s := sandbox.New(t)
	root := newRepo(t, s, `return { merge = { strategy = "rebase" } }`)
	created := create(t, s, root, "feat")
	commit(t, s, created.Worktree.Path, "feature", "x\n")
	commit(t, s, root, "other", "y\n")
	merge(t, s, "feat")
	if git(t, s, root, "rev-list", "--merges", "--count", "main") != "0" || git(t, s, root, "log", "-1", "--format=%s", "main") != "add feature" {
		t.Fatal("the rebase did not fast-forward main")
	}
}

func TestAWorktreeBeingSetUpCannotBeMerged(t *testing.T) {
	s := sandbox.New(t)
	signal := filepath.Join(s.Root, "go")
	root := newRepo(t, s, `return { setup = { commands = { "while [ ! -f `+signal+` ]; do sleep 0.1; done" } } }`)
	created := create(t, s, root, "feat", "--agent", "claude")
	if stderr := fails(t, s, "worktree", "merge", "feat", "--keep"); !strings.Contains(stderr, "setting_up") {
		t.Fatalf("stderr=%s", stderr)
	}
	if found, _ := worktree(t, s, created.Worktree.Path); found.State != "setting_up" {
		t.Fatalf("the refused merge left it %s", found.State)
	}
	write(t, signal, "")
	inState(t, s, created.Worktree.Path, "ready")
}
