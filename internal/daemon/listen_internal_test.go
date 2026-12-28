package daemon

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/devin"
	"github.com/napisani/muxsy/internal/agents/kinds"
	"github.com/napisani/muxsy/internal/auth"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/mux/muxtest"
	"github.com/napisani/muxsy/internal/store/sqlite/sqlitetest"
)

// fakeConn is a connection from address.
type fakeConn struct {
	net.Conn
	address net.Addr
	closed  *bool
}

func (c fakeConn) RemoteAddr() net.Addr { return c.address }
func (c fakeConn) Close() error         { *c.closed = true; return nil }

// queue is a listener that hands out its connections, then fails.
type queue struct {
	net.Listener
	conns []net.Conn
}

func (q *queue) Accept() (net.Conn, error) {
	if len(q.conns) == 0 {
		return nil, errors.New("no more")
	}
	conn := q.conns[0]
	q.conns = q.conns[1:]
	return conn, nil
}

func TestAWideListenerDropsPeersOutsideTrustedNetworks(t *testing.T) {
	var outsiderClosed, tailnetClosed bool
	outsider := fakeConn{address: &net.TCPAddr{IP: net.ParseIP("8.8.8.8"), Port: 5000}, closed: &outsiderClosed}
	tailnet := fakeConn{address: &net.TCPAddr{IP: net.ParseIP("100.100.1.2"), Port: 5000}, closed: &tailnetClosed}
	listener := trustedListener{Listener: &queue{conns: []net.Conn{outsider, tailnet}}, logger: slog.New(slog.DiscardHandler)}
	accepted, err := listener.Accept()
	if err != nil || accepted.RemoteAddr().String() != "100.100.1.2:5000" {
		t.Fatalf("accepted=%v err=%v", accepted, err)
	}
	if !outsiderClosed || tailnetClosed {
		t.Fatalf("outsider closed=%v tailnet closed=%v", outsiderClosed, tailnetClosed)
	}
}

func TestTicketStoreFailureIsNotACredentialRefusal(t *testing.T) {
	db := sqlitetest.Open(t)
	s := &Server{deps: Deps{Pairings: auth.New(db.Pairings(), time.Now)}}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	for _, required := range []api.PairingKind{"", api.PairPeer} {
		if _, status := s.issueTicket(t.Context(), "token", required); status != http.StatusInternalServerError {
			t.Fatalf("required=%q: status=%d", required, status)
		}
	}
}

func TestPlainPeerRoutesRequireActualLoopback(t *testing.T) {
	s := &Server{}
	check := s.loopbackPeer(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	for address, want := range map[string]int{
		"127.0.0.1:6789": http.StatusNoContent, "[::1]:6789": http.StatusNoContent,
		"192.168.1.1:6789": http.StatusUnauthorized, "100.64.0.1:6789": http.StatusUnauthorized,
	} {
		req := httptest.NewRequest(http.MethodPost, "http://localhost/v1/pair", nil)
		req.RemoteAddr = address
		req.Header.Set("X-Forwarded-For", "127.0.0.1")
		response := httptest.NewRecorder()
		check(response, req)
		if response.Code != want {
			t.Fatalf("peer %s got %d, want %d", address, response.Code, want)
		}
	}
}

// A revocation that arrives while a connection checks its pairing waits for
// the connection to be recorded, then closes it.
func TestARevocationDuringTheCheckClosesTheConnection(t *testing.T) {
	var c connections
	paired := true
	revoked := make(chan struct{})
	check := func(string) (bool, error) {
		stands := paired
		go func() {
			_, _, _ = c.revoke(func() (string, error) { paired = false; return "p1", nil }, 0)
			close(revoked)
		}()
		select {
		case <-revoked:
		case <-time.After(100 * time.Millisecond):
		}
		return stands, nil
	}
	closed := false
	_, opened, err := c.track("p1", func() { closed = true }, check)
	<-revoked
	if err != nil || (opened && !closed) {
		t.Fatalf("a connection outlived its pairing: opened=%v closed=%v err=%v", opened, closed, err)
	}
}

func TestAConnectionCannotOpenAfterItsPairingIsRevoked(t *testing.T) {
	var c connections
	paired := map[string]bool{"p1": true}
	stillPaired := func(id string) (bool, error) { return paired[id], nil }
	closed := map[int]bool{}
	keyFor := func() int {
		key, ok, err := c.track("p1", nil, stillPaired)
		if err != nil || !ok {
			t.Fatal("refused while paired")
		}
		return key
	}
	first, caller := keyFor(), keyFor()
	c.open["p1"][first] = func() { closed[first] = true }
	c.open["p1"][caller] = func() { closed[caller] = true }

	id, closeCaller, err := c.revoke(func() (string, error) { delete(paired, "p1"); return "p1", nil }, caller)
	if err != nil || id != "p1" || !closed[first] || closed[caller] {
		t.Fatalf("id=%q closed=%v err=%v", id, closed, err)
	}
	closeCaller()
	if !closed[caller] {
		t.Fatal("the caller's connection stayed open")
	}
	if _, ok, _ := c.track("p1", nil, stillPaired); ok {
		t.Fatal("a connection opened after its pairing was revoked")
	}
}

// A call another host forwards, or a paired client makes, carries no
// provenance beyond an agent it names, so the daemon marks nothing seen for
// it: that client marks with agent.mark, which is checked where it starts.
func TestACallOverTheNetworkIsNotAPersonsAtThisSocket(t *testing.T) {
	s := &Server{}
	if !s.callerOf(context.Background(), nil).person() {
		t.Fatal("a call on the socket from no agent is a person's")
	}
	network := context.WithValue(context.Background(), connectionKey{}, 1)
	if s.callerOf(network, nil).person() {
		t.Fatal("a call over the network counted as a person's here")
	}
}

// An agent of a program that reports nothing, as a Devin Cloud session's,
// is the process its pane runs: what that process starts is the agent's,
// which may not answer dialogs or mark agents as a person does.
func TestAnAgentThatReportsNothingIsThePaneItRuns(t *testing.T) {
	backend := muxtest.New()
	backend.Processes = map[mux.PaneID]int{"%1": 4242, "%2": 5353, "%3": 6464}
	s := &Server{deps: Deps{Backend: backend, Agents: agents.NewTracker(kinds.All(), map[string]agents.Agent{
		"a1": {Kind: devin.CloudKind, Pane: "%1", State: agents.Settled},
		"a2": {Kind: devin.CloudKind, Pane: "%2", State: agents.Exited},
		// One that reports is its reported process, which it has not named yet.
		"a3": {Kind: devin.Kind, Pane: "%3", State: agents.Unknown},
	}, 3, time.Now)}}
	from := func(ancestry ...int) caller {
		return s.callerOf(context.WithValue(context.Background(), peerKey{}, ancestry), nil)
	}
	if c := from(9001, 4242, 1); !c.isAgent || c.agent.ID != "a1" || c.person() {
		t.Fatalf("a process under the agent's pane: %+v", c.agent)
	}
	if c := from(9001, 5353, 1); c.isAgent {
		t.Fatalf("a process under an exited agent's pane: %+v", c.agent)
	}
	if c := from(9001, 6464, 1); c.isAgent {
		t.Fatalf("a process under a reporting agent's pane, before its report: %+v", c.agent)
	}
	if c := from(9001, 1); c.isAgent || !c.person() {
		t.Fatalf("a process under no agent: %+v", c.agent)
	}
}
