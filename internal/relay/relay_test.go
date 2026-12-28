package relay_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/napisani/muxsy/internal/vcs"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
	"github.com/napisani/muxsy/internal/agents/delivery"
	"github.com/napisani/muxsy/internal/daemon"
	"github.com/napisani/muxsy/internal/daemon/daemontest"
	"github.com/napisani/muxsy/internal/enrich"
	"github.com/napisani/muxsy/internal/enrich/project"
	"github.com/napisani/muxsy/internal/host"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/mux/muxtest"
	"github.com/napisani/muxsy/internal/relay"
)

// direct reaches a daemon in this process: its socket stands for ssh and
// its port for the tunnel.
type direct struct {
	paths apiclient.Paths
	proto string
}

func (d direct) Ensure(ctx context.Context) (apiclient.Reach, error) {
	hello, err := apiclient.FetchHello(ctx, d.paths.Socket())
	if err != nil {
		return apiclient.Reach{}, err
	}
	proto := hello.Protocol.String()
	if d.proto != "" {
		proto = d.proto
	}
	return apiclient.Reach{Port: hello.Port, Proto: proto, Caps: hello.Caps, Host: hello.Host, Multiplexer: hello.Multiplexer}, nil
}

func (d direct) Code(ctx context.Context, label string) (string, error) {
	client, err := apiclient.Dial(ctx, d.paths.Socket())
	if err != nil {
		return "", err
	}
	defer client.Close()
	var code api.PairCode
	err = client.Call(ctx, api.MethodPairCreate, api.PairCreateParams{Label: label, Kind: api.PairPeer}, &code)
	return code.Code, err
}

func (d direct) Tunnel(ctx context.Context, port int) (apiclient.Remote, <-chan error, error) {
	done := make(chan error, 1)
	go func() {
		<-ctx.Done()
		done <- ctx.Err()
	}()
	return apiclient.Remote{Address: "127.0.0.1:" + strconv.Itoa(port)}, done, nil
}

type flakyRoute struct {
	direct
	ensures atomic.Int32
	closed  atomic.Bool
	drop    chan error
}

func (d *flakyRoute) Ensure(ctx context.Context) (apiclient.Reach, error) {
	d.ensures.Add(1)
	if d.closed.Load() {
		return apiclient.Reach{}, errors.New("destination is offline")
	}
	return d.direct.Ensure(ctx)
}

func (d *flakyRoute) Tunnel(_ context.Context, port int) (apiclient.Remote, <-chan error, error) {
	return apiclient.Remote{Address: "127.0.0.1:" + strconv.Itoa(port)}, d.drop, nil
}

