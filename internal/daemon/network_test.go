package daemon_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
	"github.com/napisani/muxsy/internal/transport/noisews"
)

func TestBrowserCredentialsNeverAuthorizePlaintext(t *testing.T) {
	paths, address := serveNetwork(t)
	remote := apiclient.Remote{Address: address}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	post := func(path, body, token string) {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+address+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set(api.ProtocolHeader, api.Current.String())
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode != http.StatusUnauthorized {
			t.Fatalf("plaintext %s returned %d", path, res.StatusCode)
		}
	}
	code := mintCode(t, paths, "peer", api.PairBrowser)
	post(api.PairPath, `{"code":"`+code+`"}`, "")
	paired, err := apiclient.Pair(ctx, remote, code)
	if err != nil {
		t.Fatal(err)
	}
	post(api.TicketPath, "{}", paired.Token)
	ticket, err := apiclient.Ticket(ctx, remote, paired.Token)
	if err != nil {
		t.Fatal(err)
	}
	raw, resp, err := websocket.Dial(ctx, "ws://"+address+api.RPCPath+"?protocol="+api.Current.String()+"&ticket="+ticket, nil)
	if err == nil {
		_ = raw.CloseNow()
		t.Fatal("browser ticket opened plaintext RPC")
	}
	if resp == nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatal("expected a refusal")
	}
	if _, _, err = apiclient.DialTerminal(ctx, remote, ticket, "", "%0"); !errors.Is(err, apiclient.ErrNotPaired) {
		t.Fatal("spent ticket was reused")
	}
}

func TestEncryptedRPCRevocationNotification(t *testing.T) {
	for _, kind := range []websocket.MessageType{websocket.MessageText, websocket.MessageBinary} {
		t.Run(kind.String(), func(t *testing.T) {
			paths, address := serveNetwork(t)
			remote := apiclient.Remote{Address: address}
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			paired, err := apiclient.Pair(ctx, remote, mintCode(t, paths, "browser", api.PairBrowser))
			if err != nil {
				t.Fatal(err)
			}
			ticket, err := apiclient.Ticket(ctx, remote, paired.Token)
			if err != nil {
				t.Fatal(err)
			}
			ws, _, err := websocket.Dial(ctx, "ws://"+address+api.NoisePath+"?protocol="+api.Current.String(), nil)
			if err != nil {
				t.Fatal(err)
			}
			defer ws.CloseNow()
			conn, err := noisews.Handshake(ctx, ws, true)
			if err != nil {
				t.Fatal(err)
			}
			conn.SetReadLimit(4096)
			open, err := json.Marshal(api.NetworkOpen{Op: "rpc", Ticket: ticket})
			if err != nil {
				t.Fatal(err)
			}
			if err := conn.Write(ctx, websocket.MessageText, open); err != nil {
				t.Fatal(err)
			}
			_, data, err := conn.Read(ctx)
			var reply api.NetworkReply
			if err != nil || json.Unmarshal(data, &reply) != nil || reply.Status != http.StatusOK {
				t.Fatalf("admission status=%d err=%v", reply.Status, err)
			}
			notification := []byte(`{"jsonrpc":"2.0","method":"pair.revoke","params":{"pairing":"browser"}}`)
			if err := conn.Write(ctx, kind, notification); err != nil {
				t.Fatal(err)
			}
			if _, _, err := conn.Read(ctx); err == nil || ctx.Err() != nil {
				t.Fatal("expected the daemon to close the connection without a reply")
			}
			_, err = apiclient.Ticket(ctx, remote, paired.Token)
			if kind == websocket.MessageText && !errors.Is(err, apiclient.ErrNotPaired) {
				t.Fatalf("revocation did not invalidate token: %v", err)
			}
			if kind == websocket.MessageBinary && err != nil {
				t.Fatalf("binary RPC must not revoke the pairing: %v", err)
			}
		})
	}
}

func TestNoiseEndpointRejectsPlaintextAndCrossOrigin(t *testing.T) {
	_, address := serveNetwork(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	url := "ws://" + address + api.NoisePath + "?protocol=" + api.Current.String()
	ws, resp, err := websocket.Dial(ctx, url, &websocket.DialOptions{HTTPHeader: http.Header{"Origin": {"https://other.invalid"}}})
	if err == nil {
		_ = ws.CloseNow()
		t.Fatal("cross-origin connection accepted")
	}
	if resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatal("expected an origin refusal")
	}
	ws, _, err = websocket.Dial(ctx, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	if err := ws.Write(ctx, websocket.MessageText, []byte(`{"op":"rpc"}`)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ws.Read(ctx); err == nil || ctx.Err() != nil {
		t.Fatal("socket did not reject a plaintext opening message")
	}
}
