// Package start is what the native apps add to the daemon's page: the page
// they open on, which picks a host, and the messages the daemon's page
// sends back. It knows nothing of Wails, so its tests need no web view.
package start

import (
	"context"
	"embed"
	"encoding/json"
	"io/fs"
	"net/http"
	"time"

	"github.com/napisani/muxsy/api/apiclient"
)

//go:embed page
var page embed.FS

// askTimeout bounds asking a daemon, so that one that takes a connection and
// says nothing still leaves the person a choice.
const askTimeout = 4 * time.Second

// Local reaches the daemon on this device, where there can be one.
type Local interface {
	// Page is where the daemon serves its page.
	Page(ctx context.Context) (Host, error)
	// Code mints a pairing code for that page.
	Code(ctx context.Context) (string, error)
}

// Host is a daemon's page, and the name of its host.
type Host struct {
	URL  string `json:"url"`
	Name string `json:"name"`
}

// problem answers a call that failed. It has status 200, since Android's web
// view host drops the body of any other.
type problem struct {
	Problem string `json:"problem"`
}

// Handler serves the start page and what its script asks. The script gets
// platform and token to pass on to the daemon's page. Local is nil on a device
// that runs no daemon.
func Handler(platform, token string, local Local) (*http.ServeMux, error) {
	files, err := fs.Sub(page, "page")
	if err != nil {
		return nil, err
	}
	routes := http.NewServeMux()
	server := http.FileServerFS(files)
	routes.Handle("GET /", server)
	// Android asks for the page by its file name, which a file server would
	// answer with a redirect its host takes for a failure.
	routes.HandleFunc("GET /index.html", func(w http.ResponseWriter, r *http.Request) {
		r.URL.Path = "/"
		server.ServeHTTP(w, r)
	})
	routes.HandleFunc("GET /native.json", func(w http.ResponseWriter, _ *http.Request) {
		answer(w, struct {
			Platform string `json:"platform"`
			Token    string `json:"token"`
			Local    bool   `json:"local"`
		}{platform, token, local != nil}, nil)
	})
	// The address is a path segment, since Android's host drops the query.
	routes.HandleFunc("GET /probe/{address}", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), askTimeout)
		defer cancel()
		hello, err := apiclient.FetchHelloAt(ctx, apiclient.Remote{Address: r.PathValue("address")})
		answer(w, struct {
			Name string `json:"name"`
		}{hello.Host}, err)
	})
	if local != nil {
		routes.HandleFunc("GET /local.json", func(w http.ResponseWriter, r *http.Request) {
			ctx, cancel := context.WithTimeout(r.Context(), askTimeout)
			defer cancel()
			host, err := local.Page(ctx)
			answer(w, host, err)
		})
		routes.HandleFunc("GET /local/code.json", func(w http.ResponseWriter, r *http.Request) {
			ctx, cancel := context.WithTimeout(r.Context(), askTimeout)
			defer cancel()
			code, err := local.Code(ctx)
			answer(w, struct {
				Code string `json:"code"`
			}{code}, err)
		})
	}
	return routes, nil
}

// answer sends value, or the problem err is.
func answer[T any](w http.ResponseWriter, value T, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	encoder := json.NewEncoder(w)
	if err != nil {
		_ = encoder.Encode(problem{err.Error()})
		return
	}
	_ = encoder.Encode(value)
}
