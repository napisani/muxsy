// Package webui serves the embedded browser build and user-provided builds.
package webui

import (
	_ "embed"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path"
	"slices"
	"strings"

	"github.com/napisani/muxsy/api"
)

// assetsPrefix is where the build puts its hashed files, which never change
// under a name.
const assetsPrefix = "/assets/"

//go:embed widget.html
var widgetFrame []byte

// widgetPolicy lets a widget load and call anything over TLS, and nothing
// else: not this daemon, which answers over plain HTTP, and not a server on
// the person's own machine. The sandbox, with no allow-same-origin, keeps
// what it loads out of the page's storage. Libraries that compile templates
// or charts at run time need the eval sources.
const widgetPolicy = "sandbox allow-scripts; default-src 'none'; " +
	"script-src 'unsafe-inline' 'unsafe-eval' 'wasm-unsafe-eval' https:; style-src 'unsafe-inline' https:; " +
	"img-src data: blob: https:; font-src data: https:; media-src data: blob: https:; " +
	"connect-src https: wss:; worker-src blob:; " +
	"form-action 'none'; base-uri 'none'; frame-ancestors 'self'"

func serveWidgetFrame(w http.ResponseWriter, _ *http.Request) {
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=(), usb=(), clipboard-read=(), clipboard-write=()")
	h.Set("Content-Security-Policy", widgetPolicy)
	_, _ = w.Write(widgetFrame)
}

// Mount serves the configured builds and reports their entry URLs.
func Mount(config Config) (*http.ServeMux, []api.WebApp) {
	routes := http.NewServeMux()
	routes.HandleFunc("GET /widget-frame.html", serveWidgetFrame)
	routes.HandleFunc("GET /ui/", http.NotFound)
	var apps []api.WebApp
	if config.DefaultWebUI {
		files, err := fs.Sub(embedded, buildRoot)
		if err == nil {
			routes.Handle("GET /", handler(files, true))
		}
		apps = append(apps, api.WebApp{Name: bundledName, Path: "/"})
	}
	for _, name := range slices.Sorted(maps.Keys(config.Apps)) {
		prefix := "/ui/" + name
		routes.Handle("GET "+prefix+"/", http.StripPrefix(prefix, handler(buildDir(config.Apps[name]), false)))
		apps = append(apps, api.WebApp{Name: name, Path: prefix + "/"})
	}
	if !config.DefaultWebUI && len(apps) == 1 {
		routes.Handle("GET /{$}", http.RedirectHandler(apps[0].Path, http.StatusTemporaryRedirect))
	}
	return routes, apps
}

// buildDir follows symlinks only within the build directory.
type buildDir string

func (dir buildDir) Open(name string) (fs.File, error) {
	if !fs.ValidPath(name) {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrInvalid}
	}
	return os.OpenInRoot(string(dir), name)
}

func handler(files fs.FS, bundled bool) http.HandlerFunc {
	server := http.FileServerFS(files)
	return func(w http.ResponseWriter, r *http.Request) {
		secure(w.Header())
		w.Header().Set("Cache-Control", "no-cache")
		if !exists(files, "index.html") {
			if bundled {
				http.Error(w, "this muxsy was built without its web page; run `make web` in pub/muxsy and build it again", http.StatusNotFound)
			} else {
				http.Error(w, "this web UI has no index.html; check its build directory in init.lua", http.StatusNotFound)
			}
			return
		}
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if name == "" || !exists(files, name) {
			http.ServeFileFS(w, r, files, "index.html")
			return
		}
		if bundled && strings.HasPrefix(r.URL.Path, assetsPrefix) {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		server.ServeHTTP(w, r)
	}
}

func exists(files fs.FS, name string) bool {
	info, err := fs.Stat(files, name)
	return err == nil && !info.IsDir()
}

// secure keeps the page to its own origin: its scripts, styles and the
// daemon it talks to, and never inside another site's frame. xterm.js draws
// its terminal's cells with style elements it writes, so styles may be inline.
func secure(header http.Header) {
	header.Set("Content-Security-Policy", "default-src 'self'; frame-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; connect-src 'self'; img-src 'self' data:; base-uri 'none'; frame-ancestors 'none'; form-action 'none'; object-src 'none'")
	header.Set("Referrer-Policy", "no-referrer")
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("X-Frame-Options", "DENY")
}
