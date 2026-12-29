package relay_test

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
	"github.com/napisani/muxsy/internal/host"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/mux/muxtest"
	"github.com/napisani/muxsy/internal/transport/noisews"
)

// streaming is a multiplexer with one session whose pane streams.
func streaming(session, screen string) *muxtest.Backend {
	backend := muxtest.New(muxtest.Session("$1", session))
	backend.Supports.Terminals = true
	backend.SetScreen("%$1", screen, len(screen), 0)
	return backend
}

func (n *node) client(t *testing.T) *apiclient.Client {
	t.Helper()
	client, err := apiclient.Dial(t.Context(), n.paths.Socket())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	return client
}

// pair gives a client of kind a pairing with n, and returns where n listens
// and the token.
func (n *node) pair(t *testing.T, label string, kind api.PairingKind) (apiclient.Remote, string) {
	t.Helper()
	hello, err := apiclient.FetchHello(t.Context(), n.paths.Socket())
	if err != nil {
		t.Fatal(err)
	}
	var code api.PairCode
	if err := n.client(t).Call(t.Context(), api.MethodPairCreate, api.PairCreateParams{Label: label, Kind: kind}, &code); err != nil {
		t.Fatal(err)
	}
	remote := apiclient.Remote{Address: "127.0.0.1:" + strconv.Itoa(hello.Port)}
	paired, err := apiclient.Pair(t.Context(), remote, code.Code)
	if err != nil {
		t.Fatal(err)
	}
	return remote, paired.Token
}

func openPane(t *testing.T, remote apiclient.Remote, token, on, pane string) (*apiclient.TerminalConn, int, error) {
	t.Helper()
	ticket, err := apiclient.Ticket(t.Context(), remote, token)
	if err != nil {
		t.Fatal(err)
	}
	conn, status, err := apiclient.DialTerminal(t.Context(), remote, ticket, on, pane)
	if err == nil {
		t.Cleanup(func() { _ = conn.CloseNow() })
	}
	return conn, status, err
}

// readUntil reads the stream until a message contains want.
func readUntil(t *testing.T, conn *apiclient.TerminalConn, want string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			t.Fatalf("the stream ended before %q: %v", want, err)
		}
		if strings.Contains(string(data), want) {
			return
		}
	}
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !ok(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal(what)
		}
	}
}

func streamsTerminals(name string, want bool) func(api.SessionList) bool {
	return func(list api.SessionList) bool {
		return slices.ContainsFunc(list.HostStates, func(state api.HostState) bool {
			return state.Name == name && state.Freshness == api.Live && state.Terminals == want
		})
	}
}

// audited are n's audit entries for target, as "action who".
func (n *node) audited(t *testing.T, target string) []string {
	t.Helper()
	var entries []api.AuditEntry
	if err := n.client(t).Call(t.Context(), api.MethodAuditQuery, api.AuditFilter{}, &entries); err != nil {
		t.Fatal(err)
	}
	var found []string
	for _, entry := range entries {
		if entry.Target == target {
			found = append(found, entry.Action+" "+strings.Fields(entry.Detail)[0])
		}
	}
	return found
}

func TestABrowserStreamsAnotherHostsPaneThroughTheDaemonItPairedWith(t *testing.T) {
	alpha := startNode(t, "alpha", streaming("web", "$ alpha"))
	beta := startNode(t, "beta", streaming("db", "$ beta"))
	alpha.link(t, beta)
	alpha.waitFor(t, "beta never said it streams terminals", streamsTerminals("beta", true))
	remote, token := alpha.pair(t, "phone", api.PairBrowser)

	conn, _, err := openPane(t, remote, token, "beta", "%$1")
	if err != nil {
		t.Fatal(err)
	}
	readUntil(t, conn, "$ beta")
	beta.backend.Print("%$1", "printed-there\r\n")
	readUntil(t, conn, "printed-there")
	if err := conn.Write(t.Context(), websocket.MessageBinary, []byte("ls\r")); err != nil {
		t.Fatal(err)
	}
	if err := conn.Write(t.Context(), websocket.MessageText, []byte(`{"type":"fit","cols":50,"rows":20}`)); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the keys or the fit never reached beta's pane", func() bool {
		streams := beta.backend.Terminals("%$1")
		return len(streams) == 1 && streams[0].Typed() == "ls\r" && streams[0].Fitted() == (mux.Size{Width: 50, Height: 20})
	})
	if streams := alpha.backend.Terminals("%$1"); len(streams) != 0 {
		t.Fatalf("alpha opened its own pane of the same id: %d streams", len(streams))
	}

	if err := beta.backend.Close(t.Context(), "%$1"); err != nil {
		t.Fatal(err)
	}
	readUntil(t, conn, `"type":"end"`)
	if got := beta.audited(t, "%$1"); !slices.Equal(got, []string{"terminal.open alpha", "terminal.close alpha"}) {
		t.Fatalf("beta's audit: %q", got)
	}
	eventually(t, "alpha did not audit the browser's stream", func() bool {
		return slices.Equal(alpha.audited(t, "beta/%$1"), []string{"terminal.open phone", "terminal.close phone"})
	})
}

