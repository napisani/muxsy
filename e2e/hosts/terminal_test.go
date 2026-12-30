package hosts_test

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
	"github.com/napisani/muxsy/e2e/sandbox"
)

// streamedPane waits until the page would stream name's pane on remote, and
// returns the pane.
func streamedPane(t *testing.T, s *sandbox.Sandbox, name string) string {
	t.Helper()
	s.Eventually(60*time.Second, func() (bool, string) {
		list, err := s.Client().ListSessions(t.Context())
		if err != nil {
			return false, err.Error()
		}
		return slices.ContainsFunc(list.HostStates, func(state api.HostState) bool {
			return state.Name == "remote" && state.Freshness == api.Live && state.Terminals
		}), "remote does not offer its terminals"
	})
	return remoteSession(t, s, name).Windows[0].Panes[0].ID
}

func openOnRemote(t *testing.T, home apiclient.Remote, token, pane string) *apiclient.TerminalConn {
	t.Helper()
	ticket, err := apiclient.Ticket(t.Context(), home, token)
	if err != nil {
		t.Fatal(err)
	}
	conn, status, err := apiclient.DialTerminal(t.Context(), home, ticket, "remote", pane)
	if err != nil {
		t.Fatalf("open %s on remote: %v (%d)", pane, err, status)
	}
	t.Cleanup(func() { _ = conn.CloseNow() })
	return conn
}

// readUntil reads conn until its output so far contains want.
func readUntil(t *testing.T, conn *apiclient.TerminalConn, within time.Duration, want string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), within)
	defer cancel()
	var seen strings.Builder
	for !strings.Contains(seen.String(), want) {
		_, data, err := conn.Read(ctx)
		if err != nil {
			t.Fatalf("no %q within %s: %v; %d bytes read", want, within, err, seen.Len())
		}
		seen.Write(data)
	}
}

// fallBehind reads conn to the screen drawn again after its output was dropped.
// That takes more unread output than every buffer on the way holds, and a
// reader that keeps up never sees it: each pause is longer, for a busy machine.
func fallBehind(t *testing.T, conn *apiclient.TerminalConn) {
	t.Helper()
	const buffered = 32 << 20
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	for pause := time.Second; ; pause *= 2 {
		for read := 0; read < buffered; {
			kind, data, err := conn.Read(ctx)
			if err != nil {
				t.Fatalf("the screen was not drawn again: %v", err)
			}
			if kind == websocket.MessageText && strings.Contains(string(data), `"type":"size"`) {
				return
			}
			read += len(data)
		}
		time.Sleep(pause)
	}
}

// Both terminals share one ssh tunnel, so a browser that stops reading one
// must not hold up the other, nor lose its own stream.
func TestTerminalsOnAnotherHostShareItsLinkWithoutHoldingEachOtherUp(t *testing.T) {
	t.Parallel()
	s, host := linked(t)
	s.WriteConfig(`hosts = { remote = "remote" }
capabilities = { web = true }`)
	s.StopDaemon()
	host.Run("tmux -L default new-session -d -s flood -x 120 -y 40")
	client := s.Client()
	hello := networkHello(t, s)
	home := apiclient.Remote{Address: hello.Listen}
	token := pairRole(t, client, hello, api.PairBrowser, "phone")
	quiet := openOnRemote(t, home, token, streamedPane(t, s, "db"))
	flood := openOnRemote(t, home, token, streamedPane(t, s, "flood"))

	if err := flood.Write(t.Context(), websocket.MessageBinary, []byte("yes unread-output\r")); err != nil {
		t.Fatal(err)
	}
	s.Eventually(10*time.Second, func() (bool, string) {
		screen := host.Run("tmux -L default capture-pane -p -t =flood:")
		return strings.Contains(screen, "unread-output\nunread-output"), "flood's screen:\n" + screen
	})
	for _, typed := range []string{"one", "two", "three"} {
		if err := quiet.Write(t.Context(), websocket.MessageBinary, []byte("echo $((40+2))-"+typed+"\r")); err != nil {
			t.Fatal(err)
		}
		readUntil(t, quiet, 5*time.Second, "42-"+typed)
		time.Sleep(500 * time.Millisecond)
	}
	readUntil(t, flood, 5*time.Second, `"type":"size"`)
	// What it fell behind on was dropped, and the screen drawn again.
	fallBehind(t, flood)

	host.Run("muxsy daemon stop")
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	for {
		if _, _, err := quiet.Read(ctx); err != nil {
			break
		}
	}
	if ctx.Err() != nil {
		t.Fatal("the stream outlived the daemon that owned its pane")
	}
	var reopened *apiclient.TerminalConn
	s.Eventually(60*time.Second, func() (bool, string) {
		ticket, err := apiclient.Ticket(t.Context(), home, token)
		if err != nil {
			return false, err.Error()
		}
		conn, status, err := apiclient.DialTerminal(t.Context(), home, ticket, "remote", remoteSession(t, s, "db").Windows[0].Panes[0].ID)
		if err != nil {
			return false, http.StatusText(status) + ": " + err.Error()
		}
		reopened = conn
		return true, ""
	})
	defer reopened.CloseNow()
	readUntil(t, reopened, 5*time.Second, "42-three")
}
