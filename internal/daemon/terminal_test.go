package daemon_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
	"github.com/napisani/muxsy/internal/daemon/daemontest"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/mux/muxtest"
)

// serveTerminals runs a daemon whose multiplexer streams terminals, with a
// network listener, and pairs a browser with it.
func serveTerminals(t *testing.T) (*muxtest.Backend, apiclient.Paths, apiclient.Remote, string) {
	t.Helper()
	backend := muxtest.New(muxtest.Session("$1", "alpha"))
	backend.Supports.Terminals = true
	backend.SetScreen("%$1", "$ ready", 7, 0)
	deps := daemontest.Deps(t, backend, nil)
	deps.Listen = "127.0.0.1:0"
	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, deps)
	ctx := context.Background()
	hello, err := apiclient.FetchHello(ctx, paths.Socket())
	if err != nil || !hello.Terminals {
		t.Fatalf("hello=%+v err=%v", hello, err)
	}
	client := dial(t, paths)
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if list, err := client.ListSessions(ctx); err == nil && len(list.All) == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the daemon never listed its session")
		}
	}
	remote := apiclient.Remote{Address: "127.0.0.1:" + strconv.Itoa(hello.Port)}
	paired, err := apiclient.Pair(ctx, remote, mintCode(t, paths, "browser", api.PairBrowser))
	if err != nil {
		t.Fatal(err)
	}
	return backend, paths, remote, paired.Token
}

func openTerminal(t *testing.T, remote apiclient.Remote, token, pane string) (*websocket.Conn, *http.Response, error) {
	t.Helper()
	ticket, err := apiclient.Ticket(context.Background(), remote, token)
	if err != nil {
		t.Fatal(err)
	}
	query := url.Values{"ticket": {ticket}, "pane": {pane}, api.ProtocolQuery: {api.Current.String()}}
	return websocket.Dial(context.Background(), "ws://"+remote.Address+api.TerminalPath+"?"+query.Encode(), nil)
}

// readTerminal reads the terminal's next message within a few seconds.
func readTerminal(t *testing.T, conn *websocket.Conn) (websocket.MessageType, []byte) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	kind, data, err := conn.Read(ctx)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	return kind, data
}

func TestABrowserStreamsAPaneTypesIntoItAndSeesItClose(t *testing.T) {
	backend, paths, remote, token := serveTerminals(t)
	ctx := context.Background()
	conn, _, err := openTerminal(t, remote, token, "%$1")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	kind, data := readTerminal(t, conn)
	var size api.TerminalMessage
	if kind != websocket.MessageText || json.Unmarshal(data, &size) != nil || size != (api.TerminalMessage{Type: api.TerminalSize, Cols: 80, Rows: 24}) {
		t.Fatalf("first message %v %q", kind, data)
	}
	if kind, data = readTerminal(t, conn); kind != websocket.MessageBinary || string(data) != mux.ScreenReset+"$ ready" {
		t.Fatalf("screen %v %q", kind, data)
	}
	backend.Print("%$1", "hello\r\n")
	if kind, data = readTerminal(t, conn); kind != websocket.MessageBinary || string(data) != "hello\r\n" {
		t.Fatalf("output %v %q", kind, data)
	}
	if err := conn.Write(ctx, websocket.MessageBinary, []byte("ls\r")); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if streams := backend.Terminals("%$1"); len(streams) == 1 && streams[0].Typed() == "ls\r" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the keys never reached the pane")
		}
	}
	if kind, data = readTerminal(t, conn); kind != websocket.MessageBinary || string(data) != "ls\r" {
		t.Fatalf("the pane's echo %v %q", kind, data)
	}
	if err := conn.Write(ctx, websocket.MessageText, []byte(`{"type":"fit","cols":50,"rows":9999}`)); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); backend.Terminals("%$1")[0].Fitted() != (mux.Size{Width: 50, Height: 200}); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("fitted %+v", backend.Terminals("%$1")[0].Fitted())
		}
	}
	if err := conn.Write(ctx, websocket.MessageText, []byte(`{"type":"redraw"}`)); err != nil {
		t.Fatal(err)
	}
	if kind, data = readTerminal(t, conn); kind != websocket.MessageText || !bytes.Contains(data, []byte(api.TerminalSize)) {
		t.Fatalf("redraw %v %q", kind, data)
	}
	readTerminal(t, conn)

	if err := backend.Close(ctx, "%$1"); err != nil {
		t.Fatal(err)
	}
	var end api.TerminalMessage
	if kind, data = readTerminal(t, conn); kind != websocket.MessageText || json.Unmarshal(data, &end) != nil || end != (api.TerminalMessage{Type: api.TerminalEnd}) {
		t.Fatalf("end %v %q", kind, data)
	}
	var entries []api.AuditEntry
	if err := dial(t, paths).Call(ctx, api.MethodAuditQuery, api.AuditFilter{}, &entries); err != nil {
		t.Fatal(err)
	}
	var actions []string
	for _, entry := range entries {
		if entry.Target == "%$1" {
			actions = append(actions, entry.Action+" "+strings.Fields(entry.Detail)[0])
		}
	}
	if strings.Join(actions, ",") != "terminal.open browser,terminal.close browser" {
		t.Fatalf("audit: %q", actions)
	}
}

func TestATerminalIsRefusedForAPaneOfNoSessionHereAndWithoutATicket(t *testing.T) {
	_, _, remote, token := serveTerminals(t)
	if _, response, err := openTerminal(t, remote, token, "%9"); err == nil || response == nil || response.StatusCode != http.StatusNotFound {
		t.Fatalf("a pane not here: %v", err)
	}
	query := url.Values{"ticket": {"made-up"}, "pane": {"%$1"}, api.ProtocolQuery: {api.Current.String()}}
	if _, response, err := websocket.Dial(context.Background(), "ws://"+remote.Address+api.TerminalPath+"?"+query.Encode(), nil); err == nil || response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("no ticket: %v", err)
	}
}

func TestRevokingAPairingClosesItsTerminals(t *testing.T) {
	_, paths, remote, token := serveTerminals(t)
	conn, _, err := openTerminal(t, remote, token, "%$1")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	readTerminal(t, conn)
	if err := dial(t, paths).Call(context.Background(), api.MethodPairRevoke, api.PairRevokeParams{Pairing: "browser"}, nil); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for {
		if _, _, err := conn.Read(ctx); err != nil {
			if ctx.Err() != nil {
				t.Fatal("the terminal outlived its pairing")
			}
			return
		}
	}
}
