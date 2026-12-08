package daemon_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
	"github.com/napisani/muxsy/internal/daemon"
	"github.com/napisani/muxsy/internal/daemon/daemontest"
	"github.com/napisani/muxsy/internal/hook"
	"github.com/napisani/muxsy/internal/lifecycle"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/mux/muxtest"
	"github.com/napisani/muxsy/internal/snapshot"
)

// serve runs a daemon over backend until the test ends.
func serve(t *testing.T, backend *muxtest.Backend) apiclient.Paths {
	t.Helper()
	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, daemontest.Deps(t, backend, nil))
	return paths
}

func dial(t *testing.T, paths apiclient.Paths) *apiclient.Client {
	t.Helper()
	client, err := apiclient.Dial(context.Background(), paths.Socket())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	return client
}

func TestListAndSwitchOverTheSocket(t *testing.T) {
	backend := muxtest.New(muxtest.Session("$1", "alpha"), muxtest.Session("$2", "beta"))
	backend.Client = "/dev/ttys004"
	paths := serve(t, backend)
	info, err := os.Stat(paths.Socket())
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("socket mode=%v err=%v", info.Mode(), err)
	}
	if dir, err := os.Stat(paths.Dir); err != nil || dir.Mode().Perm() != 0o700 {
		t.Fatalf("dir mode=%v err=%v", dir.Mode(), err)
	}
	client := dial(t, paths)
	ctx := context.Background()

	current, err := client.ListSessions(ctx)
	if err != nil || len(current.All) != 2 || current.All[0].Instance != "muxtest/default" {
		t.Fatalf("sessions=%#v err=%v", current.All, err)
	}
	if err := client.SwitchSession(ctx, api.SessionSwitchParams{Session: "$2", Caller: api.Caller{Pane: "%1"}}); err != nil {
		t.Fatal(err)
	}
	if err := client.SwitchSession(ctx, api.SessionSwitchParams{Session: "$1", Caller: api.Caller{Client: "/dev/ttys009"}}); err != nil {
		t.Fatal(err)
	}
	want := []string{"switch $2 /dev/ttys004", "switch $1 /dev/ttys009"}
	var got []string
	for _, operation := range backend.Operations {
		if strings.HasPrefix(operation, "switch ") {
			got = append(got, operation)
		}
	}
	if strings.Join(got, ";") != strings.Join(want, ";") {
		t.Fatalf("switches=%q want %q", got, want)
	}
}

func TestCallErrorsKeepTheirKind(t *testing.T) {
	backend := muxtest.New(muxtest.Session("$1", "alpha"))
	backend.Errs = map[string]error{"switch $9": mux.ErrSessionGone}
	backend.Client = "/dev/ttys004"
	client := dial(t, serve(t, backend))
	ctx := context.Background()

	err := client.SwitchSession(ctx, api.SessionSwitchParams{Session: "$9", Caller: api.Caller{Pane: "%1"}})
	if !errors.Is(err, api.ErrSessionGone) {
		t.Fatalf("gone session err=%v", err)
	}
	var rpcErr *api.Error
	if err := client.SwitchSession(ctx, api.SessionSwitchParams{Session: "$1"}); !errors.As(err, &rpcErr) || rpcErr.Code != api.CodeInvalidParams {
		t.Fatalf("no client or pane err=%v", err)
	}
	if err := client.Call(ctx, "session.nope", nil, nil); !errors.As(err, &rpcErr) || rpcErr.Code != api.CodeMethodNotFound {
		t.Fatalf("unknown method err=%v", err)
	}
	backend.Supports.SwitchClient = false
	if err := client.SwitchSession(ctx, api.SessionSwitchParams{Session: "$1", Caller: api.Caller{Pane: "%1"}}); !errors.As(err, &rpcErr) || rpcErr.Code != api.CodeUnsupported {
		t.Fatalf("unsupported err=%v", err)
	}
}

