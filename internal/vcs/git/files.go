package git

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"unicode"
	"unicode/utf8"

	"github.com/napisani/muxsy/internal/command"
	"github.com/napisani/muxsy/internal/vcs"
)

const listingBytes = 2 << 20

var pageFull = errors.New("file page complete")

type checkoutFiles struct {
	*os.Root
	entry os.FileInfo
	id    string
}

func (l LocalReviews) OpenFiles(ctx context.Context, dir string) (vcs.FileCheckout, error) {
	root, err := l.Root(ctx, dir)
	if err != nil {
		return nil, err
	}
	entry, err := os.Lstat(root)
	if err != nil {
		return nil, err
	}
	if !entry.IsDir() {
		return nil, errors.New("checkout is not a directory")
	}
	pinned, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	opened, err := pinned.Stat(".")
	if err != nil || !os.SameFile(entry, opened) {
		pinned.Close()
		return nil, errors.New("checkout changed while opening Files")
	}
	stat, ok := opened.Sys().(*syscall.Stat_t)
	if !ok {
		pinned.Close()
		return nil, errors.New("checkout identity unavailable")
	}
	return &checkoutFiles{Root: pinned, entry: entry, id: fmt.Sprintf("%d:%d:%s", stat.Dev, stat.Ino, root)}, nil
}

func (l *checkoutFiles) Identity() string { return l.id }

func (l *checkoutFiles) Walk(ctx context.Context, scope string, visit func(string) error) error {
	if scope != "" && !sourcePath(scope) {
		return errors.New("expected a checkout-relative path")
	}
	args := []string{"--no-optional-locks", "--literal-pathspecs", "-C", l.Name(), "-c", "core.fsmonitor=false", "ls-files", "-z", "--cached", "--others", "--exclude-standard", "--deduplicate", "--"}
	if scope != "" {
		args = append(args, scope)
	}
	err := (command.Local{}).ScanNUL(ctx, func(name string) error {
		if !sourcePath(name) {
			return nil
		}
		return visit(name)
	}, "git", args...)
	// Git takes a path, so discard its candidates if it no longer names our open directory.
	current, statErr := os.Lstat(l.Name())
	if statErr != nil || !os.SameFile(l.entry, current) {
		return errors.New("checkout changed; refresh Files")
	}
	return err
}

func regularFile(root *os.Root, name string) (bool, error) {
	for parent := filepath.Dir(name); parent != "."; parent = filepath.Dir(parent) {
		entry, err := root.Lstat(parent)
		if err != nil {
			return false, listingError(err)
		}
		if !entry.IsDir() {
			return false, nil
		}
	}
	entry, err := root.Lstat(name)
	if err != nil {
		return false, listingError(err)
	}
	return entry.Mode().IsRegular(), nil
}

func listingError(err error) error {
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
		return nil
	}
	return fmt.Errorf("inspect worktree entry: %w", err)
}

func (l *checkoutFiles) Paths(ctx context.Context, exact string) ([]string, error) {
	paths := []string{}
	remaining := listingBytes
	err := l.Walk(ctx, exact, func(name string) error {
		if exact != "" && name != exact {
			return nil
		}
		remaining -= len(name) + 1
		if remaining < 0 {
			return errors.New("worktree file names exceed the 2 MiB listing limit")
		}
		ok, err := regularFile(l.Root, name)
		if ok {
			paths = append(paths, name)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	slices.Sort(paths)
	return slices.Compact(paths), nil
}

func fuzzyPath(name, query string) bool {
	for _, ch := range name {
		if len(query) == 0 {
			return true
		}
		want, n := utf8.DecodeRuneInString(query)
		if unicode.ToLower(ch) == want {
			query = query[n:]
		}
	}
	return query == ""
}

func (l *checkoutFiles) Page(ctx context.Context, q vcs.FileQuery) (vcs.FilePage, error) {
	page := vcs.FilePage{Paths: []string{}}
	if q.CountKinds {
		page.KindCounts = vcs.NewKindCounts()
		err := l.Walk(ctx, "", func(name string) error {
			ok, err := regularFile(l.Root, name)
			if ok {
				page.KindCounts[vcs.FileKind(name)]++
			}
			return err
		})
		return page, err
	}
	if q.Kinds != nil && len(q.Kinds) == 0 {
		return page, nil
	}
	limit := 1024
	filter := ""
	if q.Find != nil {
		limit = 200
		filter = strings.ToLower(*q.Find)
	}
	prefix := ""
	if q.Directory != "" {
		prefix = q.Directory + "/"
	}
	seen := map[string]bool{}
	index, size := 0, 0
	err := l.Walk(ctx, q.Directory, func(name string) error {
		relative, ok := strings.CutPrefix(name, prefix)
		if !ok {
			return nil
		}
		child, _, folder := strings.Cut(relative, "/")
		if q.Find != nil {
			if !fuzzyPath(name, filter) {
				return nil
			}
			folder = false
		}
		path := prefix + child
		if folder && seen[path] || !q.Kinds.Includes(name) {
			return nil
		}
		// A folder is visible only after one eligible descendant proves it exists.
		if index < q.Offset && !folder {
			index++
			return nil
		}
		regular, err := regularFile(l.Root, name)
		if err != nil {
			return err
		}
		if !regular {
			if !folder {
				index++
			}
			return nil
		}
		if folder {
			seen[path] = true
		}
		if index < q.Offset {
			index++
			return nil
		}
		if len(page.Paths)+len(page.Directories) >= limit || size >= 1<<20 {
			page.Next = index
			return pageFull
		}
		if folder {
			page.Directories = append(page.Directories, path)
			size += len(path)
		} else {
			page.Paths = append(page.Paths, name)
			size += len(name)
		}
		index++
		return nil
	})
	if err != nil && !errors.Is(err, pageFull) {
		return vcs.FilePage{}, err
	}
	slices.Sort(page.Paths)
	slices.Sort(page.Directories)
	return page, nil
}

func sourcePath(path string) bool {
	if !utf8.ValidString(path) || !filepath.IsLocal(path) || filepath.Clean(path) != path || path == "." {
		return false
	}
	for part := range strings.SplitSeq(path, "/") {
		if strings.EqualFold(part, ".git") {
			return false
		}
	}
	return true
}

func (l *checkoutFiles) Text(path string) (vcs.FileText, error) {
	if !sourcePath(path) {
		return vcs.FileText{}, errors.New("invalid file path")
	}
	text, problem := readWorktreeText(l.Root, path, vcs.MaxSourceBytes)
	if problem != "" {
		return text, errors.New(problem)
	}
	return text, nil
}
