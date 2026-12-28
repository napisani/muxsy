// Package ui_test checks that every muxsy client stays a client.
package ui_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const module = "github.com/napisani/muxsy/"

// allowed are the module's packages a client may reach besides the clients'
// own: the API's contract and client, and what that client needs.
var allowed = []string{module + "api", module + "api/apiclient", module + "internal/private"}

// Every package under internal/ui reaches the daemon only through its API:
// nothing it imports, directly or through other packages, is the daemon's.
func TestClientsReachTheDaemonOnlyThroughItsAPI(t *testing.T) {
	root := filepath.Join("..", "..")
	imports := func(pkg string) []string {
		dir := filepath.Join(root, strings.TrimPrefix(pkg, module))
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		var found []string
		for _, entry := range entries {
			name := entry.Name()
			if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				continue
			}
			file, err := parser.ParseFile(token.NewFileSet(), filepath.Join(dir, name), nil, parser.ImportsOnly)
			if err != nil {
				t.Fatal(err)
			}
			for _, spec := range file.Imports {
				imported, _ := strconv.Unquote(spec.Path.Value)
				found = append(found, imported)
			}
		}
		return found
	}
	var clients []string
	err := filepath.WalkDir(".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || !entry.IsDir() || path == "." {
			return err
		}
		matches, _ := filepath.Glob(filepath.Join(path, "*.go"))
		if slices.ContainsFunc(matches, func(name string) bool { return !strings.HasSuffix(name, "_test.go") }) {
			clients = append(clients, module+"internal/ui/"+filepath.ToSlash(path))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(clients, module+"internal/ui/picker") || !slices.Contains(clients, module+"internal/ui/cli") {
		t.Fatalf("the walk missed the clients: %v", clients)
	}
	for _, client := range clients {
		seen := map[string]bool{}
		var visit func(pkg, from string)
		visit = func(pkg, from string) {
			if pkg == module+"internal/transport/noisews" && from != module+"api/apiclient" {
				t.Errorf("%s bypasses apiclient to reach %s", from, pkg)
				return
			}
			if seen[pkg] || !strings.HasPrefix(pkg, module) {
				return
			}
			seen[pkg] = true
			if pkg == module+"internal/transport/noisews" {
				for _, imported := range imports(pkg) {
					if strings.HasPrefix(imported, module) {
						t.Errorf("Noise depends on %s", imported)
					}
				}
				return
			}
			if !strings.HasPrefix(pkg, module+"internal/ui/") && !slices.Contains(allowed, pkg) {
				t.Errorf("%s reaches %s through %s", client, pkg, from)
				return
			}
			for _, imported := range imports(pkg) {
				visit(imported, pkg)
			}
		}
		visit(client, client)
	}
}