func TestMalformedAndNotificationMessages(t *testing.T) {
	paths := serve(t, muxtest.New(muxtest.Session("$1", "alpha")))
	ctx := context.Background()
	conn, _, err := websocket.Dial(ctx, "ws://muxsy"+api.RPCPath, &websocket.DialOptions{
		HTTPClient: unixClient(paths),
		HTTPHeader: http.Header{api.ProtocolHeader: {api.Current.String()}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	conn.SetReadLimit(api.MaxMessageBytes)
	for _, message := range []string{
		`{"jsonrpc":"2.0","method":"session.list"}`,
		`not json`,
		` [{"jsonrpc":"2.0","id":1,"method":"session.list"}]`,
		`{"jsonrpc":"2.0","id":"a","method":"session.list"}`,
	} {
		if err := conn.Write(ctx, websocket.MessageText, []byte(message)); err != nil {
			t.Fatal(err)
		}
	}
	// Calls run concurrently, so replies come in any order; the notification
	// gets none.
	var parseError, batch, listed api.Response
	for range 3 {
		_, data, err := conn.Read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var response api.Response
		if err := json.Unmarshal(data, &response); err != nil {
			t.Fatal(err)
		}
		switch {
		case string(response.ID) == `"a"`:
			listed = response
		case response.Error != nil && response.Error.Code == api.CodeParse:
			parseError = response
		default:
			batch = response
		}
	}
	if parseError.Error == nil || parseError.Error.Code != api.CodeParse || string(parseError.ID) != "null" {
		t.Fatalf("parse error=%+v", parseError)
	}
	if batch.Error == nil || batch.Error.Code != api.CodeInvalidRequest || !strings.Contains(batch.Error.Message, "batch") {
		t.Fatalf("batch=%+v", batch)
	}
	if listed.Error != nil || string(listed.ID) != `"a"` || !bytes.Contains(listed.Result, []byte(`"alpha"`)) {
		t.Fatalf("list=%+v", listed)
	}
}

func unixClient(paths apiclient.Paths) *http.Client {
	return &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		var dialer net.Dialer
		return dialer.DialContext(ctx, "unix", paths.Socket())
	}}}
}

func TestAnotherMajorProtocolIsRefusedNamingTheSideToUpgrade(t *testing.T) {
	paths := serve(t, muxtest.New())
	for _, test := range []struct {
		path, protocol, side string
	}{
		{api.HelloPath, "4.0", "upgrade the daemon"},
		{api.RPCPath, "4.0", "upgrade the daemon"},
		{api.RPCPath, "2.9", "upgrade this muxsy"},
	} {
		request, _ := http.NewRequest(http.MethodGet, "http://muxsy"+test.path, nil)
		request.Header.Set(api.ProtocolHeader, test.protocol)
		response, err := unixClient(paths).Do(request)
		if err != nil {
			t.Fatal(err)
		}
		var body bytes.Buffer
		_, _ = body.ReadFrom(response.Body)
		_ = response.Body.Close()
		if response.StatusCode != http.StatusUpgradeRequired || !strings.Contains(body.String(), test.side) || response.Header.Get(api.ProtocolHeader) != api.Current.String() {
			t.Fatalf("%s %s: status=%d body=%q", test.path, test.protocol, response.StatusCode, body.String())
		}
	}
	hello, err := apiclient.FetchHello(context.Background(), paths.Socket())
	if err != nil || hello.Protocol != api.Current || hello.PID != os.Getpid() || len(hello.Caps) != len(api.Methods) {
		t.Fatalf("hello=%+v err=%v", hello, err)
	}
}

func TestASecondDaemonDefersToTheFirst(t *testing.T) {
	paths := serve(t, muxtest.New())
	// The loser must not open the state file the winner owns.
	err := daemon.Run(context.Background(), paths, func() (*daemon.Server, error) {
		t.Error("the second daemon built a server")
		return nil, errors.New("built")
	})
	if !errors.Is(err, daemon.ErrRunning) {
		t.Fatalf("err=%v", err)
	}
	if _, err := apiclient.FetchHello(context.Background(), paths.Socket()); err != nil {
		t.Fatalf("first daemon lost its socket: %v", err)
	}
}

func TestAStaleSocketIsReplaced(t *testing.T) {
	paths := daemontest.ShortPaths(t)
	if err := paths.Prepare(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(paths.Socket(), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	daemontest.Serve(t, paths, daemontest.Deps(t, muxtest.New(), nil))
}

// recordingHooks logs each lifecycle event; a removing hook waits for gate
// when one is set.
type recordingHooks struct {
	mu     sync.Mutex
	events []string
	gate   chan struct{}
	inHook chan struct{}
}

func (h *recordingHooks) Fire(spec hook.Spec, payloads []hook.Table) []hook.Result {
	for _, payload := range payloads {
		h.mu.Lock()
		// SAFETY: hook.TableOf builds every session as a Table of strings.
		h.events = append(h.events, spec.Name+" "+payload["session"].(hook.Table)["name"].(string))
		h.mu.Unlock()
		if spec.Name == lifecycle.SessionRemoving.Name && h.gate != nil {
			h.inHook <- struct{}{}
			<-h.gate
		}
	}
	return make([]hook.Result, len(payloads))
}

func (h *recordingHooks) logged() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]string(nil), h.events...)
}

