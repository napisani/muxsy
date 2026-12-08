package git

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/napisani/muxsy/internal/vcs"
)

func TestWorktreeChangesReadTheSelectedCheckoutWithoutRunningFilters(t *testing.T) {
	root := repo(t)
	checkout := filepath.Join(t.TempDir(), "linked")
	run(t, root, "worktree", "add", "-b", "review", checkout)
	write := func(path, contents string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(checkout, path), []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("README", "staged\n")
	run(t, checkout, "add", "README")
	write("README", "staged\nneedle\n")
	write("new file.txt", "New fixture\n")
	write(".gitattributes", "README filter=fixture\n")
	run(t, checkout, "config", "filter.fixture.clean", "touch filter-ran; cat")
	run(t, checkout, "config", "filter.fixture.required", "true")
	if err := os.Symlink(filepath.Join(root, "README"), filepath.Join(checkout, "a-link")); err != nil {
		t.Fatal(err)
	}
	changes, err := WorktreeChanges(t.Context(), checkout, vcs.DiffQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if len(changes.Files) != 4 || changes.Files[0].Path != "README" || !strings.Contains(changes.Files[0].Patch, "-hello\n+staged\n+needle") {
		t.Fatalf("changes = %+v", changes)
	}
	for _, file := range changes.Files {
		if file.Path == "a-link" && (file.Patch != "" || file.Problem == "") {
			t.Fatalf("symlink preview = %+v", file)
		}
		if file.Path == "new file.txt" && (file.Status != "untracked" || !strings.Contains(file.Patch, "+New fixture")) {
			t.Fatalf("untracked preview = %+v", file)
		}
	}
	matches, err := WorktreeChanges(t.Context(), checkout, vcs.DiffQuery{Contains: regexp.MustCompile("needle")})
	if err != nil || len(matches.Files) != 1 || matches.Files[0].Path != "README" || matches.Unsearched != 1 {
		t.Fatalf("matches = %+v, error = %v", matches, err)
	}
	if _, err := os.Stat(filepath.Join(checkout, "filter-ran")); !os.IsNotExist(err) {
		t.Fatalf("clean filter ran: %v", err)
	}
}

func TestLargeChangesStillListFilesAndLoadSmallPatches(t *testing.T) {
	root := repo(t)
	commit(t, root, "large.txt", "original\n", "large fixture")
	write := func(path, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, path), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("large.txt", strings.Repeat("generated fixture row\n", 60_000))
	write("README", "changed\n")
	for i := range 301 {
		write(fmt.Sprintf("scratch-%03d.txt", i), "scratch\n")
	}
	all, err := WorktreeChanges(t.Context(), root, vcs.DiffQuery{})
	if err != nil || len(all.Files) != 303 || !all.Files[0].Deferred || !all.Files[302].Deferred {
		t.Fatalf("listed %d changes: %v", len(all.Files), err)
	}
	readme, err := WorktreeChanges(t.Context(), root, vcs.DiffQuery{Path: "README"})
	if err != nil || len(readme.Files) != 1 || !strings.Contains(readme.Files[0].Patch, "+changed") {
		t.Fatalf("readme = %+v, error = %v", readme, err)
	}
	large, err := WorktreeChanges(t.Context(), root, vcs.DiffQuery{Path: "large.txt"})
	if err != nil || len(large.Files) != 1 || large.Files[0].Deferred || large.Files[0].Problem == "" {
		t.Fatalf("large file = %+v, error = %v", large, err)
	}
	literal, err := WorktreeChanges(t.Context(), root, vcs.DiffQuery{Path: "scratch-*.txt"})
	if err != nil || len(literal.Files) != 0 {
		t.Fatalf("literal path = %+v, error = %v", literal, err)
	}
}

func TestWorktreeChangesHandleTypeAndModeChanges(t *testing.T) {
	root := repo(t)
	name := filepath.Join(root, "README")
	if err := os.Remove(name); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("elsewhere", name); err != nil {
		t.Fatal(err)
	}
	changes, err := WorktreeChanges(t.Context(), root, vcs.DiffQuery{})
	if err != nil || len(changes.Files) != 1 || changes.Files[0].Path != "README" {
		t.Fatalf("changes = %+v, error = %v", changes, err)
	}
}
