package webui

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/napisani/muxsy/api"
)

func TestPluginPublicationAndRecovery(t *testing.T) {
	src, cache := t.TempDir(), t.TempDir()
	const id = "example.demo"
	dir := filepath.Join(src, id)
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	put := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	put("plugin.json", `{"id":"example.demo","sdk":1,"entry":"index.ts"}`)
	put("index.ts", "broken )")
	p := newLibrary(src, cache, nil)
	scan := func() api.WebPlugin {
		t.Helper()
		p.scan(t.Context())
		status, err := p.Manage(api.PluginParams{})
		if err != nil || len(status.Plugins) != 1 {
			t.Fatalf("status: %+v %v", status, err)
		}
		return status.Plugins[0]
	}
	if failed := scan(); !strings.HasPrefix(failed.Problem, "build: index.ts:1:") {
		t.Fatalf("a failed first build does not say where: %q", failed.Problem)
	}
	if _, err := p.Manage(api.PluginParams{ID: id, Action: "disable"}); err != nil {
		t.Fatal(err)
	}
	p = newLibrary(src, cache, nil)
	if restarted := scan(); !restarted.Disabled || restarted.Active != "" {
		t.Fatalf("unbuilt plugin re-enabled: %+v", restarted)
	}
	if _, err := p.Manage(api.PluginParams{ID: id, Action: "enable"}); err != nil {
		t.Fatal(err)
	}
	put("index.ts", `export default {id:"example.demo",sdk:1}`)
	first := scan()
	if first.Active == "" || first.Problem != "" {
		t.Fatalf("first build %+v", first)
	}
	var logs strings.Builder
	p.logger = slog.New(slog.NewTextHandler(&logs, nil))
	moved := filepath.Join(t.TempDir(), "offline")
	if err := os.Rename(src, moved); err != nil {
		t.Fatal(err)
	}
	if scan() != first || scan() != first || strings.Count(logs.String(), "plugin.source_unavailable") != 1 {
		t.Fatalf("expected the same selection and one source warning: %s", logs.String())
	}
	if err := os.Rename(moved, src); err != nil {
		t.Fatal(err)
	}
	if scan() != first || scan() != first || strings.Count(logs.String(), "plugin.source_recovered") != 1 {
		t.Fatalf("expected the same selection and one recovery: %s", logs.String())
	}
	put("index.ts", `export default {id:"example.demo",sdk:1, load: (name: string) => import(name)}`)
	if failed := scan(); failed.Active != first.Active || !strings.Contains(failed.Problem, "browser to resolve") {
		t.Fatalf("expected an import diagnostic and the last good build: %+v", failed)
	}
	put("index.ts", `export default {id:"example.demo",sdk:1,react:require("react")}`)
	if failed := scan(); failed.Active != first.Active || !strings.Contains(failed.Problem, "CommonJS require()") {
		t.Fatalf("expected a CommonJS diagnostic and the last good build: %+v", failed)
	}
	put("index.ts", `export default {id:"example.demo",sdk:1,view:{title:"Second"}}`)
	second := scan()
	if second.Active == first.Active || second.Previous != first.Active {
		t.Fatalf("second build %+v", second)
	}
	action := func(action string, expected string) error {
		_, err := p.Manage(api.PluginParams{Action: action, ID: id, Expected: expected})
		return err
	}
	if err := action("rollback", first.Active); err == nil {
		t.Fatal("accepted stale rollback")
	}
	if err := action("rollback", second.Active); err != nil {
		t.Fatal(err)
	}
	p = newLibrary(src, cache, nil)
	if after := scan(); after.Active != first.Active {
		t.Fatalf("restart undid rollback: %+v", after)
	}
	if err := action("disable", first.Active); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cache, first.Active+".js"), []byte("corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	p = newLibrary(src, cache, nil)
	put("index.ts", "export default {}")
	if after := scan(); !after.Disabled {
		t.Fatal("edit re-enabled plugin")
	}
	if err := action("enable", ""); err != nil {
		t.Fatal(err)
	}
	put("plugin.json", `{"id":"example.demo","sdk":99,"entry":"index.ts"}`)
	if after := scan(); after.Problem == "" {
		t.Fatal("unsupported SDK")
	}
	put("plugin.json", `{"id":"example.demo","sdk":1,"entry":"index.ts","install":"no"}`)
	if after := scan(); after.Problem == "" {
		t.Fatal("unknown field")
	}
	if err := os.Symlink("../secret", filepath.Join(dir, "link.ts")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := snapshotPlugin(src, id); err == nil {
		t.Fatal("accepted symlink")
	}
}

func TestConcurrentEditCannotPublishOlderSource(t *testing.T) {
	dir := t.TempDir()
	p := newLibrary(dir, t.TempDir(), nil)
	root := filepath.Join(dir, "demo.test")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("plugin.json", `{"id":"demo.test","sdk":1,"entry":"index.ts"}`)
	write("index.ts", "export default {}")
	p.compile = func(string, map[string]string) ([]byte, error) {
		write("index.ts", "export default {sdk:1}")
		return []byte("export default {}"), nil
	}
	p.scan(t.Context())
	status, err := p.Manage(api.PluginParams{})
	if err != nil || len(status.Plugins) > 0 && status.Plugins[0].Active != "" {
		t.Fatal("published stale build")
	}
}

func TestStorageFailureIsShownAndRetried(t *testing.T) {
	src, cache := t.TempDir(), filepath.Join(t.TempDir(), "builds")
	root := filepath.Join(src, "demo.test")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"plugin.json": `{"id":"demo.test","sdk":1,"entry":"index.ts"}`, "index.ts": "export default {}"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	p := newLibrary(src, cache, nil)
	scan := func() api.WebPlugin {
		t.Helper()
		p.scan(t.Context())
		status, err := p.Manage(api.PluginParams{})
		if err != nil || len(status.Plugins) != 1 {
			t.Fatalf("status: %+v %v", status, err)
		}
		return status.Plugins[0]
	}
	if failed := scan(); failed.Active != "" || !strings.HasPrefix(failed.Problem, "storage: ") {
		t.Fatalf("no cache directory: %+v", failed)
	}
	// A directory where the selection record goes lets the build be written but not selected.
	record := filepath.Join(cache, "demo.test.json")
	if err := os.MkdirAll(record, 0700); err != nil {
		t.Fatal(err)
	}
	if failed := scan(); failed.Active != "" || !strings.HasPrefix(failed.Problem, "storage: ") {
		t.Fatalf("no selection record: %+v", failed)
	}
	if err := os.Remove(record); err != nil {
		t.Fatal(err)
	}
	if healed := scan(); healed.Active == "" || healed.Problem != "" {
		t.Fatalf("not retried: %+v", healed)
	}
}