func TestListMarksHiddenSessionsAndReportsTheConfigProblem(t *testing.T) {
	deps := daemontest.Deps(t, muxtest.New(muxtest.Session("$1", "alpha"), muxtest.Session("$2", "_popup_x")), nil)
	// SAFETY: daemontest.Deps builds its Snapshots as a *snapshot.Loader.
	deps.Snapshots.(*snapshot.Loader).SetHooks(hidePopups{})
	deps.Problem = func() string { return "init.lua: syntax error" }
	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, deps)
	list, err := dial(t, paths).ListSessions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(list.All) != 2 || len(list.Visible()) != 1 || list.Visible()[0].Name != "alpha" {
		t.Fatalf("all=%v visible=%v", list.All, list.Visible())
	}
	for _, session := range list.All {
		if session.Hidden != (session.Name == "_popup_x") {
			t.Fatalf("session %s hidden=%v", session.Name, session.Hidden)
		}
	}
	if len(list.Warnings) != 1 || list.Warnings[0] != "init.lua: syntax error" {
		t.Fatalf("warnings=%q", list.Warnings)
	}
}

func TestCreateAndRemoveRunTheirHooksInTheDaemon(t *testing.T) {
	backend := muxtest.New(muxtest.Session("$1", "alpha"), muxtest.Session("$2", "beta"))
	backend.NewIDs = []mux.SessionID{"$3"}
	backend.Current = "$2"
	backend.Client = "/dev/ttys004"
	hooks := &recordingHooks{}
	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, daemontest.Deps(t, backend, hooks))
	client := dial(t, paths)
	ctx := context.Background()

	created, err := client.CreateSession(ctx, api.SessionCreateParams{Name: "gamma"})
	if err != nil || created.ID != "$3" {
		t.Fatalf("created=%+v err=%v", created, err)
	}
	removed, err := client.RemoveSession(ctx, api.SessionRemoveParams{
		Session: api.SessionRef{Host: api.LocalHost, ID: "$2"}, Name: "beta", Caller: api.Caller{Pane: "%1"},
	})
	if err != nil || removed.Failure != "" || !removed.Refreshed {
		t.Fatalf("removed=%+v err=%v", removed, err)
	}
	for _, session := range removed.Current.Visible() {
		if session.ID == "$2" {
			t.Fatalf("beta is still listed: %v", removed.Current.Visible())
		}
	}
	want := []string{"session.creating gamma", "session.created gamma", "session.removing beta", "session.removed beta"}
	if got := hooks.logged(); strings.Join(got, ";") != strings.Join(want, ";") {
		t.Fatalf("hooks=%q want %q", got, want)
	}
	if !slices.Contains(backend.Operations, "switch $1 /dev/ttys004") {
		t.Fatalf("the caller's client was not handed off: %q", backend.Operations)
	}

	refused, err := client.RemoveSession(ctx, api.SessionRemoveParams{
		Session: api.SessionRef{Host: api.LocalHost, ID: "$1"}, Name: "renamed", Caller: api.Caller{Pane: "%1"},
	})
	if err != nil || refused.Failure == "" {
		t.Fatalf("a stale name was removed: %+v err=%v", refused, err)
	}
}

func TestARemovalWaitingOnItsHookDoesNotHoldUpOtherCalls(t *testing.T) {
	backend := muxtest.New(muxtest.Session("$1", "alpha"), muxtest.Session("$2", "beta"))
	backend.Client = "/dev/ttys004"
	hooks := &recordingHooks{gate: make(chan struct{}), inHook: make(chan struct{})}
	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, daemontest.Deps(t, backend, hooks))
	client := dial(t, paths)
	ctx := context.Background()

	removed := make(chan error, 1)
	go func() {
		_, err := client.RemoveSession(ctx, api.SessionRemoveParams{
			Session: api.SessionRef{Host: api.LocalHost, ID: "$2"}, Name: "beta", Caller: api.Caller{Pane: "%1"},
		})
		removed <- err
	}()
	<-hooks.inHook
	switchCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if err := client.SwitchSession(switchCtx, api.SessionSwitchParams{Session: "$1", Caller: api.Caller{Pane: "%1"}}); err != nil {
		t.Fatalf("switch during a removal: %v", err)
	}
	close(hooks.gate)
	if err := <-removed; err != nil {
		t.Fatal(err)
	}
}

