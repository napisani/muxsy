package webui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/napisani/muxsy/internal/agentdocs"
)

func TestPluginRecipesBuild(t *testing.T) {
	t.Parallel()
	guide, ok := agentdocs.Find("plugins")
	recipes, found := guide.Section("Recipes")
	if !ok || !found {
		t.Fatal("missing plugin recipes")
	}
	sdk, err := sdkExports()
	if err != nil {
		t.Fatal(err)
	}
	blocks := strings.Split(recipes, "```tsx\n")
	if len(blocks) < 3 {
		t.Fatal("expected a tile and a composer recipe")
	}
	for _, block := range blocks[1:] {
		body, _, closed := strings.Cut(block, "\n```")
		if !closed {
			t.Fatal("unclosed recipe")
		}
		files := map[string]string{"index.ts": `export { default } from "./Recipe.tsx";`, "Recipe.tsx": body}
		if _, err := (compiler{sdk: sdk}).compile("acme.deploys", files); err != nil {
			t.Error(err)
		}
	}
}

func TestPluginGuidesAreBoundedRegularFiles(t *testing.T) {
	t.Parallel()
	src := t.TempDir()
	dir, _, err := NewPlugin(src, "acme.deploys", "Deploys")
	if err != nil {
		t.Fatal(err)
	}
	docs := filepath.Join(dir, "docs")
	if err := os.Mkdir(docs, 0700); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"setup.md": "Hello", "big.md": strings.Repeat("a", 65537), "bad.md": "\xff", "other.ts": "ignored"} {
		if err := os.WriteFile(filepath.Join(docs, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("../README.md", filepath.Join(docs, "link.md")); err != nil {
		t.Fatal(err)
	}
	guides := PluginGuides(src, "acme.deploys")
	if len(guides) != 2 || guides["acme.deploys/setup"] != "Hello" || guides["acme.deploys"] == "" {
		t.Fatalf("unexpected guides: %v", guides)
	}
	if _, _, err := snapshotPlugin(src, "acme.deploys"); err != nil {
		t.Fatal(err)
	}
}

func TestANewPluginBuildsAsWrittenAndNeverReplacesAnother(t *testing.T) {
	src := t.TempDir()
	dir, names, err := NewPlugin(src, "acme.deploys", "Deploys")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(dir, "acme.deploys") || len(names) != len(scaffold) {
		t.Fatalf("wrote %v in %s", names, dir)
	}
	files, _, err := snapshotPlugin(src, "acme.deploys")
	if err != nil {
		t.Fatal(err)
	}
	module, err := compiler{sdk: []string{"hostOf", "useDaemon"}}.compile("acme.deploys", files)
	if err != nil {
		t.Fatalf("the scaffold does not build: %v", err)
	}
	if body := string(module); !strings.Contains(body, `"acme.deploys"`) || !strings.Contains(body, "Deploys") {
		t.Fatalf("the build lost the plugin's id or title:\n%s", body)
	}
	if _, _, err := NewPlugin(src, "acme.deploys", "Again"); err == nil {
		t.Fatal("wrote over a plugin that was there")
	}
	for id, title := range map[string]string{"Deploys": "x", "deploys": "x", "../acme.x": "x", "acme.ok": "", "acme.quoted": `a "b"`} {
		if _, _, err := NewPlugin(src, id, title); err == nil {
			t.Errorf("accepted id %q with title %q", id, title)
		}
	}
}
