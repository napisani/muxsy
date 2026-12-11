package worktrees_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/e2e/sandbox"
)

func TestRemovingAWorktreeClosesItsSessionsTearsItDownAndKeepsItsLine(t *testing.T) {
	s := sandbox.New(t)
	log := filepath.Join(s.Root, "teardown.log")
	root := newRepo(t, s, `return { teardown = { commands = { "echo $MUXSY_WORKTREE_NAME >> `+log+`" } } }`)
	created := create(t, s, root, "feat")
	path := created.Worktree.Path
	muxsy(t, s, "worktree", "remove", "app/feat")
	if exists(path) || sessionExists(s, created.Session) {
		t.Fatal("the worktree or its session stayed")
	}
	if data, _ := os.ReadFile(log); string(data) != "feat\n" {
		t.Fatalf("teardown log=%q", data)
	}
	if git(t, s, root, "branch", "--list", "feat") == "" {
		t.Fatal("the line went, though the policy keeps it")
	}
	if _, ok := worktree(t, s, path); ok {
		t.Fatal("its record stayed")
	}
}

func TestDeleteLineDeletesOnlyAMergedLineUnlessForced(t *testing.T) {
	s := sandbox.New(t)
	root := newRepo(t, s, `return {}`)
	create(t, s, root, "merged")
	unmerged := create(t, s, root, "unmerged")
	write(t, filepath.Join(unmerged.Worktree.Path, "new"), "x\n")
	git(t, s, unmerged.Worktree.Path, "add", "new")
	git(t, s, unmerged.Worktree.Path, "commit", "-q", "-m", "work")
	if out := muxsy(t, s, "worktree", "remove", "merged", "--delete-line"); !strings.Contains(out, "deleted") {
		t.Fatalf("out=%s", out)
	}
	result := s.Muxsy("worktree", "remove", "unmerged", "--delete-line")
	if result.Code != 0 || !strings.Contains(result.Stdout, "unmerged") || !strings.Contains(result.Stderr, "unmerged work") {
		t.Fatalf("result=%+v", result)
	}
	if git(t, s, root, "branch", "--list", "merged") != "" || git(t, s, root, "branch", "--list", "unmerged") == "" {
		t.Fatal("the wrong lines went")
	}
}

func TestAWorktreeWithChangesOrAFailingTeardownIsKept(t *testing.T) {
	s := sandbox.New(t)
	allow := filepath.Join(s.Root, "allow")
	root := newRepo(t, s, `return { teardown = { commands = { "test -f `+allow+`" } } }`)
	created := create(t, s, root, "feat")
	path := created.Worktree.Path
	write(t, filepath.Join(path, "notes"), "wip\n")
	if stderr := fails(t, s, "worktree", "remove", "feat"); !strings.Contains(stderr, "has changes") {
		t.Fatalf("stderr=%s", stderr)
	}
	if kept, _ := worktree(t, s, path); kept.State != "kept" || !sessionExists(s, created.Session) {
		t.Fatalf("kept=%+v", kept)
	}
	if err := os.Remove(filepath.Join(path, "notes")); err != nil {
		t.Fatal(err)
	}
	if stderr := fails(t, s, "worktree", "remove", "feat"); !strings.Contains(stderr, "teardown") {
		t.Fatalf("stderr=%s", stderr)
	}
	if !exists(path) {
		t.Fatal("a worktree whose teardown failed was discarded")
	}
	write(t, allow, "")
	muxsy(t, s, "worktree", "remove", "feat")
	if exists(path) {
		t.Fatal("the retried removal kept it")
	}
	if stderr := fails(t, s, "worktree", "remove", root); !strings.Contains(stderr, "no such worktree") {
		t.Fatalf("the main checkout: %s", stderr)
	}
}

func TestUntrackedWorkIsKeptEvenWhenGitStatusHidesIt(t *testing.T) {
	s := sandbox.New(t)
	root := newRepo(t, s, `return {}`)
	tree := create(t, s, root, "feat")
	git(t, s, root, "config", "status.showUntrackedFiles", "no")
	notes := filepath.Join(tree.Worktree.Path, "notes")
	write(t, notes, "only copy\n")
	result := s.Muxsy("worktree", "remove", "feat")
	data, err := os.ReadFile(notes)
	if result.Code == 0 || !strings.Contains(result.Stderr, "has changes") || err != nil || string(data) != "only copy\n" || !sessionExists(s, tree.Session) {
		t.Fatalf("removal with untracked work: result=%+v notes=%q err=%v", result, data, err)
	}
}

func TestRemovingTheLastSessionReleasesTheWorktree(t *testing.T) {
	s := sandbox.New(t)
	root := newRepo(t, s, `return {}`)
	released := create(t, s, root, "released")
	shared := create(t, s, root, "shared")
	// Another session working in it keeps it.
	s.Tmux("new-session", "-d", "-s", "other", "-c", shared.Worktree.Path)
	muxsy(t, s, "session", "kill", "released")
	gone(t, s, released.Worktree.Path)
	if exists(released.Worktree.Path) {
		t.Fatal("the released worktree stayed on disk")
	}
	muxsy(t, s, "session", "kill", "shared")
	if found, ok := worktree(t, s, shared.Worktree.Path); !ok || found.State != "ready" {
		t.Fatalf("shared=%+v ok=%v", found, ok)
	}
}