func TestTheRelayUsesAFallbackAndKeepsItFirstOnReconnect(t *testing.T) {
	peer := startNode(t, "fallback-peer", muxtest.New(muxtest.Session("$1", "db")))
	primary := &flakyRoute{direct: direct{paths: peer.paths}, drop: make(chan error, 1)}
	backup := &flakyRoute{direct: direct{paths: peer.paths}, drop: make(chan error, 1)}
	primary.closed.Store(true)
	tokens := &memory{}
	links := relay.New("caller", tokens, func(route host.Config) relay.Transport {
		if route.Target == "lan" {
			return primary
		}
		return backup
	}, func([]api.Event) {}, slog.New(slog.DiscardHandler))
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	config := host.Config{Name: "peer", Target: "lan", Fallbacks: []string{"tailnet"}}
	if err := links.Configure(ctx, []host.Config{config}); err != nil {
		t.Fatal(err)
	}
	first, err := links.Await(ctx, "peer")
	if err != nil || first.Destination != "tailnet" || len(first.RouteFailures) != 1 {
		t.Fatalf("first connection: route=%q failures=%v err=%v", first.Destination, first.RouteFailures, err)
	}
	list := links.Merge(api.SessionList{})
	if len(list.All) != 1 || list.All[0].Host != "peer" || len(list.HostStates) != 1 {
		t.Fatalf("fallback did not retain one logical host: %+v", list)
	}
	primary.closed.Store(false)
	backup.drop <- errors.New("link ended")
	for ctx.Err() == nil {
		next, err := links.Peer("peer")
		if err == nil && next.Client != first.Client {
			if next.Destination != "tailnet" || primary.ensures.Load() != 1 {
				t.Fatalf("reconnect used %q; primary was tried %d times", next.Destination, primary.ensures.Load())
			}
			token, _ := tokens.Token(ctx, host.Config{Name: "peer", Target: "lan"})
			if token != "" {
				t.Fatal("the fallback's pairing was stored for the primary route")
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the fallback did not reconnect")
}

func TestTheRelayFindsAPeerWhenRoutesChangeAfterStartup(t *testing.T) {
	peer := startNode(t, "roaming-peer", muxtest.New(muxtest.Session("$1", "db")))
	lan := &flakyRoute{direct: direct{paths: peer.paths}, drop: make(chan error, 1)}
	tailnet := &flakyRoute{direct: direct{paths: peer.paths}, drop: make(chan error, 1)}
	lan.closed.Store(true)
	tailnet.closed.Store(true)
	routes := map[string]*flakyRoute{"lan": lan, "tailnet": tailnet}
	changed := make(chan struct{}, 1)
	links := relay.New("caller", &memory{}, func(route host.Config) relay.Transport {
		return routes[route.Target]
	}, func([]api.Event) {
		select {
		case changed <- struct{}{}:
		default:
		}
	}, slog.New(slog.DiscardHandler))
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if err := links.Configure(ctx, []host.Config{{Name: "peer", Target: "lan", Fallbacks: []string{"tailnet"}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := links.Await(ctx, "peer"); !errors.Is(err, relay.ErrUnreachable) {
		t.Fatalf("expected both routes to fail initially: %v", err)
	}

	waitForRoute := func(target string) {
		t.Helper()
		for {
			if live, err := links.Peer("peer"); err == nil && live.Destination == target {
				list := links.Merge(api.SessionList{})
				if len(list.HostStates) != 1 || list.HostStates[0].Freshness != api.Live || !hasRow(list, "peer:db") {
					t.Fatalf("route %s did not publish the live peer: %+v", target, list)
				}
				return
			}
			select {
			case <-changed:
			case <-ctx.Done():
				t.Fatalf("did not reconnect via %s: %+v", target, links.Merge(api.SessionList{}).HostStates)
			}
		}
	}
	tailnet.closed.Store(false)
	waitForRoute("tailnet")
	tailnet.closed.Store(true)
	tailnet.drop <- errors.New("tailnet disconnected")
	lan.closed.Store(false)
	waitForRoute("lan")
}

type misdirectedTunnel struct {
	direct
	otherPort int
}

type coldRoute struct{ direct }

func (d coldRoute) Ensure(ctx context.Context) (apiclient.Reach, error) {
	deadline, ok := ctx.Deadline()
	if !ok || time.Until(deadline) < 8*time.Second {
		return apiclient.Reach{}, errors.New("route does not allow enough time for the daemon to start")
	}
	return d.direct.Ensure(ctx)
}

func (d misdirectedTunnel) Tunnel(ctx context.Context, _ int) (apiclient.Remote, <-chan error, error) {
	return d.direct.Tunnel(ctx, d.otherPort)
}

func TestTheRelayAllowsAColdStartWithFallbacksConfigured(t *testing.T) {
	peer := startNode(t, "cold-peer", muxtest.New(muxtest.Session("$1", "build")))
	links := relay.New("caller", &memory{}, func(route host.Config) relay.Transport {
		if route.Target == "lan" {
			return coldRoute{direct: direct{paths: peer.paths}}
		}
		return direct{paths: peer.paths}
	}, func([]api.Event) {}, slog.New(slog.DiscardHandler))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	if err := links.Configure(ctx, []host.Config{{Name: "peer", Target: "lan", Fallbacks: []string{"tailnet"}}}); err != nil {
		t.Fatal(err)
	}
	await, stop := context.WithTimeout(ctx, 5*time.Second)
	defer stop()
	if live, err := links.Await(await, "peer"); err != nil || live.Destination != "lan" {
		t.Fatalf("destination=%q failures=%v err=%v", live.Destination, live.RouteFailures, err)
	}
}

func TestTheRelayChecksTheTunnelIdentityBeforePairing(t *testing.T) {
	peer := startNode(t, "wanted-peer", muxtest.New(muxtest.Session("$1", "wanted")))
	other := startNode(t, "different-peer", muxtest.New(muxtest.Session("$2", "different")))
	destination := direct{paths: peer.paths}
	wrong, err := (direct{paths: other.paths}).Ensure(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	tokens := &memory{}
	links := relay.New("caller", tokens, func(route host.Config) relay.Transport {
		if route.Target == "wrong" {
			return misdirectedTunnel{direct: destination, otherPort: wrong.Port}
		}
		return destination
	}, func([]api.Event) {}, slog.New(slog.DiscardHandler))
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := links.Configure(ctx, []host.Config{{Name: "peer", Target: "wrong", Fallbacks: []string{"right"}}}); err != nil {
		t.Fatal(err)
	}
	live, err := links.Await(ctx, "peer")
	if err != nil || live.Destination != "right" || len(live.RouteFailures) != 1 ||
		!strings.Contains(live.RouteFailures[0], "tunnel answered for") {
		t.Fatalf("route=%q failures=%v err=%v", live.Destination, live.RouteFailures, err)
	}
	if token, _ := tokens.Token(ctx, host.Config{Name: "peer", Target: "wrong"}); token != "" {
		t.Fatal("a mismatched tunnel got a pairing")
	}
}

// memory keeps peers' tokens, by host and destination.
type memory struct {
	mu     sync.Mutex
	tokens map[[2]string]string
	sets   int
}

func (m *memory) Token(_ context.Context, peer host.Config) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.tokens[[2]string{string(peer.Name), peer.Target}], nil
}

func (m *memory) SetToken(_ context.Context, peer host.Config, token string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.tokens == nil {
		m.tokens = map[[2]string]string{}
	}
	m.tokens[[2]string{string(peer.Name), peer.Target}] = token
	m.sets++
	return nil
}

// node is one host's daemon, relaying to the peers it is given.
type node struct {
	name    host.Name
	backend *muxtest.Backend
	paths   apiclient.Paths
	relay   *relay.Relay
	stop    func()
}

func startNode(t *testing.T, name host.Name, backend *muxtest.Backend, configure ...func(*daemon.Deps)) *node {
	t.Helper()
	deps := daemontest.Deps(t, backend, nil)
	deps.Self, deps.Listen = name, "127.0.0.1:0"
	deps.Windows = daemon.NewWindows(backend, name, daemontest.Attach)
	for _, change := range configure {
		change(&deps)
	}
	n := &node{name: name, backend: backend, paths: daemontest.ShortPaths(t)}
	var server *daemon.Server
	n.relay = relay.New(name, &memory{}, func(config host.Config) relay.Transport { return transports[config.Target] }, func(events []api.Event) { server.PublishRelayed(events) }, slog.New(slog.DiscardHandler))
	deps.Relay = n.relay
	server = daemon.New(deps)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- daemon.Run(ctx, n.paths, func() (*daemon.Server, error) { return server, nil }) }()
	n.stop = func() { cancel(); <-done }
	t.Cleanup(func() {
		if ctx.Err() == nil {
			n.stop()
		}
	})
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if _, err := apiclient.FetchHello(context.Background(), n.paths.Socket()); err == nil {
			transports[string(name)] = direct{paths: n.paths}
			return n
		}
	}
	t.Fatal("daemon did not listen")
	return nil
}

// transports are how each test host is reached, by name.
var transports = map[string]relay.Transport{}

func (n *node) link(t *testing.T, peers ...*node) {
	t.Helper()
	var hosts []host.Config
	for _, peer := range peers {
		hosts = append(hosts, host.Config{Name: peer.name, Target: string(peer.name)})
	}
	if err := n.relay.Configure(context.Background(), hosts); err != nil {
		t.Fatal(err)
	}
}

func (n *node) list(t *testing.T) api.SessionList {
	t.Helper()
	client, err := apiclient.Dial(context.Background(), n.paths.Socket())
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	list, err := client.ListSessions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func (n *node) waitFor(t *testing.T, what string, ok func(api.SessionList) bool) api.SessionList {
	t.Helper()
	var list api.SessionList
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if list = n.list(t); ok(list) {
			return list
		}
	}
	t.Fatalf("%s: %s; last list=%+v", n.name, what, list)
	return list
}

func names(list api.SessionList) string {
	var all []string
	for _, session := range list.All {
		all = append(all, string(session.Host)+":"+session.Name)
	}
	return strings.Join(all, ",")
}

func hasRow(list api.SessionList, row string) bool {
	return strings.Contains(","+names(list)+",", ","+row+",")
}

func TestEveryDaemonShowsEveryHostOnceAndRelaysOneHop(t *testing.T) {
	alpha := startNode(t, "alpha", muxtest.New(muxtest.Session("$1", "web")))
	beta := startNode(t, "beta", muxtest.New(muxtest.Session("$1", "db"), muxtest.Session("$2", "logs")))
	alpha.link(t, alpha, beta)
	beta.link(t, beta, alpha)

	merged := alpha.waitFor(t, "beta's rows never arrived", func(list api.SessionList) bool {
		return hasRow(list, "beta:db") && hasRow(list, "beta:logs")
	})
	if len(merged.All) != 3 || !hasRow(merged, "local:web") {
		t.Fatalf("alpha shows %s", names(merged))
	}
	if len(merged.HostStates) != 1 || merged.HostStates[0].Freshness != api.Live {
		t.Fatalf("host states=%+v", merged.HostStates)
	}
	beta.waitFor(t, "alpha's rows never arrived", func(list api.SessionList) bool {
		return len(list.All) == 3 && hasRow(list, "alpha:web")
	})

	// A change on beta reaches alpha's subscribers.
	client, err := apiclient.Dial(context.Background(), alpha.paths.Socket())
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	_, subscription, err := client.Subscribe(context.Background(), api.SubscribeParams{})
	if err != nil {
		t.Fatal(err)
	}
	beta.backend.SetSessions(muxtest.Session("$1", "db"), muxtest.Session("$2", "logs"), muxtest.Session("$3", "cache"))
	_ = apiclient.Notify(context.Background(), beta.paths.Socket())
	for deadline := time.Now().Add(3 * time.Second); ; {
		ctx, cancel := context.WithDeadline(context.Background(), deadline)
		event, err := subscription.Next(ctx)
		cancel()
		if err != nil {
			t.Fatalf("no relayed event: %v", err)
		}
		if event.Relayed && event.Type == api.EventSessionAdded && event.Session.Host == "beta" && event.Session.Name == "cache" {
			break
		}
	}
	alpha.waitFor(t, "beta's new row", func(list api.SessionList) bool { return len(list.All) == 4 })
}

func TestCallsToAnotherHostsSessionsAreForwarded(t *testing.T) {
	alpha := startNode(t, "alpha", muxtest.New(muxtest.Session("$1", "web")))
	beta := startNode(t, "beta", muxtest.New(muxtest.Session("$1", "db"), muxtest.Session("$2", "logs")))
	alpha.link(t, beta)
	alpha.waitFor(t, "beta's rows", func(list api.SessionList) bool { return hasRow(list, "beta:logs") })
	client, err := apiclient.Dial(context.Background(), alpha.paths.Socket())
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	ctx := context.Background()
	if err := client.SetSession(ctx, api.SessionSetParams{Session: "beta/db", Setting: "category", Value: "PR"}); err != nil {
		t.Fatal(err)
	}
	if list := beta.list(t); list.All[0].Category != "PR" && list.All[1].Category != "PR" {
		t.Fatalf("beta=%+v", list.All)
	}
	alpha.waitFor(t, "the category relayed back", func(list api.SessionList) bool {
		for _, session := range list.All {
			if session.Host == "beta" && session.Name == "db" {
				return session.Category == "PR"
			}
		}
		return false
	})
	if err := client.SetSession(ctx, api.SessionSetParams{Session: "beta/db", Setting: api.SettingLabel, Value: "area=data"}); err != nil {
		t.Fatal(err)
	}
	alpha.waitFor(t, "the label relayed back as a facet, under beta's name here", func(list api.SessionList) bool {
		for _, session := range list.All {
			if session.Host == "beta" && session.Name == "db" {
				return slices.Equal(session.Facets["area"], []string{"data"}) && slices.Equal(session.Facets[api.FacetHost], []string{"beta"})
			}
		}
		return false
	})
	removed, err := client.RemoveSession(ctx, api.SessionRemoveParams{Session: api.SessionRef{Host: "beta", ID: "$2"}, Name: "logs"})
	if err != nil || removed.Failure != "" || removed.Ref.Host != "beta" {
		t.Fatalf("removed=%+v err=%v", removed, err)
	}
	if hasRow(beta.list(t), "local:logs") {
		t.Fatal("beta still has logs")
	}
	if _, err := client.CreateSession(ctx, api.SessionCreateParams{Host: "beta", Name: "new"}); err != nil {
		t.Fatal(err)
	}
	if len(beta.backend.Created) != 1 {
		t.Fatalf("created on beta=%+v", beta.backend.Created)
	}
}

func TestAPeerThatGoesAwayLeavesItsRowsStale(t *testing.T) {
	alpha := startNode(t, "alpha", muxtest.New(muxtest.Session("$1", "web")))
	beta := startNode(t, "beta", muxtest.New(muxtest.Session("$1", "db")))
	alpha.link(t, beta)
	alpha.waitFor(t, "beta's rows", func(list api.SessionList) bool { return hasRow(list, "beta:db") })
	beta.stop()
	stale := alpha.waitFor(t, "beta never went stale", func(list api.SessionList) bool {
		return len(list.HostStates) == 1 && list.HostStates[0].Freshness == api.Stale
	})
	if !hasRow(stale, "beta:db") || stale.HostStates[0].Err == "" {
		t.Fatalf("stale=%+v", stale)
	}
	for _, session := range stale.All {
		if session.Host == "beta" && session.Freshness != api.Stale {
			t.Fatalf("beta's row is %v", session.Freshness)
		}
	}
	client, err := apiclient.Dial(context.Background(), alpha.paths.Socket())
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	err = client.SetSession(context.Background(), api.SessionSetParams{Session: "beta/db", Setting: "alert", Value: "x"})
	if !errors.Is(err, api.ErrUnreachable) {
		t.Fatalf("a call to a host that is down: %v", err)
	}
}

func TestAPeerOnAnotherMajorProtocolIsMarkedIncompatible(t *testing.T) {
	alpha := startNode(t, "alpha", muxtest.New(muxtest.Session("$1", "web")))
	beta := startNode(t, "beta", muxtest.New(muxtest.Session("$1", "db")))
	transports["beta"] = direct{paths: beta.paths, proto: "9.0"}
	alpha.link(t, beta)
	list := alpha.waitFor(t, "no incompatibility", func(list api.SessionList) bool {
		return len(list.HostStates) == 1 && strings.Contains(list.HostStates[0].Err, "major protocol")
	})
	if hasRow(list, "beta:db") {
		t.Fatalf("rows from an incompatible host: %s", names(list))
	}
}

func TestAHostDroppedFromTheListTakesItsRowsAway(t *testing.T) {
	alpha := startNode(t, "alpha", muxtest.New(muxtest.Session("$1", "web")))
	beta := startNode(t, "beta", muxtest.New(muxtest.Session("$1", "db")))
	alpha.link(t, beta)
	alpha.waitFor(t, "beta's rows", func(list api.SessionList) bool { return hasRow(list, "beta:db") })
	alpha.link(t)
	alpha.waitFor(t, "beta still listed", func(list api.SessionList) bool {
		return !hasRow(list, "beta:db") && len(list.HostStates) == 0
	})
}

// row is list's row of session on host.
func row(t *testing.T, list api.SessionList, on host.Name, session string) api.Session {
	t.Helper()
	for _, found := range list.All {
		if found.Host == string(on) && found.Name == session {
			return found
		}
	}
	t.Fatalf("no %s:%s in %s", on, session, names(list))
	return api.Session{}
}

// A multiplexer whose clients reach other hosts' servers shows a peer's
// session in the caller's client, with no window onto the peer.
func TestPickingAnotherHostsSessionOfTheSameMultiplexerShowsItNatively(t *testing.T) {
	alphaMux := muxtest.New(muxtest.Session("session:a", "web"))
	alphaMux.Multiplexer, alphaMux.Client = "rex", "client:app"
	alphaMux.Supports.PeerSessions = true
	alpha := startNode(t, "alpha", alphaMux)
	betaMux := muxtest.New(muxtest.Session("session:b", "db"))
	betaMux.Multiplexer = "rex"
	beta := startNode(t, "beta", betaMux)
	alpha.link(t, beta)
	db := row(t, alpha.waitFor(t, "beta's rows", func(list api.SessionList) bool { return hasRow(list, "beta:db") }), "beta", "db")
	client, err := apiclient.Dial(context.Background(), alpha.paths.Socket())
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	params := api.SessionSwitchParams{Host: "beta", Session: db.ID, ShortID: db.ShortID, Name: "db", Window: "@session:b", Caller: api.Caller{Client: "client:app"}}
	if err := client.SwitchSession(context.Background(), params); err != nil {
		t.Fatal(err)
	}
	if log := alphaMux.Log(); len(log) != 1 || log[0] != "show-peer session:b @session:b client:app" {
		t.Fatalf("alpha operations=%q", log)
	}
}

// A peer's session on the other multiplexer is refused, naming both.
func TestPickingAnotherHostsSessionOfTheOtherMultiplexerIsRefused(t *testing.T) {
	alphaMux := muxtest.New(muxtest.Session("session:a", "web"))
	alphaMux.Multiplexer = "rex"
	alphaMux.Supports.PeerSessions = true
	alpha := startNode(t, "alpha", alphaMux)
	betaMux := muxtest.New(muxtest.Session("$1", "db"))
	betaMux.Multiplexer = "tmux"
	beta := startNode(t, "beta", betaMux)
	alpha.link(t, beta)
	db := row(t, alpha.waitFor(t, "beta's rows", func(list api.SessionList) bool { return hasRow(list, "beta:db") }), "beta", "db")
	client, err := apiclient.Dial(context.Background(), alpha.paths.Socket())
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	err = client.SwitchSession(context.Background(), api.SessionSwitchParams{Host: "beta", Session: db.ID, ShortID: db.ShortID, Name: "db", Caller: api.Caller{Client: "client:app"}})
	var rpcErr *api.Error
	if !errors.As(err, &rpcErr) || rpcErr.Code != api.CodeUnsupported {
		t.Fatalf("err=%v", err)
	}
	if log := alphaMux.Log(); len(log) != 0 {
		t.Fatalf("alpha operations=%q", log)
	}
}

func TestPickingAnotherHostsSessionShowsItInThatHostsWindow(t *testing.T) {
	alphaMux := muxtest.New(muxtest.Session("$1", "web"))
	alphaMux.Client = "/dev/ttys004"
	alpha := startNode(t, "alpha", alphaMux)
	beta := startNode(t, "beta", muxtest.New(muxtest.Session("$1", "db"), muxtest.Session("$2", "logs")))
	alpha.link(t, beta)
	db := row(t, alpha.waitFor(t, "beta's rows", func(list api.SessionList) bool { return hasRow(list, "beta:db") }), "beta", "db")

	// Nothing runs a test window's attach, so this stands for it: once alpha
	// opens the window, its client registers with beta and attaches.
	attached := make(chan error, 1)
	go func() {
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
			if len(alphaMux.Log()) == 0 || !strings.HasPrefix(alphaMux.Log()[0], "create name=_muxsy_to_beta_ttys004") {
				continue
			}
			client, err := apiclient.Dial(context.Background(), beta.paths.Socket())
			if err != nil {
				attached <- err
				return
			}
			defer client.Close()
			registered, err := client.RegisterClient(context.Background(), api.ClientRegisterParams{ID: "alpha.ttys004", PID: 4242})
			if err == nil {
				beta.backend.SetClients(mux.Client{ID: "/dev/ttys900", PID: 4242, Session: mux.SessionID(registered.Session)})
			}
			attached <- err
			return
		}
		attached <- errors.New("alpha opened no window onto beta")
	}()
	client, err := apiclient.Dial(context.Background(), alpha.paths.Socket())
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	err = client.SwitchSession(context.Background(), api.SessionSwitchParams{Host: "beta", ShortID: db.ShortID, Name: "db", Caller: api.Caller{Pane: "%$1"}})
	if attachErr := <-attached; err != nil || attachErr != nil {
		t.Fatalf("switch err=%v attach err=%v", err, attachErr)
	}
	if log := beta.backend.Log(); log[len(log)-1] != "switch $1 /dev/ttys900" {
		t.Fatalf("beta operations=%q", log)
	}
	if log := alphaMux.Log(); log[len(log)-1] != "switch $100 /dev/ttys004" {
		t.Fatalf("alpha operations=%q", log)
	}
	if hasRow(alpha.list(t), "local:_muxsy_to_beta_ttys004") || hasRow(alpha.list(t), "beta:"+daemon.LandingName) {
		t.Fatalf("muxsy's own sessions are listed: %s", names(alpha.list(t)))
	}

	// The next switch to beta reuses the window, and a renamed row is refused.
	logs := row(t, alpha.list(t), "beta", "logs")
	if err := client.SwitchSession(context.Background(), api.SessionSwitchParams{Host: "beta", ShortID: logs.ShortID, Name: "logs", Caller: api.Caller{Pane: "%$1"}}); err != nil {
		t.Fatal(err)
	}
	if created := len(alphaMux.Created); created != 1 {
		t.Fatalf("windows created=%d", created)
	}
	err = client.SwitchSession(context.Background(), api.SessionSwitchParams{Host: "beta", ShortID: logs.ShortID, Name: "old-name", Caller: api.Caller{Pane: "%$1"}})
	if !errors.Is(err, api.ErrRenamed) {
		t.Fatalf("a renamed session: %v", err)
	}
}

func TestAnotherHostsSessionIsLookedUpThereAndAnsweredHere(t *testing.T) {
	alpha := startNode(t, "alpha", muxtest.New(muxtest.Session("$1", "web")), func(deps *daemon.Deps) {
		deps.Enrichers = []enrich.Enricher{project.New()}
	})
	var mu sync.Mutex
	var read []string
	beta := startNode(t, "beta", muxtest.New(muxtest.Session("$1", "db")), func(deps *daemon.Deps) {
		deps.CheckoutState = func(id string) (vcs.State, bool, error) {
			mu.Lock()
			defer mu.Unlock()
			read = append(read, id)
			return vcs.State{RemoteURL: "https://github.com/napisani/muxsy.git", Line: "main"}, true, nil
		}
	})
	alpha.link(t, beta)
	db := row(t, alpha.waitFor(t, "beta's rows", func(list api.SessionList) bool { return hasRow(list, "beta:db") }), "beta", "db")
	client, err := apiclient.Dial(context.Background(), alpha.paths.Socket())
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	result, err := client.EnrichSession(context.Background(), api.SessionEnrichParams{Host: "beta", ShortID: db.ShortID, Name: "db"})
	if err != nil || len(result.Lookups) != 1 || result.Lookups[0].State != api.LookupPresent || result.Metadata.Project != "muxsy" {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	mu.Lock()
	if len(read) != 1 || read[0] != "$1" {
		t.Fatalf("beta read git for %v", read)
	}
	mu.Unlock()
	// beta keeps the answer, so its row carries it to every host.
	alpha.waitFor(t, "beta's row without its project", func(list api.SessionList) bool {
		return row(t, list, "beta", "db").Metadata.Project == "muxsy"
	})
}

func TestAnEntryThatReachesThisHostIsDropped(t *testing.T) {
	alpha := startNode(t, "alpha", muxtest.New(muxtest.Session("$1", "web")))
	transports["alpha-alias"] = transports["alpha"]
	if err := alpha.relay.Configure(context.Background(), []host.Config{{Name: "alias", Target: "alpha-alias"}}); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(3 * time.Second); alpha.relay.Known("alias") && time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
	}
	if alpha.relay.Known("alias") {
		t.Fatal("the entry for this host is still linked")
	}
	if list := alpha.list(t); len(list.All) != 1 || len(list.HostStates) != 0 {
		t.Fatalf("alpha shows %s, states %+v", names(list), list.HostStates)
	}
	if err := alpha.relay.Configure(context.Background(), []host.Config{{Name: "alias", Target: "alpha-alias"}}); err != nil || alpha.relay.Known("alias") {
		t.Fatalf("a reload linked the entry again: %v", err)
	}
}

// reportTo posts adapter reports to a node's daemon.
func reportTo(t *testing.T, n *node, lines ...string) {
	t.Helper()
	if err := post(n, lines...); err != nil {
		t.Fatal(err)
	}
}

// post sends adapter reports to a node's daemon, as an adapter does.
func post(n *node, lines ...string) error {
	client := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		var dialer net.Dialer
		return dialer.DialContext(ctx, "unix", n.paths.Socket())
	}}}
	response, err := client.Post("http://muxsy"+api.AgentPath, "application/x-ndjson", strings.NewReader(strings.Join(lines, "\n")+"\n"))
	if err != nil {
		return err
	}
	return response.Body.Close()
}

