package mux

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// Only the tmux Backend and the composition root that builds it may import
// it, so every other package depends on the seam alone.
func TestOnlyTheCompositionRootImportsTheTmuxBackend(t *testing.T) {
	const backend = "github.com/napisani/muxsy/internal/mux/tmux"
	root := filepath.Join("..", "..")
	allowed := map[string]bool{
		filepath.Join(root, "internal", "mux", "tmux"): true,
		filepath.Join(root, "cmd", "muxsy"):            true,
	}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			switch entry.Name() {
			case "agent", ".agents", ".git":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") || allowed[filepath.Dir(path)] {
			return nil
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, spec := range file.Imports {
			if imported, _ := strconv.Unquote(spec.Path.Value); imported == backend {
				t.Errorf("%s imports %s", path, backend)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
