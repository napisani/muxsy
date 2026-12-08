package webui

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/napisani/muxsy/api"
)

func serve(t *testing.T, h http.Handler, target string) *httptest.ResponseRecorder {
	t.Helper()
	recorder := httptest.NewRecorder()
	h.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, target, nil))
	return recorder
}

// A hashed asset is cached for good, a route the app draws itself is the page,
// and every answer keeps the page to its own origin.
func TestThePageItsAssetsAndItsRoutesAreServed(t *testing.T) {
	h := handler(fstest.MapFS{
		"index.html":       {Data: []byte("<!doctype html><title>muxsy</title>")},
		"assets/app-1.js":  {Data: []byte("console.log(1)")},
		"assets/app-1.css": {Data: []byte("body{}")},
	}, true)
	asset := serve(t, h, "/assets/app-1.js")
	if asset.Code != http.StatusOK || !strings.Contains(asset.Header().Get("Cache-Control"), "immutable") || asset.Body.String() != "console.log(1)" {
		t.Fatalf("asset: %d %q %q", asset.Code, asset.Header().Get("Cache-Control"), asset.Body.String())
	}
	for _, route := range []string{"/", "/sessions", "/inbox/a1"} {
		page := serve(t, h, route)
		if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), "<title>muxsy</title>") || page.Header().Get("Cache-Control") != "no-cache" {
			t.Errorf("%s: %d %q %q", route, page.Code, page.Header().Get("Cache-Control"), page.Body.String())
		}
		if csp := page.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'self'") || !strings.Contains(csp, "frame-ancestors 'none'") || !strings.Contains(csp, "script-src 'self';") {
			t.Errorf("%s: csp=%q", route, csp)
		}
	}
}

func TestDiskBuildsHaveSeparateMountsAndCannotServeFilesOutsideTheirBuild(t *testing.T) {
	ops, review := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(ops, "index.html"), []byte("ops"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(review, "index.html"), []byte("review"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(review, "index.html"), filepath.Join(ops, "other.html")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ops, "panel.js"), []byte("panel"), 0o600); err != nil {
		t.Fatal(err)
	}
	routes, apps := Mount(Config{Apps: map[string]string{"ops": ops, "review": review}})
	want := []api.WebApp{{Name: "ops", Path: "/ui/ops/"}, {Name: "review", Path: "/ui/review/"}}
	if !reflect.DeepEqual(apps, want) {
		t.Fatalf("apps=%+v, want %+v", apps, want)
	}
	for _, tc := range []struct {
		url, body string
	}{
		{"/ui/ops/", "ops"},
		{"/ui/ops/detail/item", "ops"},
		{"/ui/ops/other.html", "ops"},
		{"/ui/ops/panel.js", "panel"},
		{"/ui/review/", "review"},
	} {
		got := serve(t, routes, tc.url)
		if got.Code != http.StatusOK || got.Body.String() != tc.body || got.Header().Get("Cache-Control") != "no-cache" {
			t.Errorf("%s: status %d, body %q", tc.url, got.Code, got.Body.String())
		}
	}
	for _, path := range []string{"/", "/ui/not-configured/"} {
		if got := serve(t, routes, path); got.Code != http.StatusNotFound {
			t.Errorf("%s: expected 404, got %d", path, got.Code)
		}
	}
	one, _ := Mount(Config{Apps: map[string]string{"ops": ops}})
	if got := serve(t, one, "/"); got.Code != http.StatusTemporaryRedirect || got.Header().Get("Location") != "/ui/ops/" {
		t.Fatalf("unexpected redirect: %d %q", got.Code, got.Header().Get("Location"))
	}
}

func TestABinaryBuiltWithoutThePageSaysHowToBuildIt(t *testing.T) {
	answer := serve(t, handler(fstest.MapFS{".gitkeep": {}}, true), "/")
	if answer.Code != http.StatusNotFound || !strings.Contains(answer.Body.String(), "make web") {
		t.Fatalf("%d %q", answer.Code, answer.Body.String())
	}
}
