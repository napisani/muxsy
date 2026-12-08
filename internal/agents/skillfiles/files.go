// Package skillfiles reads skill frontmatter without loading skill bodies.
package skillfiles

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"go.yaml.in/yaml/v3"
	"golang.org/x/sys/unix"
)

// File is the metadata adapters use to decide whether a file can be invoked.
type File struct {
	Path, Name, Description string
	Hidden                  bool
}

// Locations goes from dir up to its Git checkout root, closest first. Outside
// Git only dir is a project location.
func Locations(dir string) []string {
	locations := []string{dir}
	for at := dir; ; at = filepath.Dir(at) {
		if _, err := os.Stat(filepath.Join(at, ".git")); err == nil {
			return locations
		}
		parent := filepath.Dir(at)
		if parent == at {
			return locations[:1]
		}
		locations = append(locations, parent)
	}
}

// Layout describes where an agent looks for skill files below a skills root.
type Layout struct {
	Recursive      bool
	RootMarkdown   bool
	NestedMarkdown bool
}

// Roots groups skill directories that use the same file layout.
type Roots struct {
	Dirs   []string
	Layout Layout
}

const (
	maxScanDirs    = 2048
	maxScanItems   = 16384
	maxScanBytes   = 8 << 20
	maxFrontmatter = 32 << 10
)

type scan struct {
	files                 []File
	dirsLeft, entriesLeft int
	bytesLeft             int64
	ancestors             map[string]bool
}

// Read gathers frontmatter in root order. All roots share a scan budget.
// Missing roots and invalid files are skipped; I/O errors fail the scan.
func Read(ctx context.Context, groups ...Roots) ([]File, error) {
	s := scan{
		dirsLeft: maxScanDirs, entriesLeft: maxScanItems, bytesLeft: maxScanBytes,
		ancestors: make(map[string]bool),
	}
	for _, group := range groups {
		for _, dir := range group.Dirs {
			if err := s.collect(ctx, dir, 0, group.Layout); err != nil {
				return nil, fmt.Errorf("scan skill directory %s: %w", dir, err)
			}
		}
	}
	return s.files, nil
}

func (s *scan) collect(ctx context.Context, dir string, depth int, layout Layout) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	real, err := filepath.EvalSymlinks(dir)
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, unix.ELOOP) {
		return nil
	}
	if err != nil {
		return err
	}
	if s.ancestors[real] {
		return nil
	}
	s.ancestors[real] = true
	defer delete(s.ancestors, real)
	entries, err := s.readDir(ctx, real)
	if err != nil {
		return err
	}
	if depth > 0 {
		for _, entry := range entries {
			if entry.Name() != "SKILL.md" || entry.IsDir() {
				continue
			}
			return s.readSkill(filepath.Join(dir, entry.Name()))
		}
	}
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		name := entry.Name()
		if strings.HasPrefix(name, ".") || name == "node_modules" {
			continue
		}
		path := filepath.Join(dir, name)
		isDir := entry.IsDir()
		if entry.Type()&fs.ModeSymlink != 0 {
			info, err := os.Stat(path)
			if errors.Is(err, fs.ErrNotExist) || errors.Is(err, unix.ELOOP) {
				continue
			}
			if err != nil {
				return err
			}
			isDir = info.IsDir()
		}
		if isDir && (depth == 0 || layout.Recursive && depth < 16) {
			if err := s.collect(ctx, path, depth+1, layout); err != nil {
				return err
			}
		} else if !isDir && filepath.Ext(name) == ".md" && (depth == 0 && layout.RootMarkdown || depth > 0 && layout.NestedMarkdown) {
			if err := s.readSkill(path); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *scan) readDir(ctx context.Context, path string) ([]fs.DirEntry, error) {
	if s.dirsLeft == 0 {
		return nil, errors.New("skill scan limit exceeded: directories")
	}
	s.dirsLeft--
	dir, err := os.OpenFile(path, os.O_RDONLY|unix.O_DIRECTORY, 0)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	var entries []fs.DirEntry
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		batch, err := dir.ReadDir(min(128, s.entriesLeft+1))
		if len(batch) > s.entriesLeft {
			return nil, errors.New("skill scan limit exceeded: directory entries")
		}
		s.entriesLeft -= len(batch)
		entries = append(entries, batch...)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
	}
	// Within a root, traversal order breaks duplicate command ties.
	slices.SortFunc(entries, func(a, b fs.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
	return entries, nil
}

func (s *scan) readSkill(path string) error {
	// An untrusted checkout can contain a FIFO named SKILL.md.
	file, err := os.OpenFile(path, os.O_RDONLY|unix.O_NONBLOCK, 0)
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, unix.ELOOP) {
		return nil
	}
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return nil
	}
	if s.bytesLeft == 0 {
		return errors.New("skill scan limit exceeded: frontmatter bytes")
	}
	limit := min(maxFrontmatter, s.bytesLeft)
	source := &io.LimitedReader{R: file, N: limit}
	found, err := readFrontmatter(path, source)
	s.bytesLeft -= limit - source.N
	if err != nil {
		return fmt.Errorf("read skill %s: %w", path, err)
	}
	if found.Path != "" {
		s.files = append(s.files, found)
	} else if limit < maxFrontmatter && source.N == 0 {
		return errors.New("skill scan limit exceeded: frontmatter bytes")
	}
	return nil
}

func readFrontmatter(path string, source io.Reader) (File, error) {
	lines := bufio.NewScanner(source)
	if !lines.Scan() || lines.Text() != "---" {
		return File{}, lines.Err()
	}
	var data bytes.Buffer
	for lines.Scan() {
		line := lines.Text()
		if line == "---" {
			var parsed struct {
				Name        string `yaml:"name"`
				Description string `yaml:"description"`
				Invocable   *bool  `yaml:"user-invocable"`
			}
			if err := yaml.Unmarshal(data.Bytes(), &parsed); err != nil {
				return File{}, nil
			}
			description := strings.Map(func(r rune) rune {
				if unicode.IsControl(r) && !unicode.IsSpace(r) {
					return -1
				}
				return r
			}, parsed.Description)
			return File{
				Path: path, Name: strings.TrimSpace(parsed.Name),
				Description: strings.Join(strings.Fields(description), " "),
				Hidden:      parsed.Invocable != nil && !*parsed.Invocable,
			}, nil
		}
		data.WriteString(line)
		data.WriteByte('\n')
	}
	return File{}, lines.Err()
}