func TestAMessageToAnotherHostsAgentIsDeliveredThereWithItsSender(t *testing.T) {
	alphaMux := muxtest.New(muxtest.Session("$1", "web"))
	alphaMux.SetScreen("%$1", "────\n❯ \n────\n", 2, 1)
	betaMux := muxtest.New(muxtest.Session("$1", "db"))
	betaMux.SetScreen("%$1", "────\n❯ \n────\n", 2, 1)
	alpha := startNode(t, "alpha", alphaMux)
	beta := startNode(t, "beta", betaMux)
	// beta's Claude reports its turn starting on Enter, as a real one does.
	betaMux.Hook = func(operation string) {
		if operation == "submit %$1" {
			_ = post(beta, `{"v":1,"agent":"claude","session":"s1","pane":"%$1","event":"UserPromptSubmit","turn":"p1"}`)
		}
	}
	alpha.link(t, beta)
	alpha.waitFor(t, "beta's rows", func(list api.SessionList) bool { return hasRow(list, "beta:db") })
	// The test's own process is alpha's agent, so its calls are that agent's.
	start := `{"v":1,"agent":"claude","session":"s1","pane":"%%$1","event":"SessionStart","detail":"startup","pid":%d}`
	reportTo(t, alpha, fmt.Sprintf(start, os.Getpid()))
	reportTo(t, beta, fmt.Sprintf(start, 0))

	client, err := apiclient.Dial(context.Background(), alpha.paths.Socket())
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	ctx := context.Background()
	sent, err := client.Send(ctx, api.SendParams{Agent: "beta/a1", Text: "check the db"})
	if err != nil || sent.ID != "beta/m1" || sent.Agent != "beta/a1" || sent.From != "alpha/a1" {
		t.Fatalf("sent=%+v err=%v", sent, err)
	}
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if sent, err = client.SendStatus(ctx, api.SendStatusParams{Send: "beta/m1"}); err == nil && sent.State == string(delivery.Submitted) {
			break
		}
	}
	if sent.State != string(delivery.Submitted) {
		t.Fatalf("sent=%+v err=%v", sent, err)
	}
	pasted := betaMux.Pasted["%$1"]
	if len(pasted) != 1 || !strings.Contains(pasted[0], "Message from agent alpha/a1 (claude") || !strings.Contains(pasted[0], "muxsy agent send alpha/a1 ") {
		t.Fatalf("pasted=%q", pasted)
	}
	if read, err := client.Read(ctx, api.ReadParams{Agent: "beta/a1"}); err != nil || read.Agent != "beta/a1" || !strings.Contains(read.Screen, "❯") {
		t.Fatalf("read=%+v err=%v", read, err)
	}
	waited, err := client.Wait(ctx, api.WaitParams{Send: "beta/m1", TimeoutSeconds: seconds(5)})
	if err != nil || waited.Result != api.WaitPending || !strings.HasPrefix(waited.WaitID, "beta/") {
		t.Fatalf("waited=%+v err=%v", waited, err)
	}
	betaClient, err := apiclient.Dial(ctx, beta.paths.Socket())
	if err != nil {
		t.Fatal(err)
	}
	defer betaClient.Close()
	entries, err := betaClient.AuditQuery(ctx, api.AuditFilter{})
	if err != nil || len(entries) == 0 || entries[0].Agent != "alpha/a1" || entries[0].Action != api.MethodSend {
		t.Fatalf("beta's audit=%+v err=%v", entries, err)
	}
}

