// Package relay links a daemon to every other host's daemon, so each shows
// all hosts' sessions and agents and forwards calls to the host that owns
// them. Relaying is one hop: a link asks a peer for its own sessions only.
package relay

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
	"github.com/napisani/muxsy/internal/facets"
	"github.com/napisani/muxsy/internal/host"
	"github.com/napisani/muxsy/internal/snapshot"
)

// Transport reaches one peer's daemon.
type Transport interface {
	// Ensure starts the peer's daemon if it is not running.
	Ensure(ctx context.Context) (apiclient.Reach, error)
	// Code mints a pairing code on the peer for the host named label.
	Code(ctx context.Context, label string) (string, error)
	// Tunnel makes the peer's port reachable here until ctx ends; the
	// channel yields the tunnel's end.
	Tunnel(ctx context.Context, port int) (apiclient.Remote, <-chan error, error)
}

// Tokens keeps the token each peer gave this daemon. A token is for one ssh
// destination: a host name pointed elsewhere must pair again, so the old
// peer's token never reaches the new one.
type Tokens interface {
	Token(ctx context.Context, peer host.Config) (string, error)
	SetToken(ctx context.Context, peer host.Config, token string) error
}

const (
	firstBackoff = time.Second
	lastBackoff  = time.Minute
	// stableLink is how long a link must stay up for a later loss to retry
	// from the first backoff.
	stableLink = 30 * time.Second
	// incompatibleRetry waits for one side to be upgraded.
	incompatibleRetry = 5 * time.Minute
	// tunnelReady bounds the wait for a tunnel to start forwarding.
	tunnelReady = 5 * time.Second
	stepTimeout = 30 * time.Second
)

// ErrIncompatible is a peer on another major protocol version.
var ErrIncompatible = errors.New("speaks another major protocol version")

// Relay holds one link per peer.
type Relay struct {
	self      host.Name
	tokens    Tokens
	transport func(host.Config) Transport
	// publish hands relayed events to the local daemon's subscribers.
	publish func([]api.Event)
	logger  *slog.Logger

	mu    sync.Mutex
	links map[host.Name]*link
	// selves are hosts entries that turned out to reach this daemon, under
	// a name and address its own host name does not match.
	selves map[host.Name]host.Config
}

// publishFrom publishes a link's events unless the link was replaced or
// removed meanwhile, which would bring back rows already taken away.
func (r *Relay) publishFrom(from *link, events []api.Event) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.links[from.config.Name] == from {
		r.publish(events)
	}
}

func New(self host.Name, tokens Tokens, transport func(host.Config) Transport, publish func([]api.Event), logger *slog.Logger) *Relay {
	return &Relay{self: self, tokens: tokens, transport: transport, publish: publish, logger: logger, links: make(map[host.Name]*link), selves: make(map[host.Name]host.Config)}
}

// errSelf reports a hosts entry whose daemon is this one.
var errSelf = errors.New("the entry reaches this host")

// dropSelf stops treating from as a peer: its daemon is this one.
func (r *Relay) dropSelf(from *link) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.links[from.config.Name] != from {
		return
	}
	delete(r.links, from.config.Name)
	r.selves[from.config.Name] = from.config
	r.publish([]api.Event{from.goneEvent()})
	r.logger.Info("relay.self", "entry", string(from.config.Name))
}

// Configure links to every peer in hosts but this host, keeping links whose
// configuration is unchanged and stopping those of hosts no longer listed.
func (r *Relay) Configure(ctx context.Context, hosts []host.Config) error {
	peers, err := host.Peers(hosts, r.self)
	if err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	wanted := make(map[host.Name]host.Config)
	for _, peer := range peers {
		if self, known := r.selves[peer.Name]; !known || !self.Equal(peer) {
			wanted[peer.Name] = peer
		}
	}
	for name, existing := range r.links {
		if config, ok := wanted[name]; !ok || !config.Equal(existing.config) {
			existing.stop()
			delete(r.links, name)
			r.publish([]api.Event{existing.goneEvent()})
		}
	}
	for name, config := range wanted {
		if _, running := r.links[name]; running {
			continue
		}
		linkCtx, cancel := context.WithCancel(ctx)
		started := &link{config: config, relay: r, stop: cancel, state: api.HostState{Name: string(name), Freshness: api.Stored}, tried: make(chan struct{})}
		r.links[name] = started
		go started.run(linkCtx)
	}
	return nil
}

