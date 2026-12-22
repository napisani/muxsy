package git

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/napisani/muxsy/internal/comparison"
	"github.com/napisani/muxsy/internal/vcs"
)

func readWorktree(t *testing.T, dir string, query vcs.DiffQuery) (vcs.Diff, error) {
	t.Helper()
	review, err := comparison.OpenWorktree(t.Context(), LocalReviews{}, dir)
	if err != nil {
		return vcs.Diff{}, err
	}
	return review.Read(t.Context(), query)
}

func TestWorktreeReviewKeepsTheBaseButReadsLiveEdits(t *testing.T) {
	root := repo(t)
	review, err := comparison.OpenWorktree(t.Context(), LocalReviews{}, root)
	if err != nil {
		t.Fatal(err)
	}
	commit(t, root, "README", "committed\n", "new base")
	if err := os.WriteFile(filepath.Join(root, "README"), []byte("live\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, query := range []vcs.DiffQuery{{}, {Path: "README", FullContext: true}, {Contains: regexp.MustCompile("live")}} {
		got, err := review.Read(t.Context(), query)
		if err != nil || len(got.Files) != 1 || !strings.Contains(got.Files[0].Patch, "-hello\n+live") {
			t.Fatalf("original base: %+v, %v", got, err)
		}
	}
	fresh, err := readWorktree(t, root, vcs.DiffQuery{})
	if err != nil || len(fresh.Files) != 1 || !strings.Contains(fresh.Files[0].Patch, "-committed\n+live") {
		t.Fatalf("fresh review: %+v, %v", fresh, err)
	}
}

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
	changes, err := readWorktree(t, checkout, vcs.DiffQuery{})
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
	matches, err := readWorktree(t, checkout, vcs.DiffQuery{Contains: regexp.MustCompile("needle")})
	if err != nil || len(matches.Files) != 1 || matches.Files[0].Path != "README" || matches.Unsearched != 1 {
		t.Fatalf("matches = %+v, error = %v", matches, err)
	}
	if _, err := os.Stat(filepath.Join(checkout, "filter-ran")); !os.IsNotExist(err) {
		t.Fatalf("clean filter ran: %v", err)
	}
}

