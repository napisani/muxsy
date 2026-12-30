package start

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"testing"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
)

// idleDaemon is a Daemon that is not running. A socket's path is limited to
// about a hundred bytes, which t.TempDir can pass.
func idleDaemon(t *testing.T) *Daemon {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "mxnative")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return &Daemon{paths: apiclient.Paths{Dir: dir}}
}

// daemonSaying is a Daemon whose socket answers with hello.
func daemonSaying(t *testing.T, hello api.Hello) *Daemon {
	t.Helper()
	daemon := idleDaemon(t)
	listener, err := net.Listen("unix", daemon.paths.Socket())
	if err != nil {
		t.Fatal(err)
	}
	hello.Protocol = api.Current
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _ = json.NewEncoder(w).Encode(hello) })}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() { _ = server.Close() })
	return daemon
}

func TestThisComputersPageIsWhereItsDaemonListens(t *testing.T) {
	on := &api.Capabilities{Web: true}
	bundled := []api.WebApp{{Name: "bundled", Path: "/"}, {Name: "board", Path: "/ui/board/"}}
	for _, test := range []struct {
		name  string
		hello api.Hello
		want  string
	}{
		{"on every address", api.Hello{Capabilities: on, WebApps: bundled, Listen: "[::]:7323"}, "http://127.0.0.1:7323/"},
		{"on one address", api.Hello{Capabilities: on, WebApps: bundled, Listen: "100.101.102.103:7323"}, "http://100.101.102.103:7323/"},
		{"with one custom page", api.Hello{Capabilities: on, WebApps: bundled[1:], Listen: "127.0.0.1:7323"}, "http://127.0.0.1:7323/ui/board/"},
	} {
		t.Run(test.name, func(t *testing.T) {
			test.hello.Host = "mac"
			page, err := daemonSaying(t, test.hello).Page(t.Context())
			if err != nil || page != (Host{URL: test.want, Name: "mac"}) {
				t.Fatalf("page %+v, %v", page, err)
			}
		})
	}
}

func TestWhatKeepsThePageFromOpeningIsSaid(t *testing.T) {
	boards := []api.WebApp{{Name: "board", Path: "/ui/board/"}, {Name: "wall", Path: "/ui/wall/"}}
	for _, test := range []struct {
		name  string
		hello api.Hello
		want  error
	}{
		{"web access off", api.Hello{Capabilities: &api.Capabilities{}, WebApps: boards[:1]}, ErrWebOff},
		{"no page", api.Hello{Capabilities: &api.Capabilities{Web: true}}, ErrNoPage},
		{"several pages and none at the root", api.Hello{Capabilities: &api.Capabilities{Web: true}, WebApps: boards}, ErrNoPage},
	} {
		t.Run(test.name, func(t *testing.T) {
			test.hello.Listen = "127.0.0.1:7323"
			if _, err := daemonSaying(t, test.hello).Page(t.Context()); !errors.Is(err, test.want) {
				t.Fatal(err)
			}
		})
	}
}

func TestADaemonThatIsNotRunningIsSaidSo(t *testing.T) {
	if _, err := idleDaemon(t).Page(t.Context()); !errors.Is(err, ErrNotRunning) {
		t.Fatal(err)
	}
}
