// Package webui serves the embedded browser build and user-provided builds.
package webui

import (
	"embed"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path"
	"slices"
	"strings"

	"github.com/napisani/muxsy/api"
)

// The build writes into dist; .gitkeep keeps the directory, so a binary built
// before the page still compiles and says how to build it.
//
//go:embed all:dist
var embedded embed.FS

// assetsPrefix is where the build puts its hashed files, which never change
// under a name.
const assetsPrefix = "/assets/"

// Mount serves the configured builds and reports their entry URLs.
func Mount(config Config) (*http.ServeMux, []api.WebApp) {
	routes := http.NewServeMux()
	routes.HandleFunc("GET /ui/", http.NotFound)
	var apps []api.WebApp
	if config.DefaultWebUI {
		files, err := fs.Sub(embedded, "dist")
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
	header.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; connect-src 'self'; img-src 'self' data:; base-uri 'none'; frame-ancestors 'none'; form-action 'none'; object-src 'none'")
	header.Set("Referrer-Policy", "no-referrer")
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("X-Frame-Options", "DENY")
}
