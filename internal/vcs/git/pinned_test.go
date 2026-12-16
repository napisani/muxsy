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

func pin(t *testing.T, root, before, after string) comparison.Review {
	t.Helper()
	review, err := comparison.OpenPinned(LocalReviews{}, vcs.Baseline{Root: root, Version: before}, after)
	if err != nil {
		t.Fatal(err)
	}
	return review
}

func TestPinnedExactRenameUsesOriginalContentWithNoLocalFile(t *testing.T) {
	root := repo(t)
	before := run(t, root, "rev-parse", "HEAD")
	run(t, root, "mv", "README", "README.txt")
	run(t, root, "commit", "-qm", "rename")
	review := pin(t, root, before, run(t, root, "rev-parse", "HEAD"))
	run(t, root, "rm", "README.txt")
	got, err := review.Read(t.Context(), vcs.DiffQuery{Path: "README.txt", FullContext: true})
	if err != nil || len(got.Files) != 1 || got.Files[0].PreviousPath != "README" || !strings.Contains(got.Files[0].Patch, " hello\n") {
		t.Fatalf("rename context: %+v, %v", got, err)
	}
}

func TestPinnedReviewNeverReadsCheckoutEdits(t *testing.T) {
	root := repo(t)
	body := strings.Repeat("unchanged line\n", 60)
	commit(t, root, "old name", "first\n"+body+"before\n", "before rename")
	before := run(t, root, "rev-parse", "HEAD")
	run(t, root, "mv", "old name", "new name")
	commit(t, root, "new name", "first\n"+body+"published\n", "rename")
	run(t, root, "rm", "README")
	commit(t, root, "new\nfile", "published\n", "replacement")
	after := run(t, root, "rev-parse", "HEAD")
	review := pin(t, root, before, after)
	commit(t, root, "new name", "unpublished\n", "local commit")
	run(t, root, "rm", "new\nfile")
	for _, name := range []string{"README", "new name", "extra"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("draft\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, ".gitattributes"), []byte("* -diff\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	status := run(t, root, "status", "--porcelain")
	all, err := review.Read(t.Context(), vcs.DiffQuery{})
	if err != nil || len(all.Files) != 3 {
		t.Fatalf("published list: %+v, %v", all, err)
	}
	for _, file := range all.Files {
		switch file.Path {
		case "README":
			if file.Status != "deleted" || !strings.Contains(file.Patch, "-hello") {
				t.Fatalf("deletion: %+v", file)
			}
		case "new name":
			if file.PreviousPath != "old name" || strings.Contains(file.Patch, " first\n") {
				t.Fatalf("rename preview: %+v", file)
			}
		case "new\nfile":
			if file.Status != "added" || !strings.Contains(file.Patch, "+published") {
				t.Fatalf("addition: %+v", file)
			}
		default:
			t.Fatalf("checkout leaked into review: %q", file.Path)
		}
	}
	context, err := review.Read(t.Context(), vcs.DiffQuery{Path: "new name", FullContext: true})
	if err != nil || len(context.Files) != 1 || !strings.Contains(context.Files[0].Patch, " first\n") ||
		!strings.Contains(context.Files[0].Patch, "-before\n+published") {
		t.Fatalf("rename context: %+v, %v", context, err)
	}
	for pattern, want := range map[string]int{"^first": 1, "published": 2, "draft|unpublished|hello|before": 0} {
		got, err := review.Read(t.Context(), vcs.DiffQuery{Contains: regexp.MustCompile(pattern)})
		if err != nil || len(got.Files) != want || got.Unsearched != 0 {
			t.Fatalf("search %q: %+v, %v", pattern, got, err)
		}
	}
	if got := run(t, root, "status", "--porcelain"); got != status {
		t.Fatalf("changed checkout: %q", got)
	}
}

func TestPinnedSearchSkipsLinksBinaryAndOversizedBlobs(t *testing.T) {
	root := repo(t)
	before := run(t, root, "rev-parse", "HEAD")
	if err := os.Symlink("needle", filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	run(t, root, "add", "link")
	run(t, root, "update-index", "--add", "--cacheinfo", "160000,"+strings.Repeat("1", len(before))+",submodule")
	commit(t, root, "binary", "needle\x00", "binary")
	commit(t, root, "large", strings.Repeat("needle\n", 160000), "over preview limit")
	commit(t, root, "small", "needle\n", "text")
	after := run(t, root, "rev-parse", "HEAD^{tree}")
	review := pin(t, root, before, after)
	found, err := review.Read(t.Context(), vcs.DiffQuery{Contains: regexp.MustCompile("needle")})
	if err != nil || len(found.Files) != 1 || found.Files[0].Path != "small" || !found.Files[0].Deferred || found.Unsearched != 4 {
		t.Fatalf("search over deferred files: %+v, %v", found, err)
	}
	one, err := review.Read(t.Context(), vcs.DiffQuery{Path: "small"})
	if err != nil || len(one.Files) != 1 || !strings.Contains(one.Files[0].Patch, "+needle") {
		t.Fatalf("deferred file: %+v, %v", one, err)
	}
}

func TestPinnedSearchCountsUnsearchedPathsAndCanReadOneBeyondTheLimit(t *testing.T) {
	root := repo(t)
	before := run(t, root, "rev-parse", "HEAD")
	for i := range previewFiles {
		path := filepath.Join(root, fmt.Sprintf("file-%03d", i))
		if err := os.WriteFile(path, []byte("other\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	run(t, root, "add", ".")
	commit(t, root, "last", "match\n", "more files than the search budget")
	review := pin(t, root, before, run(t, root, "rev-parse", "HEAD"))
	query := vcs.DiffQuery{Contains: regexp.MustCompile("match")}
	got, err := review.Read(t.Context(), query)
	if err != nil || len(got.Files) != 0 || got.Unsearched != 1 {
		t.Fatalf("bounded search: %+v, %v", got, err)
	}
	query.Path = "last"
	got, err = review.Read(t.Context(), query)
	if err != nil || len(got.Files) != 1 || got.Files[0].Path != "last" || got.Unsearched != 0 {
		t.Fatalf("exact search: %+v, %v", got, err)
	}
}

func TestPinnedReviewIgnoresLocalReplacementsAndUsesOnlyTreeishObjects(t *testing.T) {
	root := repo(t)
	before := run(t, root, "rev-parse", "HEAD")
	commit(t, root, "README", "after\n", "published")
	after := run(t, root, "rev-parse", "HEAD")
	oldBlob := run(t, root, "rev-parse", before+":README")
	newBlob := run(t, root, "rev-parse", after+":README")
	run(t, root, "replace", after, before)
	review := pin(t, root, before, after)
	got, err := review.Read(t.Context(), vcs.DiffQuery{Contains: regexp.MustCompile("after")})
	if err != nil || len(got.Files) != 1 || !strings.Contains(got.Files[0].Patch, "-hello\n+after") {
		t.Fatalf("local replacement changed a pinned review: %+v, %v", got, err)
	}
	blobs := pin(t, root, oldBlob, newBlob)
	if _, err := blobs.Read(t.Context(), vcs.DiffQuery{}); err == nil {
		t.Fatal("accepted two blobs as checkout versions")
	}
}

func TestPinnedReviewRejectsMutableAndUnavailableEndpoints(t *testing.T) {
	root := repo(t)
	before := run(t, root, "rev-parse", "HEAD")
	for _, invalid := range []string{"HEAD", before[:10], "--stat", strings.Repeat("1", len(before))} {
		for _, pair := range [][2]string{{before, invalid}, {invalid, before}} {
			review, err := comparison.OpenPinned(LocalReviews{}, vcs.Baseline{Root: root, Version: pair[0]}, pair[1])
			if err == nil {
				_, err = review.Read(t.Context(), vcs.DiffQuery{})
			}
			if err == nil {
				t.Fatalf("accepted invalid endpoints %q", pair)
			}
		}
	}
}