// A pane fitted to a phone must not stay that size once the phone is gone.
func TestAPeersPaneIsLetGoWhenTheBrowserLeavesOrIsRevoked(t *testing.T) {
	alpha := startNode(t, "alpha", streaming("web", "$ alpha"))
	beta := startNode(t, "beta", streaming("db", "$ beta"))
	alpha.link(t, beta)
	alpha.waitFor(t, "beta never said it streams terminals", streamsTerminals("beta", true))
	for _, leave := range []struct {
		name string
		how  func(*apiclient.TerminalConn)
	}{
		{"left", func(conn *apiclient.TerminalConn) { _ = conn.CloseNow() }},
		{"revoked", func(*apiclient.TerminalConn) {
			if err := alpha.client(t).Call(t.Context(), api.MethodPairRevoke, api.PairRevokeParams{Pairing: "revoked"}, nil); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(leave.name, func(t *testing.T) {
			remote, token := alpha.pair(t, leave.name, api.PairBrowser)
			conn, _, err := openPane(t, remote, token, "beta", "%$1")
			if err != nil {
				t.Fatal(err)
			}
			readUntil(t, conn, "$ beta")
			closed := len(beta.audited(t, "%$1"))
			leave.how(conn)
			eventually(t, "beta still streams to a browser that is gone", func() bool {
				return len(beta.audited(t, "%$1")) == closed+1
			})
		})
	}
}

func TestATerminalOnAnotherHostIsRefusedWithoutOpeningAnything(t *testing.T) {
	alpha := startNode(t, "alpha", streaming("web", "$ alpha"))
	beta := startNode(t, "beta", streaming("db", "$ beta"))
	gamma := startNode(t, "gamma", muxtest.New(muxtest.Session("$1", "logs")))
	alpha.link(t, beta, gamma)
	beta.link(t, gamma)
	alpha.waitFor(t, "beta never said it streams terminals", streamsTerminals("beta", true))
	alpha.waitFor(t, "gamma's multiplexer cannot stream", streamsTerminals("gamma", false))
	browserAt, browser := alpha.pair(t, "phone", api.PairBrowser)
	peerAt, peer := beta.pair(t, "alpha-again", api.PairPeer)

	for _, refused := range []struct {
		name      string
		remote    apiclient.Remote
		token     string
		on, pane  string
		wantReply int
	}{
		{"an unknown host", browserAt, browser, "delta", "%$1", http.StatusNotFound},
		{"a pane the host does not list", browserAt, browser, "beta", "%9", http.StatusNotFound},
		{"a host that cannot stream", browserAt, browser, "gamma", "%$1", http.StatusNotImplemented},
		{"a peer asking for a third host", peerAt, peer, "gamma", "%$1", http.StatusForbidden},
	} {
		t.Run(refused.name, func(t *testing.T) {
			if _, status, err := openPane(t, refused.remote, refused.token, refused.on, refused.pane); err == nil || status != refused.wantReply {
				t.Fatalf("status=%d err=%v, want %d", status, err, refused.wantReply)
			}
		})
	}
	for _, n := range []*node{alpha, beta} {
		if streams := n.backend.Terminals("%$1"); len(streams) != 0 {
			t.Fatalf("%s opened %d panes for refused calls", n.name, len(streams))
		}
	}

	beta.stop()
	alpha.waitFor(t, "beta never went stale", func(list api.SessionList) bool {
		return slices.ContainsFunc(list.HostStates, func(state api.HostState) bool {
			return state.Name == "beta" && state.Freshness == api.Stale
		})
	})
	if _, status, err := openPane(t, browserAt, browser, "beta", "%$1"); err == nil || status != http.StatusBadGateway {
		t.Fatalf("an unreachable host: status=%d err=%v", status, err)
	}
}

// An older daemon refuses a peer's ticket for a terminal, so its panes are
// not offered as live.
func TestAPeerTooOldToStreamToItsPeersIsNotOffered(t *testing.T) {
	alpha := startNode(t, "alpha", streaming("web", "$ alpha"))
	beta := startNode(t, "beta", streaming("db", "$ beta"))
	transports["beta"] = direct{paths: beta.paths, proto: "4.2"}
	alpha.link(t, beta)
	alpha.waitFor(t, "an older beta was offered as streaming", streamsTerminals("beta", false))
	remote, token := alpha.pair(t, "phone", api.PairBrowser)
	if _, status, err := openPane(t, remote, token, "beta", "%$1"); err == nil || status != http.StatusNotImplemented {
		t.Fatalf("status=%d err=%v", status, err)
	}
}

// stallingTunnel forwards to a daemon until stalled, then takes connections
// and answers none, as a tunnel does whose far end has gone.
type stallingTunnel struct {
	direct
	// socket is where it listens, as ssh's does.
	socket  string
	stalled atomic.Bool
}

func (d *stallingTunnel) Tunnel(ctx context.Context, port int) (apiclient.Remote, <-chan error, error) {
	_, done, err := d.direct.Tunnel(ctx, port)
	if err != nil {
		return apiclient.Remote{}, nil, err
	}
	listener, err := net.Listen("unix", d.socket)
	if err != nil {
		return apiclient.Remote{}, nil, err
	}
	context.AfterFunc(ctx, func() { _ = listener.Close() })
	go func() {
		for {
			near, err := listener.Accept()
			if err != nil {
				return
			}
			context.AfterFunc(ctx, func() { _ = near.Close() })
			if d.stalled.Load() {
				continue
			}
			far, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(port))
			if err != nil {
				_ = near.Close()
				continue
			}
			go func() { _, _ = io.Copy(far, near); _ = far.Close() }()
			go func() { _, _ = io.Copy(near, far); _ = near.Close() }()
		}
	}()
	return apiclient.Remote{Socket: d.socket}, done, nil
}

// Without a limit each try would hold one of the browser's terminals until
// ssh gave up on the tunnel.
func TestAPeersTerminalThatNeverOpensIsGivenUp(t *testing.T) {
	alpha := startNode(t, "alpha", streaming("web", "$ alpha"))
	beta := startNode(t, "beta", streaming("db", "$ beta"))
	tunnel := &stallingTunnel{direct: direct{paths: beta.paths}, socket: filepath.Join(alpha.paths.Dir, "tunnel.sock")}
	transports["beta"] = tunnel
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	if err := alpha.relay.Configure(ctx, []host.Config{{Name: "beta", Target: "beta"}}); err != nil {
		t.Fatal(err)
	}
	alpha.waitFor(t, "beta never said it streams terminals", streamsTerminals("beta", true))
	remote, token := alpha.pair(t, "phone", api.PairBrowser)
	tunnel.stalled.Store(true)

	ticket, err := apiclient.Ticket(t.Context(), remote, token)
	if err != nil {
		t.Fatal(err)
	}
	ws, _, err := websocket.Dial(t.Context(), "ws://"+remote.Address+api.NoisePath+"?protocol="+api.Current.String(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	conn, err := noisews.Handshake(t.Context(), ws, true)
	if err != nil {
		t.Fatal(err)
	}
	conn.SetReadLimit(4096)
	open, err := json.Marshal(api.NetworkOpen{Op: "terminal", Ticket: ticket, Host: "beta", Pane: "%$1"})
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.Write(t.Context(), websocket.MessageText, open); err != nil {
		t.Fatal(err)
	}
	wait, stop := context.WithTimeout(t.Context(), 13*time.Second)
	defer stop()
	_, data, err := conn.Read(wait)
	var reply api.NetworkReply
	if err != nil || json.Unmarshal(data, &reply) != nil || reply.Status != http.StatusBadGateway {
		t.Fatalf("reply %q: %v", data, err)
	}
}

// The home daemon limits each browser, so one browser cannot use up what the
// owner lets the whole home host open.
func TestEachBrowserHasItsOwnLimitOfTerminalsOnAPeer(t *testing.T) {
	alpha := startNode(t, "alpha", streaming("web", "$ alpha"))
	beta := startNode(t, "beta", streaming("db", "$ beta"))
	alpha.link(t, beta)
	alpha.waitFor(t, "beta never said it streams terminals", streamsTerminals("beta", true))
	remote, phone := alpha.pair(t, "phone", api.PairBrowser)
	_, laptop := alpha.pair(t, "laptop", api.PairBrowser)
	for range 8 {
		if _, _, err := openPane(t, remote, phone, "beta", "%$1"); err != nil {
			t.Fatal(err)
		}
	}
	if _, status, err := openPane(t, remote, phone, "beta", "%$1"); err == nil || status != http.StatusTooManyRequests {
		t.Fatalf("a ninth terminal: status=%d err=%v", status, err)
	}
	conn, _, err := openPane(t, remote, laptop, "beta", "%$1")
	if err != nil {
		t.Fatalf("another browser: %v", err)
	}
	_, data, err := conn.Read(t.Context())
	var size api.TerminalMessage
	if err != nil || json.Unmarshal(data, &size) != nil || size.Type != api.TerminalSize {
		t.Fatalf("first message %q: %v", data, err)
	}
}
