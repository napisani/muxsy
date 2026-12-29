package forge_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// implementation is what only GitHub has. A pull request may still be named
// as an example of a review, in help text and comments.
var implementation = regexp.MustCompile(`(?i:\bgithub\b)|\bgh\b|PullRequest|pullRequest|\bpull_request|refs/(pull|heads|remotes)/`)

// importPath is a module, or muxsy's own address, whoever hosts its code.
var importPath = regexp.MustCompile(`^\s*([\w.]+ )?"github\.com/[^"]+"$|github\.com/(napisani|nicobailon|golang)/`)

// Only the forge's package and the program's wiring know GitHub, and only the
// version control package knows Git's refs, so another of either needs no
// change elsewhere.
func TestOnlyTheForgesPackageNamesGitHub(t *testing.T) {
	root := filepath.Join("..", "..")
	owners := map[string]bool{
		filepath.Join(root, "internal", "forge"):      true,
		filepath.Join(root, "internal", "vcs", "git"): true,
		filepath.Join(root, "cmd", "muxsy"):           true,
		filepath.Join(root, "web", "preview"):         true,
		filepath.Join(root, "web", "tools"):           true,
	}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			hidden := strings.HasPrefix(entry.Name(), ".") && path != root
			if owners[path] || hidden || entry.Name() == "node_modules" || entry.Name() == "dist" {
				return filepath.SkipDir
			}
			// A nested module, such as the e2e suite, is not muxsy's own code.
			if _, err := os.Stat(filepath.Join(path, "go.mod")); err == nil && path != root {
				return filepath.SkipDir
			}
			return nil
		}
		name := entry.Name()
		code := strings.HasSuffix(name, ".go") || strings.HasSuffix(name, ".ts") || strings.HasSuffix(name, ".tsx")
		if !code || strings.HasSuffix(name, "_test.go") || strings.Contains(name, ".test.") {
			return nil
		}
		source, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for number, line := range strings.Split(string(source), "\n") {
			if found := implementation.FindString(line); found != "" && !importPath.MatchString(line) {
				t.Errorf("%s:%d says %q; ask internal/forge or internal/vcs", path, number+1, found)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestOnlyTheProgramChoosesGitHub(t *testing.T) {
	root := filepath.Join("..", "..", "internal")
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		source, err := os.ReadFile(path)
		if err == nil && strings.Contains(string(source), `muxsy/internal/forge/github"`) {
			t.Errorf("%s imports the GitHub forge; only cmd/muxsy may", path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}
