package git

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Only this package runs git, so no other code depends on Git's commands,
// and none runs a repository's hooks by accident.
func TestOnlyThisPackageNamesTheGitProgram(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	vcsDir := filepath.Join(root, "internal", "vcs")
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			switch {
			case entry.Name() == "agent", entry.Name() == ".agents", entry.Name() == ".git", path == vcsDir:
				return filepath.SkipDir
			}
			// A nested module, such as the e2e suite, is not muxsy's own code.
			if _, err := os.Stat(filepath.Join(path, "go.mod")); err == nil && path != root {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(file, func(node ast.Node) bool {
			if literal, ok := node.(*ast.BasicLit); ok && literal.Value == `"git"` {
				t.Errorf("%s names the git program; run it through internal/vcs/git", path)
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
