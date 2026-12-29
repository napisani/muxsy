package git

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/napisani/muxsy/internal/command"
	"github.com/napisani/muxsy/internal/vcs"
)

func TestStandingCountsWhatOnlyThisCheckoutHas(t *testing.T) {
	g, root, ctx := newGit(t), repo(t), context.Background()
	check := func(when, base, published string, want vcs.Standing) {
		t.Helper()
		if got, err := g.Standing(ctx, root, base, published); err != nil || got != want {
			t.Errorf("%s: %+v %v, want %+v", when, got, err, want)
		}
	}
	check("a repository with nowhere to push", "main", "", vcs.Standing{})

	origin := filepath.Join(t.TempDir(), "origin.git")
	run(t, root, "clone", "-q", "--bare", root, origin)
	run(t, root, "remote", "add", "origin", origin)
	run(t, root, "fetch", "-q", "origin")
	run(t, root, "checkout", "-q", "-b", "fix")
	check("a new branch", "", "", vcs.Standing{Base: "main"})

	commit(t, root, "one", "1", "one")
	commit(t, root, "two", "2", "two")
	if err := os.WriteFile(filepath.Join(root, "README"), []byte("edited"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "new"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"new/a", "new/b"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("new"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	check("two commits, an edit and a directory of two new files", "main", "", vcs.Standing{Base: "main", Uncommitted: 3, Ahead: 2})
	first := run(t, root, "rev-parse", "HEAD~1")
	check("a review that has the first", "main", first, vcs.Standing{Base: "main", Uncommitted: 3, Ahead: 1})
	check("a review whose version was never fetched", "main", "1111111111111111111111111111111111111111", vcs.Standing{Base: "main", Uncommitted: 3, Ahead: 2})

	run(t, root, "push", "-q", "origin", "HEAD:other")
	run(t, root, "fetch", "-q", "origin")
	check("pushed under another name", "main", "", vcs.Standing{Base: "main", Uncommitted: 3})

	run(t, root, "stash", "-q", "-u")
	run(t, root, "checkout", "-q", "main")
	commit(t, root, "three", "3", "three")
	run(t, root, "push", "-q", "origin", "main")
	run(t, root, "checkout", "-q", "fix")
	check("a base that moved on", "main", "", vcs.Standing{Base: "main", Behind: 1})
	if got, err := g.Standing(ctx, root, "gone", ""); err != nil || got != (vcs.Standing{Base: "gone"}) {
		t.Errorf("a base the remote does not have: %+v %v", got, err)
	}
}

// failing is git that times out on one of its commands.
type failing struct {
	command.Local
	on string
}

func (f failing) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	if slices.Contains(args, f.on) {
		return nil, context.DeadlineExceeded
	}
	return f.Local.Run(ctx, name, args...)
}

// Work that could not be counted is not work that is not there.
func TestAStandingThatCannotBeReadIsAnError(t *testing.T) {
	root := repo(t)
	run(t, root, "remote", "add", "origin", root)
	for _, on := range []string{"status", "remote", "rev-parse", "rev-list"} {
		if got, err := New(failing{on: on}).Standing(t.Context(), root, "main", ""); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("%s timed out: %+v %v", on, got, err)
		}
	}
	if _, err := New(failing{on: "rev-parse"}).Find(t.Context(), root); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("finding the checkout: %v", err)
	}
}
