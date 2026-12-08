package apiclient

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPrepareMakesTheDirectoryPrivate(t *testing.T) {
	// A test's own temporary directory can exceed the socket path limit.
	base, err := os.MkdirTemp("/tmp", "mxp")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(base) })
	dir := filepath.Join(base, "run")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := (Paths{Dir: dir}).Prepare(); err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Stat(dir); info.Mode().Perm() != 0o700 {
		t.Fatalf("mode=%v", info.Mode())
	}
	link := filepath.Join(base, "link")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	if err := (Paths{Dir: link}).Prepare(); err == nil {
		t.Fatal("prepared a symlinked directory")
	}
	long := Paths{Dir: "/tmp/" + strings.Repeat("d", 100)}
	var tooLong *PathTooLongError
	if err := long.Prepare(); !errors.As(err, &tooLong) {
		t.Fatalf("long path err=%v", err)
	}
}

func TestTryLockRefusesASecondHolderUntilReleased(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lock")
	first, err := TryLock(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := TryLock(path); !errors.Is(err, ErrLocked) {
		t.Fatalf("second err=%v", err)
	}
	_ = first.Close()
	second, err := TryLock(path)
	if err != nil {
		t.Fatalf("after release: %v", err)
	}
	_ = second.Close()
}

func TestDefaultPathsDependOnHomeAlone(t *testing.T) {
	t.Setenv("MUXSY_RUNTIME_DIR", "")
	t.Setenv("HOME", "/home/someone")
	t.Setenv("XDG_CACHE_HOME", "/elsewhere")
	paths, err := DefaultPaths()
	if err != nil || !strings.HasPrefix(paths.Dir, "/home/someone/") || !strings.HasSuffix(paths.Dir, "muxsy") {
		t.Fatalf("paths=%+v err=%v", paths, err)
	}
	t.Chdir(t.TempDir())
	t.Setenv("MUXSY_RUNTIME_DIR", "run")
	paths, err = DefaultPaths()
	if err != nil || !filepath.IsAbs(paths.Dir) || filepath.Base(paths.Dir) != "run" {
		t.Fatalf("relative override=%+v err=%v", paths, err)
	}
}