func TestRemovingASessionWithWorktreesDisabledKeepsTheCheckoutAfterReenable(t *testing.T) {
	s := sandbox.New(t)
	log := filepath.Join(s.Root, "teardown.log")
	root := newRepo(t, s, `return { teardown = { commands = { "echo torn >> `+log+`" } } }`)
	tree := create(t, s, root, "kept")
	s.StopDaemon()
	s.WriteConfig(`capabilities = { vcs = { worktrees = false } }`)
	if result := s.Muxsy("worktree", "remove", tree.Worktree.Path); result.Code == 0 || !strings.Contains(result.Stderr, "disabled") {
		t.Fatalf("explicit removal: %+v", result)
	}
	pane := strings.TrimSpace(s.Tmux("display-message", "-p", "-t", "kept", "#{pane_id}"))
	if err := os.WriteFile(filepath.Join(tree.Worktree.Path, "note.txt"), []byte("still here\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var diff api.SessionChanges
	params := api.SessionChangesParams{Session: tree.Session, Pane: pane, Path: "note.txt"}
	if err := s.Client().Call(t.Context(), api.MethodSessionChanges, params, &diff); err != nil || len(diff.Files) != 1 || !strings.Contains(diff.Files[0].Patch, "+still here") {
		t.Fatalf("diff with worktree management off: %+v, %v", diff, err)
	}
	muxsy(t, s, "session", "kill", "kept")
	if _, ok := worktree(t, s, tree.Worktree.Path); !ok || !exists(tree.Worktree.Path) || exists(log) {
		t.Fatal("removing a session discarded or ran teardown on a disabled worktree")
	}
	s.StopDaemon()
	s.WriteConfig("")
	if _, ok := worktree(t, s, tree.Worktree.Path); !ok || !exists(tree.Worktree.Path) || exists(log) {
		t.Fatal("reenabling management touched the kept checkout")
	}
	muxsy(t, s, "worktree", "remove", "--force", tree.Worktree.Path)
	if exists(tree.Worktree.Path) || !exists(log) {
		t.Fatal("the checkout could not be explicitly removed after reenable")
	}
}

func TestAdoptedWorktreesAreRemovedThroughTheSamePipeline(t *testing.T) {
	s := sandbox.New(t)
	log := filepath.Join(s.Root, "teardown.log")
	root := newRepo(t, s, `return { teardown = { commands = { "echo torn >> `+log+`" } } }`)
	git(t, s, root, "worktree", "add", "-q", "-b", "old", root+"__worktrees/old")
	git(t, s, root, "worktree", "add", "-q", "-b", "older", root+"__worktrees/older")
	if out := muxsy(t, s, "worktree", "adopt", "--all", root); strings.Count(out, "adopted") != 2 {
		t.Fatalf("out=%s", out)
	}
	if found, ok := worktree(t, s, root+"__worktrees/old"); !ok || found.Origin != "adopted" || found.Line != "old" {
		t.Fatalf("found=%+v", found)
	}
	muxsy(t, s, "worktree", "remove", "old")
	if data, _ := os.ReadFile(log); string(data) != "torn\n" || exists(root+"__worktrees/old") {
		t.Fatalf("teardown=%q", data)
	}
}

func TestPruneGoneRemovesWorktreesWhoseUpstreamWasDeleted(t *testing.T) {
	s := sandbox.New(t)
	root := newRepo(t, s, `return {}`)
	origin := filepath.Join(s.Root, "origin.git")
	git(t, s, root, "clone", "-q", "--bare", root, origin)
	git(t, s, root, "remote", "add", "origin", origin)
	for _, name := range []string{"done", "ahead", "dirty", "open"} {
		created := create(t, s, root, name)
		git(t, s, created.Worktree.Path, "push", "-q", "-u", "origin", name)
	}
	write(t, filepath.Join(root+"__worktrees/dirty", "notes"), "wip\n")
	// Work on a line whose upstream went, as after a squash merge, is kept.
	commit(t, s, root+"__worktrees/ahead", "local", "x\n")
	git(t, s, origin, "branch", "-D", "done", "ahead", "dirty")
	out := muxsy(t, s, "worktree", "prune", "--gone", root)
	if !strings.Contains(out, "removed "+root+"__worktrees/done") || !strings.Contains(out, "kept "+root+"__worktrees/dirty") || strings.Contains(out, "open") {
		t.Fatalf("out=%s", out)
	}
	if exists(root+"__worktrees/done") || git(t, s, root, "branch", "--list", "done") != "" {
		t.Fatal("the gone worktree or its line stayed")
	}
	if exists(root+"__worktrees/ahead") || git(t, s, root, "branch", "--list", "ahead") == "" {
		t.Fatal("prune took a line with unmerged work, or kept its clean worktree")
	}
}

func TestAWorktreeRemovingHookVetoesBeforeTeardown(t *testing.T) {
	s := sandbox.New(t)
	s.WriteConfig(`on("worktree.removing", function(ev) return false, "not yet" end)`)
	log := filepath.Join(s.Root, "teardown.log")
	root := newRepo(t, s, `return { teardown = { commands = { "echo torn >> `+log+`" } } }`)
	created := create(t, s, root, "feat")
	if stderr := fails(t, s, "worktree", "remove", "feat"); !strings.Contains(stderr, "not yet") {
		t.Fatalf("stderr=%s", stderr)
	}
	if exists(log) || !exists(created.Worktree.Path) {
		t.Fatal("a vetoed removal tore the worktree down")
	}
}

// A session opened in a worktree while its removal tears it down keeps
// the worktree: the removal checks for sessions once the checkout is moved
// aside, where none can open, and puts it back.
func TestASessionOpenedDuringTeardownKeepsTheWorktree(t *testing.T) {
	s := sandbox.New(t)
	signal := filepath.Join(s.Root, "go")
	root := newRepo(t, s, `return { teardown = { commands = { "while [ ! -f `+signal+` ]; do sleep 0.1; done" } } }`)
	created := create(t, s, root, "feat")
	path := created.Worktree.Path
	removal := s.Command("muxsy", "worktree", "remove", "feat")
	if err := removal.Start(); err != nil {
		t.Fatal(err)
	}
	s.Eventually(10*time.Second, func() (bool, string) { return !sessionExists(s, created.Session), "the session is still there" })
	inState(t, s, path, "removing")
	s.Tmux("new-session", "-d", "-s", "late", "-c", path)
	write(t, signal, "")
	if err := removal.Wait(); err == nil {
		t.Error("the removal reported success")
	}
	if kept := inState(t, s, path, "kept"); !strings.Contains(kept.Reason, "session") {
		t.Errorf("kept for %q", kept.Reason)
	}
	if !exists(path) || !exists(filepath.Join(path, "README")) || !sessionExists(s, "late") {
		t.Error("the checkout of a live session was removed")
	}
}

func TestAnInterruptedRemovalPreservesTheLineAndAnyLiveWorktree(t *testing.T) {
	for _, test := range []struct {
		name   string
		reopen bool
		edit   bool
	}{
		{name: "no live session"},
		{name: "new work while daemon was down", edit: true},
		{name: "opened while daemon was down", reopen: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			s := sandbox.New(t)
			signal := filepath.Join(s.Root, "go")
			root := newRepo(t, s, `return {
				worktree = { on_remove_line = "delete" },
				teardown = { commands = { "while [ ! -f `+signal+` ]; do sleep 0.1; done" } },
			}`)
			created := create(t, s, root, "feat")
			path := created.Worktree.Path
			commit(t, s, path, "notes", "local work\n")
			head := git(t, s, path, "rev-parse", "HEAD")
			removal := s.Command("muxsy", "worktree", "remove", "feat", "--keep-line")
			if err := removal.Start(); err != nil {
				t.Fatal(err)
			}
			s.Eventually(10*time.Second, func() (bool, string) {
				return !sessionExists(s, created.Session), "the session is still there"
			})
			inState(t, s, path, "removing")
			s.StopDaemon()
			_ = removal.Wait()
			notes := filepath.Join(path, "notes")
			if test.edit {
				write(t, notes, "uncommitted after interruption\n")
			}
			if test.reopen {
				s.Tmux("new-session", "-d", "-s", "reopened", "-c", path)
			}
			write(t, signal, "")

			if test.edit {
				inState(t, s, path, "kept")
				if stderr := fails(t, s, "worktree", "remove", "feat"); !strings.Contains(stderr, "has changes") {
					t.Fatalf("retry: %s", stderr)
				}
				if data, err := os.ReadFile(notes); err != nil || string(data) != "uncommitted after interruption\n" {
					t.Fatalf("retry lost the edit: %q, %v", data, err)
				}
			} else if !test.reopen {
				gone(t, s, path)
				if exists(path) {
					t.Error("the finished removal left the checkout on disk")
				}
			} else {
				s.Eventually(20*time.Second, func() (bool, string) {
					found, ok := worktree(t, s, path)
					return !ok || found.State != "removing", "removal has not settled"
				})
				if found, ok := worktree(t, s, path); !ok || found.State != "kept" || !exists(path) || !sessionExists(s, "reopened") {
					t.Errorf("recovery did not preserve the checkout and its session: %+v", found)
				}
			}
			if line := git(t, s, root, "branch", "--format=%(objectname)", "--list", "feat"); line != head {
				t.Errorf("recovery left feat at %q, want %s (--keep-line)", line, head)
			}
		})
	}
}