func TestASecondRemovalOfTheSameSessionIsRefusedWhileTheFirstRuns(t *testing.T) {
	backend := muxtest.New(muxtest.Session("$1", "alpha"), muxtest.Session("$2", "beta"))
	backend.Client = "/dev/ttys004"
	hooks := &recordingHooks{gate: make(chan struct{}), inHook: make(chan struct{})}
	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, daemontest.Deps(t, backend, hooks))
	ctx := context.Background()
	params := api.SessionRemoveParams{Session: api.SessionRef{Host: api.LocalHost, ID: "$2"}, Name: "beta", Caller: api.Caller{Pane: "%1"}}

	first := make(chan api.Removed, 1)
	go func() {
		removed, _ := dial(t, paths).RemoveSession(ctx, params)
		first <- removed
	}()
	<-hooks.inHook
	second, err := dial(t, paths).RemoveSession(ctx, params)
	if err != nil || !strings.Contains(second.Failure, "already being removed") {
		t.Fatalf("second removal=%+v err=%v", second, err)
	}
	close(hooks.gate)
	if removed := <-first; removed.Failure != "" {
		t.Fatalf("first removal=%+v", removed)
	}
	if got := hooks.logged(); strings.Count(strings.Join(got, ";"), "session.removing") != 1 {
		t.Fatalf("hooks=%q", got)
	}
}

func TestARefTheDaemonDoesNotListIsAlreadyGone(t *testing.T) {
	backend := muxtest.New(muxtest.Session("$1", "alpha"))
	backend.Client = "/dev/ttys004"
	hooks := &recordingHooks{}
	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, daemontest.Deps(t, backend, hooks))
	removed, err := dial(t, paths).RemoveSession(context.Background(), api.SessionRemoveParams{
		Session: api.SessionRef{Host: api.LocalHost, ID: "alpha"}, Name: "alpha", Caller: api.Caller{Pane: "%1"},
	})
	if err != nil || removed.Failure != "" || len(hooks.logged()) != 0 || slices.Contains(backend.Operations, "kill $1") {
		t.Fatalf("removed=%+v err=%v hooks=%q operations=%q", removed, err, hooks.logged(), backend.Operations)
	}
	if len(removed.Current.All) != 1 {
		t.Fatalf("alpha was removed by name: %v", removed.Current.All)
	}
}

// hidePopups hides the sessions whose names start with _popup_.
type hidePopups struct{}

func (hidePopups) Fire(spec hook.Spec, payloads []hook.Table) []hook.Result {
	results := make([]hook.Result, len(payloads))
	for index, payload := range payloads {
		// SAFETY: hook.TableOf builds every session as a Table of strings.
		if strings.HasPrefix(payload["session"].(hook.Table)["name"].(string), "_popup_") {
			results[index].Veto = "hidden"
		}
	}
	return results
}

func TestAPopupsCallerIsTheMostRecentClientShowingItsSession(t *testing.T) {
	backend := muxtest.New(muxtest.Session("$1", "alpha"), muxtest.Session("$2", "beta"))
	backend.SetClients(
		mux.Client{ID: "/dev/ttys001", PID: 1, Session: "$1", Activity: 100},
		mux.Client{ID: "/dev/ttys002", PID: 2, Session: "$1", Activity: 200},
		mux.Client{ID: "/dev/ttys003", PID: 3, Session: "$2", Activity: 300},
	)
	client := dial(t, serve(t, backend))
	ctx := context.Background()
	if err := client.SwitchSession(ctx, api.SessionSwitchParams{Session: "$2", Caller: api.Caller{Session: "$1"}}); err != nil {
		t.Fatal(err)
	}
	if log := backend.Log(); log[len(log)-1] != "switch $2 /dev/ttys002" {
		t.Fatalf("operations=%q", log)
	}
	if err := client.SwitchSession(ctx, api.SessionSwitchParams{Session: "$2", Caller: api.Caller{Session: "$9"}}); !errors.Is(err, api.ErrNoClient) {
		t.Fatalf("a session no client shows: %v", err)
	}
}

func TestARemovalWhoseCallerNoClientShowsMovesNoClient(t *testing.T) {
	backend := muxtest.New(muxtest.Session("$1", "alpha"), muxtest.Session("$2", "beta"))
	client := dial(t, serve(t, backend))
	removed, err := client.RemoveSession(context.Background(), api.SessionRemoveParams{
		Session: api.SessionRef{Host: api.LocalHost, ID: "$2"}, Name: "beta", Caller: api.Caller{Session: "$1"},
	})
	if err != nil || removed.Failure != "" || !slices.Contains(backend.Log(), "kill $2") {
		t.Fatalf("removed=%+v err=%v operations=%q", removed, err, backend.Log())
	}
}