func seconds(value float64) *float64 { return &value }

// held is a peer whose daemon answers ensure only once released, and then
// refuses.
type held struct{ release chan struct{} }

func (h held) Ensure(ctx context.Context) (apiclient.Reach, error) {
	select {
	case <-h.release:
	case <-ctx.Done():
	}
	return apiclient.Reach{}, errors.New("refused")
}

func (held) Code(context.Context, string) (string, error) { return "", errors.New("refused") }

func (held) Tunnel(context.Context, int) (apiclient.Remote, <-chan error, error) {
	return apiclient.Remote{}, nil, errors.New("refused")
}

func TestAwaitingAPeerWaitsOutItsFirstAttemptOnly(t *testing.T) {
	peer := held{release: make(chan struct{})}
	r := relay.New("alpha", &memory{}, func(host.Config) relay.Transport { return peer }, func([]api.Event) {}, slog.New(slog.DiscardHandler))
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	if err := r.Configure(ctx, []host.Config{{Name: "beta", Target: "beta"}}); err != nil {
		t.Fatal(err)
	}
	attempt := func() string { return r.Merge(api.SessionList{}).HostStates[0].Err }
	soon, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := r.Await(soon, "beta"); !errors.Is(err, relay.ErrUnreachable) || attempt() != "" {
		t.Fatalf("a peer still connecting, awaited too briefly: err=%v attempt=%q", err, attempt())
	}
	close(peer.release)
	if _, err := r.Await(context.Background(), "beta"); !errors.Is(err, relay.ErrUnreachable) || attempt() == "" {
		t.Fatalf("Await returned before the first attempt ended: err=%v", err)
	}
}