func (r *Relay) sorted() []*link {
	r.mu.Lock()
	defer r.mu.Unlock()
	links := make([]*link, 0, len(r.links))
	for _, link := range r.links {
		links = append(links, link)
	}
	slices.SortFunc(links, func(a, b *link) int { return strings.Compare(string(a.config.Name), string(b.config.Name)) })
	return links
}

// Merge adds every peer's sessions, link state and agents to list, the local
// daemon's own.
func (r *Relay) Merge(list api.SessionList) api.SessionList {
	for _, link := range r.sorted() {
		sessions, state, linked := link.view()
		list.All = append(list.All, sessions...)
		list.HostStates = append(list.HostStates, state)
		list.Agents = append(list.Agents, linked...)
	}
	return list
}

// The Relay's errors, which name the host before them.
var (
	ErrUnknownHost = errors.New("is not in the hosts list")
	ErrUnreachable = errors.New("is not reachable now")
)

// Peer is a live link's connection to name's daemon, with the protocol it
// speaks and the methods it serves, for calls to forward.
func (r *Relay) Peer(name host.Name) (Connection, error) {
	r.mu.Lock()
	link, ok := r.links[name]
	r.mu.Unlock()
	if !ok {
		return Connection{}, fmt.Errorf("%s %w", name, ErrUnknownHost)
	}
	return link.connection()
}

// Await is Peer, once the link has finished its first attempt to connect or
// ctx ends, so a daemon just started does not call a reachable peer down.
func (r *Relay) Await(ctx context.Context, name host.Name) (Connection, error) {
	r.mu.Lock()
	link, ok := r.links[name]
	r.mu.Unlock()
	if !ok {
		return Connection{}, fmt.Errorf("%s %w", name, ErrUnknownHost)
	}
	select {
	case <-link.tried:
	case <-ctx.Done():
	}
	return link.connection()
}

// Caller sends one call to a peer's daemon and decodes its answer into
// result: *apiclient.Client over the link, or an in-process peer in tests.
type Caller interface {
	// CONTRACT: apiclient.Client.Call's signature; params and result are the
	// method's JSON-encoded types.
	Call(ctx context.Context, method string, params, result any) error
}

// Connection is a live link to a peer's daemon.
type Connection struct {
	Client   Caller
	Protocol api.Protocol
	Caps     []string
	// Multiplexer is the one the peer watches.
	Multiplexer  string
	Capabilities *api.Capabilities
	// Destination is the SSH route used for this subscription and new attaches.
	Destination string
	// RouteFailures names routes tried before this one in the same sweep.
	RouteFailures []string
	// Terminals is whether the peer streams its panes to this daemon.
	Terminals bool

	// remote and token open further connections beside Client.
	remote apiclient.Remote
	token  string
}

// OpenTerminal streams one of the peer's panes over a connection of its own,
// which the caller closes. A refusal comes with the peer's HTTP status.
func (c Connection) OpenTerminal(ctx context.Context, pane string) (*apiclient.TerminalConn, int, error) {
	ticket, err := apiclient.Ticket(ctx, c.remote, c.token)
	if err != nil {
		return nil, 0, err
	}
	return apiclient.DialTerminal(ctx, c.remote, ticket, "", pane)
}

// Names are the peers, by name.
func (r *Relay) Names() []host.Name {
	links := r.sorted()
	names := make([]host.Name, len(links))
	for index, link := range links {
		names[index] = link.config.Name
	}
	return names
}

// Known reports whether name is a peer.
func (r *Relay) Known(name host.Name) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, ok := r.links[name]
	return ok
}

// link keeps one peer's sessions current.
type link struct {
	config host.Config
	relay  *Relay
	stop   context.CancelFunc
	// The link's run owns these, and remembers them only after subscribing.
	lastDestination string
	peerHost        string

	mu     sync.Mutex
	state  api.HostState
	mirror *apiclient.Mirror
	// generation and the connection belong to the current subscription.
	generation string
	live       Connection
	// liveAt is when the link last synchronized, zero until it does.
	liveAt time.Time
	// tried closes when the first attempt to connect succeeds or fails.
	tried     chan struct{}
	triedOnce sync.Once
}

