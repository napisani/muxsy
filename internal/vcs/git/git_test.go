package git

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/napisani/muxsy/internal/command"
	"github.com/napisani/muxsy/internal/vcs"
)

// repo is a repository on line main with one commit, in a directory whose
// symlinks are resolved, as git reports paths.
func repo(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(dir, "repo")
	run(t, dir, "init", "-q", "-b", "main", root)
	commit(t, root, "README", "hello\n", "first")
	return root
}

func run(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v %s", args, err, output)
	}
	return strings.TrimSpace(string(output))
}

func commit(t *testing.T, dir, name, content, message string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	run(t, dir, "add", name)
	run(t, dir, "commit", "-q", "-m", message)
}

func newGit(t *testing.T) Git {
	t.Setenv("GIT_AUTHOR_NAME", "t")
	t.Setenv("GIT_AUTHOR_EMAIL", "t@t")
	t.Setenv("GIT_COMMITTER_NAME", "t")
	t.Setenv("GIT_COMMITTER_EMAIL", "t@t")
	return New(command.Local{})
}

func TestFindReportsTheMainCheckoutFromALinkedWorktree(t *testing.T) {
	g, root, ctx := newGit(t), repo(t), context.Background()
	linked := root + "__worktrees/feat"
	run(t, root, "worktree", "add", "-q", "-b", "feat", linked)
	if err := os.MkdirAll(filepath.Join(linked, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := g.Find(ctx, filepath.Join(linked, "sub"))
	if err != nil || got != (vcs.Checkout{Root: root, Worktree: linked}) {
		t.Fatalf("got %+v err=%v", got, err)
	}
	if got, err := g.Find(ctx, root); err != nil || got != (vcs.Checkout{Root: root}) {
		t.Fatalf("main checkout: got %+v err=%v", got, err)
	}
	if _, err := g.Find(ctx, t.TempDir()); !errors.Is(err, vcs.ErrNotARepo) {
		t.Fatalf("outside a repository: err=%v", err)
	}
}

func TestAddMakesALineWithoutRunningTheRepositorysHooks(t *testing.T) {
	g, root, ctx := newGit(t), repo(t), context.Background()
	hook := filepath.Join(root, ".git", "hooks", "post-checkout")
	marker := filepath.Join(t.TempDir(), "ran")
	if err := os.WriteFile(hook, []byte("#!/bin/sh\ntouch "+marker+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	resolved, err := g.Resolve(ctx, root, vcs.Start{Kind: vcs.StartNew, Line: "feat", From: "main"})
	if err != nil || resolved != (vcs.Resolved{Line: "feat", Create: true, From: "main", Base: "main"}) {
		t.Fatalf("resolved=%+v err=%v", resolved, err)
	}
	path := root + "__worktrees/feat"
	if err := g.Add(ctx, root, path, resolved); err != nil {
		t.Fatal(err)
	}
	if line, _ := g.Line(ctx, path); line != "feat" {
		t.Fatalf("line=%q", line)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("the repository's post-checkout hook ran")
	}
	// An existing line is checked out, not made.
	run(t, root, "branch", "other")
	if resolved, err := g.Resolve(ctx, root, vcs.Start{Kind: vcs.StartNew, Line: "other"}); err != nil || resolved.Create {
		t.Fatalf("existing line: resolved=%+v err=%v", resolved, err)
	}
	if _, err := g.Resolve(ctx, root, vcs.Start{Kind: vcs.StartExisting, Line: "missing"}); err == nil {
		t.Fatal("a missing line resolved")
	}
	listed, err := g.List(ctx, root)
	if err != nil || len(listed) != 2 || !listed[0].Main || listed[1] != (vcs.OnDisk{Path: path, Line: "feat"}) {
		t.Fatalf("listed=%+v err=%v", listed, err)
	}
}

func TestChangesTellUncommittedUntrackedAndUnpushedApart(t *testing.T) {
	g, root, ctx := newGit(t), repo(t), context.Background()
	if changes, err := g.Changes(ctx, root); err != nil || changes != (vcs.Changes{}) {
		t.Fatalf("clean: %+v err=%v", changes, err)
	}
	if err := os.WriteFile(filepath.Join(root, "new"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if changes, _ := g.Changes(ctx, root); changes != (vcs.Changes{Untracked: true}) {
		t.Fatalf("untracked: %+v", changes)
	}
	if err := os.WriteFile(filepath.Join(root, "README"), []byte("changed"), 0o644); err != nil {
		t.Fatal(err)
	}
	if changes, _ := g.Changes(ctx, root); changes != (vcs.Changes{Untracked: true, Uncommitted: true}) {
		t.Fatalf("uncommitted: %+v", changes)
	}
	clone := filepath.Join(filepath.Dir(root), "clone")
	run(t, filepath.Dir(root), "clone", "-q", root, clone)
	commit(t, clone, "more", "x", "ahead")
	if changes, _ := g.Changes(ctx, clone); changes != (vcs.Changes{Unpushed: 1}) {
		t.Fatalf("unpushed: %+v", changes)
	}
}

func TestRemoveRefusesChangesUnlessForcedAndFreesThePathAtOnce(t *testing.T) {
	g, root, ctx := newGit(t), repo(t), context.Background()
	path := root + "__worktrees/feat"
	run(t, root, "worktree", "add", "-q", "-b", "feat", path)
	if err := os.WriteFile(filepath.Join(path, "dirty"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := g.Remove(ctx, root, path, false, nil); err == nil {
		t.Fatal("removed a worktree with changes")
	}
	if _, err := os.Stat(filepath.Join(path, "dirty")); err != nil {
		t.Fatalf("a refused removal did not put the checkout back: %v", err)
	}
	if err := g.Remove(ctx, root, path, true, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the path is still there: %v", err)
	}
	if listed, _ := g.List(ctx, root); len(listed) != 1 {
		t.Fatalf("git still lists it: %+v", listed)
	}
	if outcome, err := g.DeleteLine(ctx, root, "feat", true); err != nil || outcome != vcs.Deleted {
		t.Fatalf("merged line: %s err=%v", outcome, err)
	}
	run(t, root, "checkout", "-q", "-b", "ahead")
	commit(t, root, "x", "x", "ahead")
	run(t, root, "checkout", "-q", "main")
	if outcome, err := g.DeleteLine(ctx, root, "ahead", true); err != nil || outcome != vcs.Unmerged {
		t.Fatalf("unmerged line: %s err=%v", outcome, err)
	}
	if outcome, err := g.DeleteLine(ctx, root, "gone", true); err != nil || outcome != vcs.Absent {
		t.Fatalf("absent line: %s err=%v", outcome, err)
	}
}

func TestMergeAbortsAConflictLeavingTheTargetAsItWas(t *testing.T) {
	g, root, ctx := newGit(t), repo(t), context.Background()
	path := root + "__worktrees/feat"
	run(t, root, "worktree", "add", "-q", "-b", "feat", path)
	commit(t, path, "README", "feat\n", "feat")
	commit(t, root, "README", "main\n", "main")
	before := run(t, root, "rev-parse", "HEAD")
	_, err := g.Merge(ctx, root, "feat", false, "")
	var conflict *vcs.ConflictError
	if !errors.As(err, &conflict) || !slices.Equal(conflict.Files, []string{"README"}) {
		t.Fatalf("err=%v", err)
	}
	if after := run(t, root, "rev-parse", "HEAD"); after != before {
		t.Fatal("the target moved")
	}
	if status := run(t, root, "status", "--porcelain"); status != "" {
		t.Fatalf("the target is left dirty: %q", status)
	}
	// A rebase conflict stays in the source for the user to resolve.
	if err := g.Rebase(ctx, path, "main"); !errors.As(err, &conflict) {
		t.Fatalf("rebase err=%v", err)
	}
	run(t, path, "rebase", "--abort")
}

func TestSquashMakesOneCommitWithTheMessage(t *testing.T) {
	g, root, ctx := newGit(t), repo(t), context.Background()
	path := root + "__worktrees/feat"
	run(t, root, "worktree", "add", "-q", "-b", "feat", path)
	commit(t, path, "a", "a", "one")
	commit(t, path, "b", "b", "two")
	commitID, err := g.Merge(ctx, root, "feat", true, "feat: both")
	if err != nil {
		t.Fatal(err)
	}
	if subject := run(t, root, "log", "-1", "--format=%s", commitID); subject != "feat: both" {
		t.Fatalf("subject=%q", subject)
	}
	if count := run(t, root, "rev-list", "--count", "HEAD"); count != "2" {
		t.Fatalf("%s commits, want 2", count)
	}
}

func TestStateReadsLineAndUpstream(t *testing.T) {
	g, root, ctx := newGit(t), repo(t), context.Background()
	if _, ok, err := g.State(ctx, root); ok || err != nil {
		t.Fatalf("no origin: ok=%v err=%v", ok, err)
	}
	run(t, root, "remote", "add", "origin", "https://github.com/o/r.git")
	run(t, root, "config", "branch.main.remote", "origin")
	run(t, root, "config", "branch.main.merge", "refs/pull/7/head")
	state, ok, err := g.State(ctx, root)
	want := vcs.State{RemoteURL: "https://github.com/o/r.git", Line: "main", UpstreamRemote: "https://github.com/o/r.git", UpstreamRef: "refs/pull/7/head", DefaultLine: "main"}
	if err != nil || !ok || state != want {
		t.Fatalf("state=%+v ok=%v err=%v", state, ok, err)
	}
	if identity, _ := g.Identity(ctx, root); identity != (vcs.Identity{RemoteURL: "https://github.com/o/r.git", DefaultLine: "main"}) {
		t.Fatalf("identity=%+v", identity)
	}
}

func TestIgnoredKeepsOnlyIgnoredNames(t *testing.T) {
	g, root, ctx := newGit(t), repo(t), context.Background()
	commit(t, root, ".gitignore", ".env\n", "ignore")
	ignored, err := g.Ignored(ctx, root, []string{".env", "README"})
	if err != nil || !slices.Equal(ignored, []string{".env"}) {
		t.Fatalf("ignored=%v err=%v", ignored, err)
	}
}

func TestRemovingAWorktreeAlreadyGoneFromDiskForgetsIt(t *testing.T) {
	g, root, ctx := newGit(t), repo(t), context.Background()
	path := root + "__worktrees/feat"
	run(t, root, "worktree", "add", "-q", "-b", "feat", path)
	if err := os.RemoveAll(path); err != nil {
		t.Fatal(err)
	}
	if err := g.Remove(ctx, root, path, false, nil); err != nil {
		t.Fatal(err)
	}
	if listed, _ := g.List(ctx, root); len(listed) != 1 {
		t.Fatalf("git still lists it: %+v", listed)
	}
}

// The checks run on the checkout once it is moved aside, where nothing
// reaches it by its path; a refusal puts it back as it was.
func TestRemoveChecksTheMovedCheckoutAndPutsItBackOnARefusal(t *testing.T) {
	g, root, ctx := newGit(t), repo(t), context.Background()
	path := root + "__worktrees/feat"
	run(t, root, "worktree", "add", "-q", "-b", "feat", path)
	var checked string
	errUsed := errors.New("a session uses it")
	refuse := func(moved string) error {
		checked = moved
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("the checkout was still at its path during the check: %v", err)
		}
		return errUsed
	}
	if err := g.Remove(ctx, root, path, false, refuse); !errors.Is(err, errUsed) {
		t.Fatalf("err=%v", err)
	}
	if checked == "" || checked == path {
		t.Fatalf("checked %q, not the moved copy", checked)
	}
	if listed, _ := g.List(ctx, root); len(listed) != 2 {
		t.Fatalf("the refused worktree is gone from git: %+v", listed)
	}
	if changes, err := g.Changes(ctx, path); err != nil || !changes.Clean() {
		t.Fatalf("the checkout came back changed: %+v err=%v", changes, err)
	}
}
