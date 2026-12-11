package daemon_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
	"github.com/napisani/muxsy/internal/daemon/daemontest"
	"github.com/napisani/muxsy/internal/mux/muxtest"
)

// serveNetwork runs a daemon with a loopback network listener and returns
// its socket paths and network address.
func serveNetwork(t *testing.T) (apiclient.Paths, string) {
	t.Helper()
	deps := daemontest.Deps(t, muxtest.New(muxtest.Session("$1", "alpha")), nil)
	deps.Listen = "127.0.0.1:0"
	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, deps)
	hello, err := apiclient.FetchHello(context.Background(), paths.Socket())
	if err != nil || hello.Port == 0 || hello.Host != "testhost" {
		t.Fatalf("hello=%+v err=%v", hello, err)
	}
	return paths, fmt.Sprintf("127.0.0.1:%d", hello.Port)
}

func mintCode(t *testing.T, paths apiclient.Paths, label string, kind api.PairingKind) string {
	t.Helper()
	var code api.PairCode
	if err := dial(t, paths).Call(context.Background(), api.MethodPairCreate, api.PairCreateParams{Label: label, Kind: kind}, &code); err != nil {
		t.Fatal(err)
	}
	return code.Code
}

func TestAPairedHostUsesTheDaemonOverTheNetwork(t *testing.T) {
	paths, address := serveNetwork(t)
	ctx := context.Background()
	if hello, err := apiclient.FetchHelloAt(ctx, apiclient.Remote{Address: address}); err != nil || hello.Host != "testhost" {
		t.Fatalf("hello over the network=%+v err=%v", hello, err)
	}
	if _, err := apiclient.DialNetwork(ctx, apiclient.Remote{Address: address}, "mxs_not-a-token"); !errors.Is(err, apiclient.ErrNotPaired) {
		t.Fatalf("an unpaired token: %v", err)
	}
	code := mintCode(t, paths, "supermicro", api.PairPeer)
	if _, err := apiclient.Pair(ctx, apiclient.Remote{Address: address}, "wrong"); !errors.Is(err, apiclient.ErrNotPaired) {
		t.Fatalf("a wrong code: %v", err)
	}
	paired, err := apiclient.Pair(ctx, apiclient.Remote{Address: address}, code)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := apiclient.Pair(ctx, apiclient.Remote{Address: address}, code); !errors.Is(err, apiclient.ErrNotPaired) {
		t.Fatalf("a spent code: %v", err)
	}
	remote, err := apiclient.DialNetwork(ctx, apiclient.Remote{Address: address}, paired.Token)
	if err != nil {
		t.Fatal(err)
	}
	defer remote.Close()
	if list, err := remote.ListSessions(ctx); err != nil || len(list.All) != 1 {
		t.Fatalf("list over the network=%+v err=%v", list, err)
	}
	var listed []api.Pairing
	if err := remote.Call(ctx, api.MethodPairList, nil, &listed); err != nil || len(listed) != 1 || listed[0].Label != "supermicro" {
		t.Fatalf("pairings=%+v err=%v", listed, err)
	}
}

func TestTheNetworkListenerNeedsATicketAndServesNoNotify(t *testing.T) {
	_, address := serveNetwork(t)
	ctx := context.Background()
	for _, attempt := range []string{"", "?ticket=made-up"} {
		_, response, err := websocket.Dial(ctx, "ws://"+address+api.RPCPath+attempt, &websocket.DialOptions{
			HTTPHeader: http.Header{api.ProtocolHeader: {api.Current.String()}},
		})
		if err == nil || response == nil || response.StatusCode != http.StatusUnauthorized {
			t.Fatalf("%q: opened without a ticket: %v", attempt, err)
		}
	}
	response, err := http.Post("http://"+address+api.NotifyPath, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode == http.StatusNoContent {
		t.Fatal("the network listener took a notify")
	}
}

func TestRevokingAPairingClosesItsConnections(t *testing.T) {
	paths, address := serveNetwork(t)
	ctx := context.Background()
	paired, err := apiclient.Pair(ctx, apiclient.Remote{Address: address}, mintCode(t, paths, "laptop", api.PairPeer))
	if err != nil {
		t.Fatal(err)
	}
	remote, err := apiclient.DialNetwork(ctx, apiclient.Remote{Address: address}, paired.Token)
	if err != nil {
		t.Fatal(err)
	}
	defer remote.Close()
	other, err := apiclient.Pair(ctx, apiclient.Remote{Address: address}, mintCode(t, paths, "desktop", api.PairPeer))
	if err != nil {
		t.Fatal(err)
	}
	survivor, err := apiclient.DialNetwork(ctx, apiclient.Remote{Address: address}, other.Token)
	if err != nil {
		t.Fatal(err)
	}
	defer survivor.Close()
	if err := dial(t, paths).Call(ctx, api.MethodPairRevoke, api.PairRevokeParams{Pairing: "laptop"}, nil); err != nil {
		t.Fatal(err)
	}
	callCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if _, err := survivor.ListSessions(callCtx); err != nil {
		t.Fatalf("revoking laptop disconnected desktop: %v", err)
	}
	if _, err := remote.ListSessions(callCtx); err == nil {
		t.Fatal("a revoked host's connection still works")
	}
	if _, err := apiclient.DialNetwork(ctx, apiclient.Remote{Address: address}, paired.Token); !errors.Is(err, apiclient.ErrNotPaired) {
		t.Fatalf("a revoked token: %v", err)
	}
}

func TestAnotherMajorProtocolIsRefusedNamingTheHost(t *testing.T) {
	_, address := serveNetwork(t)
	for protocol, says := range map[string]string{"9.0": "upgrade the daemon on testhost", "0.9": "upgrade this muxsy"} {
		request, _ := http.NewRequest(http.MethodPost, "http://"+address+api.TicketPath, nil)
		request.Header.Set(api.ProtocolHeader, protocol)
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(response.Body)
		_ = response.Body.Close()
		if response.StatusCode != http.StatusUpgradeRequired || !strings.Contains(string(body), says) || response.Header.Get(api.HostHeader) != "testhost" {
			t.Fatalf("%s: status=%d body=%q host=%q", protocol, response.StatusCode, body, response.Header.Get(api.HostHeader))
		}
	}
	mismatch := &api.MismatchError{Client: api.Current, Daemon: api.Protocol{Major: 0, Minor: 9}, Host: "supermicro"}
	if !strings.Contains(mismatch.Error(), "upgrade the daemon on supermicro") {
		t.Fatalf("message=%q", mismatch.Error())
	}
}

func TestAHostRevokingItsOwnPairingGetsTheAnswerFirst(t *testing.T) {
	paths, address := serveNetwork(t)
	ctx := context.Background()
	paired, err := apiclient.Pair(ctx, apiclient.Remote{Address: address}, mintCode(t, paths, "laptop", api.PairPeer))
	if err != nil {
		t.Fatal(err)
	}
	remote, err := apiclient.DialNetwork(ctx, apiclient.Remote{Address: address}, paired.Token)
	if err != nil {
		t.Fatal(err)
	}
	defer remote.Close()
	var revoked api.Pairing
	if err := remote.Call(ctx, api.MethodPairRevoke, api.PairRevokeParams{Pairing: paired.ID}, &revoked); err != nil || revoked.ID != paired.ID {
		t.Fatalf("revoked=%+v err=%v", revoked, err)
	}
	callCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if _, err := remote.ListSessions(callCtx); err == nil {
		t.Fatal("the connection outlived its pairing")
	}
}
