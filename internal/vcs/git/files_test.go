package git

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/napisani/muxsy/internal/vcs"
)

func openFiles(t *testing.T, root string) vcs.FileCheckout {
	t.Helper()
	files, err := (LocalReviews{}).OpenFiles(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { files.Close() })
	return files
}

func TestPinnedCheckoutAndRejectedBytes(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "app")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	run(t, root, "init", "-q")
	data := []byte("binary\x00data")
	if err := os.WriteFile(filepath.Join(root, "asset"), data, 0600); err != nil {
		t.Fatal(err)
	}
	files := openFiles(t, root)
	if err := os.Rename(root, filepath.Join(dir, "original")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	run(t, root, "init", "-q")
	if err := os.WriteFile(filepath.Join(root, "asset"), []byte("replacement"), 0600); err != nil {
		t.Fatal(err)
	}
	if files.Identity() == openFiles(t, root).Identity() {
		t.Fatal("replacement retained identity")
	}
	read, err := files.Text("asset")
	if err == nil || read.BytesRead != len(data) || read.Data != nil {
		t.Fatalf("rejected asset: %+v %v", read, err)
	}
	if _, err := files.Page(t.Context(), vcs.FileQuery{}); err == nil {
		t.Fatal("accepted changed root")
	}
}

func TestFileInspectionFailure(t *testing.T) {
	dir, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir.Close()
	if _, err := regularFile(dir, "src/app.go"); err == nil {
		t.Fatal("silently omitted unreadable directory")
	}
}

func TestFilePagesBeyondLegacyListingLimit(t *testing.T) {
	root := repo(t)
	dir := strings.Repeat("directory", 22)
	folder := filepath.Join(root, dir)
	if err := os.Mkdir(folder, 0700); err != nil {
		t.Fatal(err)
	}
	for i := range 10000 {
		if err := os.WriteFile(filepath.Join(folder, fmt.Sprintf("report-%05d.txt", i)), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	l := openFiles(t, root)
	top, err := l.Page(t.Context(), vcs.FileQuery{})
	if err != nil || !slices.Equal(top.Directories, []string{dir}) || !slices.Equal(top.Paths, []string{"README"}) || top.Next != 0 {
		t.Fatalf("root: %+v %v", top, err)
	}
	first, err := l.Page(t.Context(), vcs.FileQuery{Directory: dir})
	if err != nil || len(first.Paths) != 1024 || first.Next != 1024 {
		t.Fatalf("first: count=%d next=%d %v", len(first.Paths), first.Next, err)
	}
	second, err := l.Page(t.Context(), vcs.FileQuery{Directory: dir, Offset: first.Next})
	if err != nil || len(second.Paths) != 1024 || second.Paths[0] != dir+"/report-01024.txt" {
		t.Fatalf("second: count=%d %v", len(second.Paths), err)
	}
	counts, err := l.Page(t.Context(), vcs.FileQuery{CountKinds: true})
	if err != nil || counts.KindCounts["Implementation"] != 10001 || counts.KindCounts["Tests"] != 0 || len(counts.Paths) != 0 {
		t.Fatalf("counts: %+v %v", counts.KindCounts, err)
	}
	filter := "RPT09999"
	result, err := l.Page(t.Context(), vcs.FileQuery{Find: &filter})
	if err != nil || !slices.Equal(result.Paths, []string{dir + "/report-09999.txt"}) {
		t.Fatalf("filter: %v %v", result, err)
	}
}

func TestFilesUseTheSameEligibilityForListingAndDirectReads(t *testing.T) {
	root := repo(t)
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	commit(t, root, "tracked.log", "retained", "tracked before ignored")
	write(".gitignore", "*.log\nprivate/\n")
	write(".hidden", "new")
	write("skip.log", "ignored")
	write("a[1]", "literal")
	if err := os.Mkdir(filepath.Join(root, "private"), 0700); err != nil {
		t.Fatal(err)
	}
	write("private/data", "ignored")
	if err := os.Mkdir(filepath.Join(root, "src"), 0700); err != nil {
		t.Fatal(err)
	}
	commit(t, root, "src/data", "original", "tracked")
	if err := os.Rename(filepath.Join(root, "src"), filepath.Join(root, "private", "original")); err != nil {
		t.Fatal(err)
	}
	for name, dest := range map[string]string{"src": "private", "link": "skip.log", "outside": "../"} {
		if err := os.Symlink(dest, filepath.Join(root, name)); err != nil {
			t.Fatal(err)
		}
	}
	source := openFiles(t, root)
	got, err := source.Paths(t.Context(), "")
	if err != nil || !slices.Equal(got, []string{".gitignore", ".hidden", "README", "a[1]", "tracked.log"}) {
		t.Fatalf("paths: %q %v", got, err)
	}
	page, err := source.Page(t.Context(), vcs.FileQuery{})
	if err != nil || !slices.Equal(page.Paths, got) || len(page.Directories) != 0 {
		t.Fatalf("root page included a hidden path: %+v %v", page, err)
	}
	counts, err := source.Page(t.Context(), vcs.FileQuery{CountKinds: true})
	if err != nil || counts.KindCounts["Implementation"] != len(got) {
		t.Fatalf("counts include hidden paths: %+v %v", counts.KindCounts, err)
	}
	for _, scope := range []string{".git", "../outside", "/etc"} {
		if _, err := source.Page(t.Context(), vcs.FileQuery{Directory: scope}); err == nil {
			t.Fatalf("allowed %q", scope)
		}
	}
	for _, name := range got {
		selected, err := source.Paths(t.Context(), name)
		if err != nil || !slices.Equal(selected, []string{name}) {
			t.Errorf("select %s: %v %v", name, selected, err)
		}
	}
	for _, name := range []string{"../secret", "/tmp/x", ".git/config", "link", "outside/data", "src/data", "skip.log", "private/data", "*", "a[?]"} {
		selected, _ := source.Paths(t.Context(), name)
		if len(selected) > 0 {
			t.Errorf("selected %s: %q", name, selected)
		}
	}
	if _, err := source.Text("src/data"); err == nil {
		t.Fatal("followed a parent directory symlink")
	}
}