// A peer's notice that its automations changed reaches this host's
// subscribers under the peer's name.
func TestAPeersAutomationNoticeIsPassedOn(t *testing.T) {
	alpha := startNode(t, "alpha", muxtest.New(muxtest.Session("$1", "web")))
	beta := startNode(t, "beta", muxtest.New(muxtest.Session("$1", "db")))
	alpha.link(t, beta)
	alpha.waitFor(t, "beta's rows", func(list api.SessionList) bool { return hasRow(list, "beta:db") })
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	here, err := apiclient.Dial(ctx, alpha.paths.Socket())
	if err != nil {
		t.Fatal(err)
	}
	defer here.Close()
	_, subscription, err := here.Subscribe(ctx, api.SubscribeParams{})
	if err != nil {
		t.Fatal(err)
	}
	there, err := apiclient.Dial(ctx, beta.paths.Socket())
	if err != nil {
		t.Fatal(err)
	}
	defer there.Close()
	spec := api.AutomationSpec{Name: "nudge", Schedule: &api.ScheduleSpec{Every: "2h"}, Run: `muxsy.skip("quiet")`}
	if _, err := there.AutomationAdd(ctx, api.AutomationAddParams{Automation: spec}); err != nil {
		t.Fatal(err)
	}
	for {
		event, err := subscription.Next(ctx)
		if err != nil {
			t.Fatalf("no notice from beta: %v", err)
		}
		if event.Type == api.EventAutomationChanged && event.Host == "beta" {
			if !event.Relayed {
				t.Fatalf("event=%+v", event)
			}
			return
		}
	}
}

