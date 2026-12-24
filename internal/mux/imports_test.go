package mux

import (
	"go/ast"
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

// Code outside the seam asks a Backend what it can do rather than which
// multiplexer it is: only the backends, the composition root that picks one
// and the client contract's caller variables name one.
func TestOnlyTheSeamNamesAMultiplexer(t *testing.T) {
	names := map[string]bool{"tmux": true, "rex": true, "zellij": true, "wezterm": true}
	root := filepath.Join("..", "..")
	allowed := map[string]bool{
		filepath.Join(root, "cmd", "muxsy", "multiplexer.go"): true,
		filepath.Join(root, "api", "methods.go"):              true,
		filepath.Join(root, "api", "protocol.go"):             true,
	}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			switch {
			case path == filepath.Join(root, "internal", "mux"):
				return filepath.SkipDir
			case entry.Name() == "agent", entry.Name() == ".agents", entry.Name() == ".git", entry.Name() == "e2e", entry.Name() == "node_modules":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") || allowed[path] {
			return nil
		}
		fileSet := token.NewFileSet()
		file, err := parser.ParseFile(fileSet, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		ast.Inspect(file, func(node ast.Node) bool {
			literal, ok := node.(*ast.BasicLit)
			if !ok || literal.Kind != token.STRING {
				return true
			}
			if value, _ := strconv.Unquote(literal.Value); names[value] {
				t.Errorf("%s names the multiplexer %q", fileSet.Position(literal.Pos()), value)
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