func TestWorktreeChangesBeforeTheFirstCommit(t *testing.T) {
	root := t.TempDir()
	run(t, root, "init", "-q", "-b", "main")
	for _, name := range []string{"staged", "untracked"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(name+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	run(t, root, "add", "staged")
	changes, err := readWorktree(t, root, vcs.DiffQuery{})
	if err != nil || len(changes.Files) != 2 {
		t.Fatalf("before first commit: %+v, %v", changes, err)
	}
	if changes.Files[0].Status != "added" || changes.Files[1].Status != "untracked" {
		t.Fatalf("initial changes: %+v", changes.Files)
	}
	if got := run(t, root, "status", "--porcelain"); got != "A  staged\n?? untracked" {
		t.Fatalf("review changed the checkout: %q", got)
	}
}

func TestMissingBaseIsNotAnEmptyTree(t *testing.T) {
	root := repo(t)
	missing := strings.Repeat("1", len(run(t, root, "rev-parse", "HEAD")))
	head := filepath.Join(root, ".git", "HEAD")
	if err := os.WriteFile(head, []byte(missing+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readWorktree(t, root, vcs.DiffQuery{}); err == nil {
		t.Fatal("missing commit treated as the initial tree")
	}
}

func TestReviewPathsMustBeExactAndLocal(t *testing.T) {
	root := repo(t)
	review, err := comparison.OpenWorktree(t.Context(), LocalReviews{}, root)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{".", "../README", filepath.Join(root, "README"), "src/../README"} {
		if _, err := review.Read(t.Context(), vcs.DiffQuery{Path: path}); err == nil {
			t.Fatalf("accepted path %q", path)
		}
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
	all, err := readWorktree(t, root, vcs.DiffQuery{})
	if err != nil || len(all.Files) != 303 || !all.Files[0].Deferred || !all.Files[302].Deferred {
		t.Fatalf("listed %d changes: %v", len(all.Files), err)
	}
	readme, err := readWorktree(t, root, vcs.DiffQuery{Path: "README"})
	if err != nil || len(readme.Files) != 1 || !strings.Contains(readme.Files[0].Patch, "+changed") {
		t.Fatalf("readme = %+v, error = %v", readme, err)
	}
	large, err := readWorktree(t, root, vcs.DiffQuery{Path: "large.txt"})
	if err != nil || len(large.Files) != 1 || large.Files[0].Deferred || large.Files[0].Problem == "" {
		t.Fatalf("large file = %+v, error = %v", large, err)
	}
	literal, err := readWorktree(t, root, vcs.DiffQuery{Path: "scratch-*.txt"})
	if err != nil || len(literal.Files) != 0 {
		t.Fatalf("literal path = %+v, error = %v", literal, err)
	}
}

func TestSelectedRenameCanRevealTheWholeComparison(t *testing.T) {
	root := repo(t)
	rows := make([]string, 90)
	for i := range rows {
		rows[i] = fmt.Sprintf("original line %d\n", i+1)
	}
	commit(t, root, "old name.txt", strings.Join(rows, ""), "context fixture")
	run(t, root, "mv", "old name.txt", "new name.txt")
	rows[44] = "changed line\n"
	if err := os.WriteFile(filepath.Join(root, "new name.txt"), []byte(strings.Join(rows, "")), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, query := range []vcs.DiffQuery{{}, {Path: "new name.txt"}, {Path: "new name.txt", FullContext: true}} {
		result, err := readWorktree(t, root, query)
		if err != nil || len(result.Files) != 1 {
			t.Fatalf("%+v: %+v, %v", query, result, err)
		}
		file := result.Files[0]
		if file.PreviousPath != "old name.txt" || file.Path != "new name.txt" || !strings.Contains(file.Patch, "-original line 45\n+changed line") {
			t.Fatalf("%+v: %+v", query, file)
		}
		if strings.Contains(file.Patch, " original line 1\n") != query.FullContext || strings.Contains(file.Patch, " original line 90\n") != query.FullContext {
			t.Fatalf("the first and last lines must appear only in full context: %+v", query)
		}
	}
	for _, path := range []string{"README", "old name.txt"} {
		result, err := readWorktree(t, root, vcs.DiffQuery{Path: path, FullContext: true})
		if err != nil || len(result.Files) != 0 {
			t.Fatalf("context for a path not in the change list: %+v, %v", result, err)
		}
	}
}

func TestFullContextIncludesExactRenamesButNotUnchangedPaths(t *testing.T) {
	root := repo(t)
	commit(t, root, "original.txt", "unchanged text\n", "original")
	run(t, root, "mv", "original.txt", "renamed.txt")
	result, err := readWorktree(t, root, vcs.DiffQuery{Path: "renamed.txt", FullContext: true})
	if err != nil || len(result.Files) != 1 {
		t.Fatalf("full context: %+v %v", result, err)
	}
	if file := result.Files[0]; file.PreviousPath != "original.txt" || !strings.Contains(file.Patch, "@@ -1,1 +1,1 @@\n unchanged text\n") {
		t.Fatalf("missing the text of the rename: %+v", file)
	}
	if _, err := readWorktree(t, root, vcs.DiffQuery{FullContext: true}); err == nil {
		t.Fatal("full context without an exact path was accepted")
	}
}

func TestFullContextLimitsAnExcessiveNumberOfShortRowsToTheOnesAroundTheChange(t *testing.T) {
	root := repo(t)
	body := strings.Repeat("same\n", contextRows+1)
	commit(t, root, "long.txt", body, "original")
	if err := os.WriteFile(filepath.Join(root, "long.txt"), []byte(body+"new\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	result, err := readWorktree(t, root, vcs.DiffQuery{Path: "long.txt", FullContext: true})
	if err != nil || len(result.Files) != 1 || result.Files[0].Problem != "" || !strings.Contains(result.Files[0].Patch, "+new\n") {
		t.Fatalf("expected the change with bounded context, got %+v, %v", result.Files, err)
	}
	if rows := strings.Count(result.Files[0].Patch, "\n"); rows > contextRows {
		t.Fatalf("%d rows exceed the limit of %d", rows, contextRows)
	}
}

func TestFullContextOfAFileTooLargeToReadWholeCoversTheLinesAroundItsChanges(t *testing.T) {
	root := repo(t)
	rows := make([]string, 40_000)
	for i := range rows {
		rows[i] = fmt.Sprintf("row %d filler filler filler filler\n", i+1)
	}
	commit(t, root, "lock.txt", strings.Join(rows, ""), "original")
	rows[20_000] = "changed row\n"
	if err := os.WriteFile(filepath.Join(root, "lock.txt"), []byte(strings.Join(rows, "")), 0o600); err != nil {
		t.Fatal(err)
	}
	result, err := readWorktree(t, root, vcs.DiffQuery{Path: "lock.txt", FullContext: true})
	if err != nil || len(result.Files) != 1 {
		t.Fatalf("full context: %+v, %v", result, err)
	}
	file := result.Files[0]
	if file.Problem != "" || !strings.Contains(file.Patch, "+changed row\n") {
		t.Fatalf("expected the change, got problem %q", file.Problem)
	}
	if !strings.Contains(file.Patch, " row 18000 ") || !strings.Contains(file.Patch, " row 22000 ") {
		t.Fatal("the lines far from the change were not opened")
	}
	if strings.Contains(file.Patch, " row 1 ") || strings.Contains(file.Patch, " row 40000 ") {
		t.Fatal("a file over the limit was read whole")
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
	changes, err := readWorktree(t, root, vcs.DiffQuery{})
	if err != nil || len(changes.Files) != 1 || changes.Files[0].Path != "README" {
		t.Fatalf("changes = %+v, error = %v", changes, err)
	}
}
