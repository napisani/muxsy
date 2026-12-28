package apiclient_test

import (
	"context"
	"errors"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/coder/websocket"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
	"github.com/napisani/muxsy/internal/daemon"
	"github.com/napisani/muxsy/internal/daemon/daemontest"
	"github.com/napisani/muxsy/internal/mux/muxtest"
)

// inProcess starts a daemon on a goroutine, as a real start runs a process;
// every daemon it starts stops when the test ends.
func inProcess(t *testing.T, paths apiclient.Paths, starts *atomic.Int32) apiclient.Starter {
	ctx, cancel := context.WithCancel(context.Background())
	var running sync.WaitGroup
	t.Cleanup(func() { cancel(); running.Wait() })
	return func() (<-chan error, error) {
		starts.Add(1)
		exited := make(chan error, 1)
		running.Add(1)
		go func() {
			defer running.Done()
			err := daemon.Run(ctx, paths, daemontest.Build(daemontest.Deps(t, muxtest.New(muxtest.Session("$1", "alpha")), nil)))
			if errors.Is(err, daemon.ErrRunning) {
				err = nil
			}
			exited <- err
		}()
		return exited, nil
	}
}

func TestConcurrentClientsStartOneDaemon(t *testing.T) {
	paths := daemontest.ShortPaths(t)
	var starts atomic.Int32
	start := inProcess(t, paths, &starts)
	var connected sync.WaitGroup
	errs := make(chan error, 4)
	for range 4 {
		connected.Add(1)
		go func() {
			defer connected.Done()
			client, err := apiclient.Connect(context.Background(), paths, start)
			if err == nil {
				_, err = client.ListSessions(context.Background())
				_ = client.Close()
			}
			errs <- err
		}()
	}
	connected.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if starts.Load() != 1 {
		t.Fatalf("starts=%d", starts.Load())
	}
}

func TestADaemonThatFailsToStartIsReported(t *testing.T) {
	paths := daemontest.ShortPaths(t)
	exitStatus := errors.New("exit status 1")
	failed := func() (<-chan error, error) {
		exited := make(chan error, 1)
		exited <- exitStatus
		return exited, nil
	}
	if _, err := apiclient.Connect(context.Background(), paths, failed); !errors.Is(err, exitStatus) {
		t.Fatalf("err=%v", err)
	}
	noExecutable := errors.New("no executable")
	refused := func() (<-chan error, error) { return nil, noExecutable }
	if _, err := apiclient.Connect(context.Background(), paths, refused); !errors.Is(err, noExecutable) {
		t.Fatalf("err=%v", err)
	}
}

func TestConnectRefusesADaemonOlderThanItsClient(t *testing.T) {
	paths := daemontest.ShortPaths(t)
	if err := paths.Prepare(); err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("unix", paths.Socket())
	if err != nil {
		t.Fatal(err)
	}
	older := api.Protocol{Major: api.Current.Major, Minor: api.Current.Minor - 1}
	if older.Minor < 0 {
		older = api.Protocol{Major: api.Current.Major - 1}
	}
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(api.ProtocolHeader, older.String())
		conn, err := websocket.Accept(w, r, nil)
		if err == nil {
			_, _, _ = conn.Read(r.Context())
		}
	})}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() { _ = server.Close() })
	never := func() (<-chan error, error) { return nil, errors.New("started a daemon") }
	_, err = apiclient.Connect(context.Background(), paths, never)
	var mismatch *api.MismatchError
	if !errors.As(err, &mismatch) || !mismatch.DaemonOlder() {
		t.Fatalf("err=%v", err)
	}
}