func TestAPersonMarksAnotherHostsAgentThroughItsOwnDaemon(t *testing.T) {
	alpha := startNode(t, "alpha", muxtest.New(muxtest.Session("$1", "web")))
	beta := startNode(t, "beta", muxtest.New(muxtest.Session("$1", "db")))
	alpha.link(t, beta)
	alpha.waitFor(t, "beta's rows", func(list api.SessionList) bool { return hasRow(list, "beta:db") })
	reportTo(t, beta,
		`{"v":1,"agent":"claude","session":"s1","pane":"%$1","event":"UserPromptSubmit","turn":"p1"}`,
		`{"v":1,"agent":"claude","session":"s1","pane":"%$1","event":"Stop","turn":"p1"}`)

	shown := func(list api.SessionList) *api.Attention {
		for _, agent := range list.Agents {
			if agent.Host == "beta" && agent.ID == "a1" {
				return agent.Attention
			}
		}
		return nil
	}
	alpha.waitFor(t, "beta's finished agent as unread", func(list api.SessionList) bool {
		attention := shown(list)
		return attention != nil && attention.Status == api.AttentionUnread
	})

	client, err := apiclient.Dial(context.Background(), alpha.paths.Socket())
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	marked, err := client.Mark(context.Background(), api.MarkParams{Agent: "beta/a1", Action: api.MarkPin})
	if err != nil || marked.Agent.ID != "beta/a1" || marked.Agent.Attention == nil || !marked.Agent.Attention.Pinned {
		t.Fatalf("marked=%+v err=%v", marked, err)
	}
	alpha.waitFor(t, "the mark in alpha's list of beta's agent", func(list api.SessionList) bool {
		attention := shown(list)
		return attention != nil && attention.Pinned
	})
	if own := beta.list(t); len(own.Agents) != 1 || own.Agents[0].Attention == nil || !own.Agents[0].Attention.Pinned {
		t.Fatalf("beta did not keep the mark: %+v", own.Agents)
	}
}