func (l *link) attempted() {
	if l.tried != nil {
		l.triedOnce.Do(func() { close(l.tried) })
	}
}

func (l *link) run(ctx context.Context) {
	backoff := firstBackoff
	for ctx.Err() == nil {
		err := l.connectDestinations(ctx)
		if ctx.Err() != nil {
			return
		}
		if errors.Is(err, errSelf) {
			l.relay.dropSelf(l)
			return
		}
		liveAt := l.lost(err)
		wait := backoff
		switch {
		case errors.Is(err, ErrIncompatible):
			wait = incompatibleRetry
		case !liveAt.IsZero() && time.Since(liveAt) > stableLink:
			backoff, wait = firstBackoff, firstBackoff
		default:
			backoff = min(backoff*2, lastBackoff)
		}
		// Jitter keeps peers that lost each other together from retrying in step.
		wait = wait/2 + rand.N(wait)
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// connectDestinations tries a whole route before using it for anything else.
func (l *link) connectDestinations(ctx context.Context) error {
	targets := l.config.Destinations()
	if index := slices.Index(targets, l.lastDestination); index > 0 {
		copy(targets[1:index+1], targets[:index])
		targets[0] = l.lastDestination
	}
	var errs []error
	var failures []string
	for _, target := range targets {
		route := l.config
		route.Target, route.Fallbacks = target, nil
		err := l.connect(ctx, route, failures)
		if ctx.Err() != nil || !l.liveAt.IsZero() || errors.Is(err, errSelf) {
			return err
		}
		failed := fmt.Errorf("%s: %w", target, err)
		errs = append(errs, failed)
		var mismatch *api.MismatchError
		if errors.Is(err, ErrIncompatible) || errors.As(err, &mismatch) || errors.Is(err, errFederationDisabled) {
			break
		}
		failures = append(failures, failed.Error())
	}
	return errors.Join(errs...)
}

var errFederationDisabled = errors.New("inbound federation is disabled on this host")

// connect brings one destination up and keeps the link live until it fails.
func (l *link) connect(ctx context.Context, route host.Config, failures []string) error {
	transport := l.relay.transport(route)
	step, cancel := context.WithTimeout(ctx, stepTimeout)
	reach, err := transport.Ensure(step)
	cancel()
	if err != nil {
		return fmt.Errorf("start its daemon: %w", err)
	}
	if l.peerHost != "" && reach.Host != l.peerHost {
		return fmt.Errorf("reaches %q, not the previously linked host %q", reach.Host, l.peerHost)
	}
	if host.Name(reach.Host) == l.relay.self {
		return errSelf
	}
	theirs, err := api.ParseProtocol(reach.Proto)
	if err != nil || theirs.Major != api.Current.Major {
		return fmt.Errorf("%w (%s, here %s)", ErrIncompatible, reach.Proto, api.Current)
	}
	if theirs.Before(api.Protocol{Major: 3, Minor: 19}) {
		return &api.MismatchError{Client: api.Current, Daemon: theirs, Host: reach.Host}
	}
	l.mu.Lock()
	l.state.Capabilities = reach.Capabilities
	l.mu.Unlock()
	if reach.Capabilities != nil && !reach.Capabilities.FederationAccept {
		return errFederationDisabled
	}
	if reach.Port == 0 {
		return errors.New("the peer has no network listener")
	}
	tunnelCtx, closeTunnel := context.WithCancel(ctx)
	defer closeTunnel()
	remote, tunnelDone, err := transport.Tunnel(tunnelCtx, reach.Port)
	if err != nil {
		return fmt.Errorf("tunnel: %w", err)
	}
	hello, err := waitForHello(ctx, remote, tunnelDone, reach.Host)
	if err != nil {
		return err
	}
	step, cancel = context.WithTimeout(ctx, stepTimeout)
	client, token, err := l.dial(step, remote, route, transport)
	cancel()
	if err != nil {
		return err
	}
	defer client.Close()
	l.mu.Lock()
	params := api.SubscribeParams{Own: true, Generation: l.generation}
	if l.mirror != nil {
		params.After = l.mirror.Seq()
	}
	l.mu.Unlock()
	step, cancel = context.WithTimeout(ctx, stepTimeout)
	result, subscription, err := client.Subscribe(step, params)
	cancel()
	if err != nil {
		return fmt.Errorf("subscribe: %w", err)
	}
	multiplexer := api.WatchedMultiplexer(reach.Multiplexer)
	l.peerHost, l.lastDestination = reach.Host, route.Target
	l.synchronized(Connection{
		Client: client, Protocol: theirs, Caps: reach.Caps, Multiplexer: multiplexer, Capabilities: reach.Capabilities,
		Destination: route.Target, RouteFailures: failures,
		Terminals: hello.Terminals, remote: remote, token: token,
	}, result)
	for {
		events := make(chan api.Event, 1)
		failed := make(chan error, 1)
		go func() {
			event, err := subscription.Next(ctx)
			if err != nil {
				failed <- err
				return
			}
			events <- event
		}()
		select {
		case event := <-events:
			l.apply(event)
		case err := <-failed:
			return err
		case err := <-tunnelDone:
			return fmt.Errorf("tunnel closed: %w", err)
		}
	}
}

// waitForHello waits for the tunnel to forward to a daemon that answers, and
// returns its answer.
func waitForHello(ctx context.Context, remote apiclient.Remote, tunnelDone <-chan error, hostName string) (api.Hello, error) {
	deadline := time.Now().Add(tunnelReady)
	for {
		probe, cancel := context.WithTimeout(ctx, time.Second)
		hello, err := apiclient.FetchHelloAt(probe, remote)
		cancel()
		if err == nil {
			if hello.Host != hostName {
				return api.Hello{}, fmt.Errorf("tunnel answered for %q, not %q", hello.Host, hostName)
			}
			return hello, nil
		}
		if time.Now().After(deadline) {
			return api.Hello{}, fmt.Errorf("no answer through the tunnel: %w", err)
		}
		select {
		case err := <-tunnelDone:
			return api.Hello{}, fmt.Errorf("tunnel closed: %w", err)
		case <-ctx.Done():
			return api.Hello{}, ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// dial connects as this host, and returns the token it used. It pairs first
// when the peer has not given it a token, or no longer accepts the one it
// gave. Pairing needs ssh access to the peer, which already is full control
// of it.
func (l *link) dial(ctx context.Context, remote apiclient.Remote, route host.Config, transport Transport) (*apiclient.Client, string, error) {
	tokens := l.relay.tokens
	token, err := tokens.Token(ctx, route)
	if err != nil {
		return nil, "", fmt.Errorf("read the pairing: %w", err)
	}
	if token != "" {
		client, err := apiclient.DialNetwork(ctx, remote, token)
		if !errors.Is(err, apiclient.ErrNotPaired) {
			return client, token, err
		}
	}
	code, err := transport.Code(ctx, string(l.relay.self))
	if err != nil {
		return nil, "", fmt.Errorf("pair: %w", err)
	}
	paired, err := apiclient.Pair(ctx, remote, code)
	if err != nil {
		return nil, "", fmt.Errorf("pair: %w", err)
	}
	if err := tokens.SetToken(ctx, route, paired.Token); err != nil {
		return nil, "", fmt.Errorf("keep the pairing: %w", err)
	}
	l.relay.logger.Info("relay.paired", "peer", string(l.config.Name), "pairing", paired.ID)
	client, err := apiclient.DialNetwork(ctx, remote, paired.Token)
	return client, paired.Token, err
}

// synchronized takes a subscription's result: a fresh snapshot, or the
// events missed since the last one. Either way the peer's rows are live.
func (l *link) synchronized(live Connection, result api.SubscribeResult) {
	l.mu.Lock()
	previous := api.SessionList{}
	if l.mirror != nil {
		previous = l.mirror.List()
	}
	if result.List != nil || l.mirror == nil {
		list := api.SessionList{}
		if result.List != nil {
			list = *result.List
		}
		l.mirror = apiclient.NewMirror(list, result.Seq)
	}
	for _, event := range result.Events {
		l.mirror.Apply(event)
	}
	l.generation, l.live, l.liveAt = result.Generation, live, time.Now()
	l.state = api.HostState{Name: string(l.config.Name), Freshness: api.Live, ScannedAt: l.liveAt, Capabilities: live.Capabilities, Terminals: live.Terminals}
	current := l.mirror.List()
	l.mu.Unlock()
	l.attempted()
	l.relay.logger.Info("relay.live", "peer", string(l.config.Name), "destination", live.Destination, "failed_routes", live.RouteFailures)
	events := sessionEvents(api.Diff(l.relabel(previous), l.relabel(current)))
	l.relay.publishFrom(l, append(events, l.hostEvent()))
}

func (l *link) apply(event api.Event) {
	if event.Type == api.EventAutomationChanged {
		event.Host, event.Relayed = string(l.config.Name), true
		l.relay.publishFrom(l, []api.Event{event})
		return
	}
	l.mu.Lock()
	changed := l.mirror.Apply(event)
	l.state.ScannedAt = time.Now()
	l.mu.Unlock()
	if !changed {
		return
	}
	switch event.Type {
	case api.EventSessionAdded, api.EventSessionChanged, api.EventSessionRemoved:
		session := l.local(*event.Session)
		event.Session = &session
		event.Relayed = true
		l.relay.publishFrom(l, []api.Event{event})
	case api.EventListChanged:
		// Of the peer's own list, only its agents show here.
		l.relay.publishFrom(l, []api.Event{l.hostEvent()})
	}
}

// lost marks the link down, keeping its rows as stale, and returns when it
// was last live.
func (l *link) lost(err error) time.Time {
	l.mu.Lock()
	liveAt := l.liveAt
	l.live, l.liveAt = Connection{}, time.Time{}
	l.state.Freshness, l.state.Err = api.Stale, err.Error()
	l.mu.Unlock()
	l.attempted()
	l.relay.logger.Warn("relay.lost", "peer", string(l.config.Name), "last_destination", l.lastDestination, "err", err.Error())
	l.relay.publishFrom(l, []api.Event{l.hostEvent()})
	return liveAt
}

func sessionEvents(events []api.Event) []api.Event {
	var kept []api.Event
	for _, event := range events {
		if event.Session != nil {
			event.Relayed = true
			kept = append(kept, event)
		}
	}
	return kept
}

// relabel names the peer on its own rows, which it calls local.
func (l *link) relabel(list api.SessionList) api.SessionList {
	for index := range list.All {
		list.All[index] = l.local(list.All[index])
	}
	return list
}

func printableReview(review api.LineReview) api.LineReview {
	review.Label, review.Noun = snapshot.Printable(review.Label), snapshot.Printable(review.Noun)
	review.Title, review.Base = snapshot.Printable(review.Title), snapshot.Printable(review.Base)
	review.Failing = slices.Clone(review.Failing)
	for index, name := range review.Failing {
		review.Failing[index] = snapshot.Printable(name)
	}
	if review.Stack != nil {
		stack := *review.Stack
		stack.Below.Label, stack.Above.Label = snapshot.Printable(stack.Below.Label), snapshot.Printable(stack.Above.Label)
		review.Stack = &stack
	}
	return review
}

// local is one of the peer's rows as shown here: under its name, and without
// control characters, which would reach this host's terminal.
func (l *link) local(session api.Session) api.Session {
	session.Host = string(l.config.Name)
	session.Name = snapshot.Printable(session.Name)
	session.Alert = snapshot.Printable(session.Alert)
	session.Category = snapshot.Printable(session.Category)
	session.Metadata.Project = snapshot.Printable(session.Metadata.Project)
	session.Metadata.Line = snapshot.Printable(session.Metadata.Line)
	session.Metadata.Review = printableReview(session.Metadata.Review)
	session.Metadata.Work.Base = snapshot.Printable(session.Metadata.Work.Base)
	session.Windows = slices.Clone(session.Windows)
	for index := range session.Windows {
		window := &session.Windows[index]
		window.Name = snapshot.Printable(window.Name)
		window.Layout = cleanLayout(window.Layout, 0)
		window.Panes = slices.Clone(window.Panes)
		for position := range window.Panes {
			window.Panes[position].Dir = snapshot.Printable(window.Panes[position].Dir)
			window.Panes[position].Program = snapshot.Printable(window.Panes[position].Program)
		}
	}
	session.Labels = printableLabels(session.Labels)
	// Derived here, from what this host shows, so an older peer's rows have them.
	session.Facets = facets.Session(session)
	return session
}

// maxLayoutDepth bounds the layout a peer may send: a window holds a few
// dozen panes, so a tree this deep is not one.
const maxLayoutDepth = 64

// cleanLayout is a peer's layout with its pane ids made printable, or nil
// when it nests deeper than any real window.
func cleanLayout(layout *api.Layout, depth int) *api.Layout {
	if layout == nil || depth > maxLayoutDepth {
		return nil
	}
	cleaned := *layout
	cleaned.Pane = snapshot.Printable(layout.Pane)
	cleaned.First, cleaned.Second = cleanLayout(layout.First, depth+1), cleanLayout(layout.Second, depth+1)
	return &cleaned
}

// agent is one of the peer's agents as shown here, under its name and, like
// its rows, without control characters.
func (l *link) agent(agent api.Agent) api.Agent {
	agent.Host = string(l.config.Name)
	for _, field := range []*string{&agent.ID, &agent.Kind, &agent.Session, &agent.Pane, &agent.Source, &agent.Model, &agent.Effort, &agent.Activity.LastTool, &agent.Resources.Failure} {
		*field = snapshot.Printable(*field)
	}
	agent.State = api.AgentState(snapshot.Printable(string(agent.State)))
	agent.Outcome = api.AgentOutcome(snapshot.Printable(string(agent.Outcome)))
	agent.Attention = linkedAttention(agent.Attention)
	agent.Identity = snapshot.Printable(agent.Identity)
	if agent.Initiator != nil {
		printable := api.Initiator{Kind: snapshot.Printable(agent.Initiator.Kind), ID: snapshot.Printable(agent.Initiator.ID)}
		agent.Initiator = printable.RelayedFrom(string(l.config.Name))
	}
	agent.Labels = printableLabels(agent.Labels)
	agent.Facets = facets.Agent(agent)
	return agent
}

func printableLabels(labels map[string]string) map[string]string {
	if len(labels) == 0 {
		return nil
	}
	printable := make(map[string]string, len(labels))
	for key, value := range labels {
		printable[snapshot.Printable(key)] = snapshot.Printable(value)
	}
	return printable
}

// linkedAttention is a peer's Attention as a client may be shown it. One
// whose status this build does not know is dropped, as an older peer's is
// absent, and a reason it does not know is cleared, so a client switches on
// values it has heard of. The copy keeps the peer's mirror as it was.
func linkedAttention(attention *api.Attention) *api.Attention {
	if attention == nil || !attention.Status.Known() {
		return nil
	}
	copied := *attention
	if !copied.Reason.Known() {
		copied.Reason = ""
	}
	return &copied
}

// view is the peer's rows, its link state and its agents, under its name.
func (l *link) view() ([]api.Session, api.HostState, []api.Agent) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.mirror == nil {
		return nil, l.state, nil
	}
	list := l.relabel(l.mirror.List())
	freshness := l.state.Freshness
	for index := range list.All {
		list.All[index].Freshness = freshness
		list.All[index].ScannedAt = l.state.ScannedAt
	}
	linked := make([]api.Agent, len(list.Agents))
	for index, agent := range list.Agents {
		linked[index] = l.agent(agent)
	}
	return list.All, l.state, linked
}

// hostEvent reports the link's state and the peer's agents.
func (l *link) hostEvent() api.Event {
	_, state, linked := l.view()
	return api.Event{Type: api.EventHostChanged, Relayed: true, List: &api.SessionList{HostStates: []api.HostState{state}, Agents: linked}}
}

// goneEvent reports a peer dropped from the hosts list: its rows, state and
// agents go.
func (l *link) goneEvent() api.Event {
	state := api.HostState{Name: string(l.config.Name)}
	return api.Event{Type: api.EventHostRemoved, Relayed: true, List: &api.SessionList{HostStates: []api.HostState{state}}}
}

func (l *link) connection() (Connection, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.live.Client == nil {
		reason := l.state.Err
		if reason == "" {
			reason = "connecting"
		}
		return Connection{}, fmt.Errorf("%s %w: %s", l.config.Name, ErrUnreachable, reason)
	}
	return l.live, nil
}
