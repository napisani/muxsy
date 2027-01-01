// Package daemon serves one host's multiplexer to muxsy clients: plain HTTP
// for hello, and JSON-RPC 2.0 over a WebSocket, on a per-user unix socket.
package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/napisani/muxsy/internal/vcs"
	"github.com/napisani/muxsy/internal/worktrees"

	"github.com/coder/websocket"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/delivery"
	"github.com/napisani/muxsy/internal/audit"
	"github.com/napisani/muxsy/internal/auth"
	"github.com/napisani/muxsy/internal/automations"
	"github.com/napisani/muxsy/internal/automations/program"
	"github.com/napisani/muxsy/internal/command"
	"github.com/napisani/muxsy/internal/comparison"
	"github.com/napisani/muxsy/internal/conversation"
	"github.com/napisani/muxsy/internal/enrich"
	"github.com/napisani/muxsy/internal/hook"
	"github.com/napisani/muxsy/internal/host"
	"github.com/napisani/muxsy/internal/lifecycle"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/plugins"
	"github.com/napisani/muxsy/internal/relay"
	"github.com/napisani/muxsy/internal/restore"
	"github.com/napisani/muxsy/internal/snapshot"
	"github.com/napisani/muxsy/internal/spawn"
	"github.com/napisani/muxsy/internal/store"
)

// ErrRunning reports that another daemon holds the lock.
var ErrRunning = errors.New("a muxsy daemon is already running")

// callTimeout bounds one method call's work against the multiplexer.
const callTimeout = 10 * time.Second

// DrainGrace bounds how long a stopping daemon waits for calls in flight,
// such as a removal in its hooks; launchd kills a job 20 s after SIGTERM.
const DrainGrace = 15 * time.Second

// Snapshots builds the host's Session Snapshot. *snapshot.Loader is one.
type Snapshots interface {
	Load() (snapshot.Snapshot, error)
}

// Lifecycle creates and removes Sessions around the user's hooks.
// *lifecycle.Manager is one.
type Lifecycle interface {
	Create(ctx context.Context, request lifecycle.CreateRequest) (lifecycle.Created, error)
	Remove(target snapshot.Session, candidates []snapshot.Session, client mux.ClientID) lifecycle.Removed
	DismissLast(target snapshot.Session, candidates []snapshot.Session, closePane func(context.Context) error) ([]string, error)
	// HoldKills runs change while no removal is between its final block
	// check and its kill.
	HoldKills(change func() error) error
}

// Deps is what a Server serves from.
type Deps struct {
	Backend   mux.Backend
	Snapshots Snapshots
	Lifecycle Lifecycle
	// Sessions holds the short ids and settings Snapshots attaches to rows.
	Sessions *Sessions
	// Self is this host's name, accepted in addresses beside "local".
	Self host.Name
	// Problem is a problem every list reports, such as an init.lua that
	// failed to load, or empty.
	Problem          func() string
	CapabilityChecks func() []api.Check
	Capabilities     *api.Capabilities
	// PollInterval is how often to look for changes no hook reports; nil is
	// DefaultPollInterval.
	PollInterval func() time.Duration
	// NotifyCommand is what the multiplexer runs on each change to tell the
	// daemon listening on socket; nil installs no hooks.
	NotifyCommand func(socket string) []string
	// Agents tracks the coding agents in panes, saved to AgentStore; nil
	// tracks none.
	Agents *agents.Tracker
	// The repositories the daemon keeps its other state in; one that is nil
	// keeps nothing. Sessions' own are in Sessions, pairings' in Pairings,
	// and the layouts' in Layouts.
	AgentStore      store.Agents
	AgentEntries    store.AgentEntries
	AutomationStore store.Automations
	UIStore         store.UISettings
	// Pinned keeps the widgets pinned to this host's Home; nil keeps none.
	Pinned         store.PinnedWidgets
	UIConfig       hook.Settings
	ConfigStatus   func() (api.ConfigStatus, error)
	ValidateConfig func() error
	ReloadConfig   func() error
	ConfigTypes    func() string
	MeshStatus     func(context.Context, api.MeshStatusParams) (api.MeshStatus, error)
	WaitStore      store.Waits
	// Listen is the network listener's address, such as 127.0.0.1:0; empty
	// serves only the unix socket. Pairings decides who may use it.
	Listen   string
	Pairings *auth.Pairings
	// Relay links this daemon to the other hosts', or is nil.
	Relay *relay.Relay
	// Windows open this host's clients onto other hosts' sessions, and
	// Viewers are other hosts' windows onto this host's; either may be nil.
	Windows *Windows
	Viewers *Viewers
	// CheckoutState reads the source-control state of a Session's first
	// pane, and Enrichers are the lookups over a Session's host; nil
	// Enrichers look nothing up.
	CheckoutState func(id string) (vcs.State, bool, error)
	// Standing compares the work in that checkout with what others have.
	Standing  func(ctx context.Context, id, base, published string) (vcs.Standing, error)
	Enrichers []enrich.Enricher
	Reviews   comparison.Source
	Files     vcs.FileSource
	Publisher comparison.Publisher
	// Deliverer types messages into agents; Audit records what agents did.
	// Either may be nil.
	Deliverer *delivery.Deliverer
	Audit     audit.Log
	// Spawner starts agents on this host; nil starts none.
	Spawner *spawn.Spawner
	// Layouts keeps the layouts saved for a restore, and RestorePrograms is
	// init.lua's restore.programs; AgentPrograms are the agents a restore can
	// resume. Without Layouts the daemon saves and restores nothing.
	Layouts         restore.Snapshots
	RestorePrograms func() map[string]restore.Program
	AgentPrograms   agents.Programs
	// Worktrees makes and removes this host's worktrees; nil makes none.
	Worktrees *worktrees.Manager
	// Hooks runs init.lua's hooks on agents' moments; nil runs none.
	Hooks hook.Runner
	// AutomationConfig is init.lua's automations, every host's; nil has
	// none. The ones the Store keeps run either way.
	AutomationConfig func() []automations.Automation
	// AutomationFunctions calls the automation programs init.lua defines,
	// and Commands runs the commands any program runs; either may be nil.
	AutomationFunctions program.Config
	Commands            command.Runner
	Logger              *slog.Logger
	Version             string
	// OnDemand is a daemon a client started, rather than a login service or
	// a person; AgentSetup is where host.check reads agents' config files.
	OnDemand   bool
	AgentSetup agents.SetupEnv
	// RelayProblem is why hosts init.lua lists are not linked, or empty.
	RelayProblem func() string
	// Web serves the configured browser builds; nil serves none.
	Web           http.Handler
	WebApps       []api.WebApp
	ManagePlugins func(api.PluginParams) (api.PluginStatus, error)
	// PluginSource is the trusted directory plugins are built from; empty has none.
	PluginSource string
	PluginValues store.PluginValues
	WidgetSource string
	// Multiplexer is the one init.lua names now, which the daemon watches
	// only once it restarts; nil checks nothing.
	Multiplexer func() string
}

// Server answers clients from one multiplexer.
type Server struct {
	deps Deps
	// Inputs and restarts affecting one pane must not overlap.
	inputs  paneLocks
	reports paneLocks
	// unread are the panes whose last read for blocked detection failed.
	unreadMu sync.Mutex
	unread   map[mux.PaneID]struct{}
	// peers is deps.Relay, nil when there is none.
	peers     peers
	hello     api.Hello
	hub       *hub
	refresher *refresher
	// socket is where Run listens, for the multiplexer's hooks to call.
	socket      string
	hooks       hooks
	connections connections
	terminals   terminalCount
	feedback    feedbackInbox
	continuity  *continuity
	intent      feedbackInbox

	widgets       widgetStore
	frames        frameSet
	pluginErrors  pluginReports
	plugins       *plugins.Manager
	watchPlugins  func(context.Context)
	pluginActs    actLimiter
	pinnedMu      sync.Mutex
	pinnedErrors  map[api.WidgetRef][]string
	reviews       reviewCache
	replies       replyCache
	conversations *conversation.Reader
	moments       moments
	watcher       *snapshot.Watcher
	// work and lookups are the sessions whose checkouts and reviews are due.
	work, lookups *sessionQueue
	// layouts saves the host's layout; nil when Deps.Layouts is. restoring
	// holds one restore at a time.
	layouts            *restore.Saver
	layoutCapture      sync.Mutex
	restoring          sync.Mutex
	refreshingMetadata sync.Mutex
	fileSearches       searchRegistry
	filePagesOnce      sync.Once
	filePages          chan struct{}
	automations        *automationRunner
	// automationsErr is why they could not be resumed, which Serve returns.
	automationsErr error
	// methods is routes, for calls the daemon makes of itself.
	methods map[string]route

	mu       sync.Mutex
	draining bool
	inflight sync.WaitGroup
}

// track counts a call in flight, or refuses it once the Server is draining.
func (s *Server) track() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.draining {
		return false
	}
	s.inflight.Add(1)
	return true
}

// drain refuses new calls and waits up to grace for those in flight.
func (s *Server) drain(grace time.Duration) {
	s.mu.Lock()
	s.draining = true
	s.mu.Unlock()
	s.frames.close()
	drained := make(chan struct{})
	go func() {
		s.inflight.Wait()
		close(drained)
	}()
	select {
	case <-drained:
	case <-time.After(grace):
		s.deps.Logger.Warn("daemon.calls_abandoned", "grace", grace.String())
	}
}

func New(deps Deps) *Server {
	s := &Server{deps: deps, hub: newHub(), moments: newMoments(), work: newSessionQueue(), lookups: newSessionQueue(), unread: make(map[mux.PaneID]struct{}), hello: api.Hello{
		Protocol:     api.Current,
		Caps:         api.Methods,
		Version:      deps.Version,
		PID:          os.Getpid(),
		Host:         string(deps.Self),
		Capabilities: deps.Capabilities,
		WebApps:      deps.WebApps,
	}}
	if deps.Backend != nil {
		s.hello.Multiplexer = deps.Backend.Instance().Multiplexer()
		_, err := mux.TerminalsOf(deps.Backend)
		s.hello.Terminals = err == nil && (deps.Capabilities == nil || deps.Capabilities.Web || deps.Capabilities.FederationAccept)
	}
	interval := deps.PollInterval
	if interval == nil {
		interval = func() time.Duration { return DefaultPollInterval }
	}
	// A nil *relay.Relay in the interface would not compare equal to nil.
	if deps.Relay != nil {
		s.peers = deps.Relay
	}
	s.methods = routes
	s.conversations = s.newConversations()
	s.watcher = snapshot.NewWatcher(deps.Snapshots, time.Now)
	s.continuity = s.newContinuity()
	if deps.Layouts != nil {
		s.layouts = restore.NewSaver(deps.Layouts, layoutSettle)
	}
	s.automations = s.newAutomations()
	s.refresher = &refresher{trigger: make(chan struct{}, 1), interval: interval, refresh: s.refresh, poll: s.keepHooks}
	if deps.Deliverer != nil {
		deps.Deliverer.LookAgain(s.Refresh)
		deps.Deliverer.Starting(s.awaitedSetup)
	}
	if deps.Worktrees != nil {
		deps.Worktrees.SetSessions(s.WorktreeSessions())
	}
	return s
}

// Refresh asks for the published SessionList to be brought up to date soon.
func (s *Server) Refresh() { s.refresher.Trigger() }

func (s *Server) refresh() {
	if s.publishList() {
		s.settleList()
	}
}

// publishList reads the host and publishes its SessionList, and reports
// whether it could.
func (s *Server) publishList() bool {
	seen, err := s.watcher.Look()
	if err == nil && s.deps.Sessions != nil {
		ctx, cancel := storeContext()
		defer cancel()
		err = s.deps.Sessions.ForgetLeft(ctx, seen)
	}
	if err != nil {
		s.deps.Logger.Warn("daemon.refresh", "err", err.Error())
		return false
	}
	if s.deps.Agents != nil && s.deps.Agents.Reconcile(s.agentChecks(seen)) {
		// First, so that the list says which prompts a gone agent never got.
		s.wakeDeliveries()
	}
	s.widgets.prune(seen)
	list := s.listOf(seen.Snapshot())
	s.hub.mu.Lock()
	previous := s.hub.current
	s.hub.mu.Unlock()
	s.hub.publish(list, api.Diff(previous, list))
	s.noteMoments(seen)
	// Either the program or its turn can finish first, even before delivery confirms Enter.
	if s.automations != nil && s.deps.Deliverer != nil {
		if err := s.automations.engine.RecordTurns(s.deps.Deliverer.AutomationTurns()); err != nil {
			s.deps.Logger.Warn("automation.work", "err", err.Error())
		}
	}
	return true
}

// settleList does what follows a published list and no client waits for.
func (s *Server) settleList() {
	s.keepLayout()
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	if s.deps.Viewers != nil {
		s.deps.Viewers.Reconcile(ctx)
	}
	if s.deps.Windows != nil {
		if err := s.deps.Windows.Prune(ctx, s.relayed); err != nil {
			s.deps.Logger.Warn("daemon.windows", "err", err.Error())
		}
	}
}

// Run serves on paths' socket until ctx ends. It returns ErrRunning at once
// when another daemon holds the lock. build makes the Server once the lock is
// held, so it may open state no other daemon may hold.
func Run(ctx context.Context, paths apiclient.Paths, build func() (*Server, error)) error {
	if err := paths.Prepare(); err != nil {
		return err
	}
	lock, err := apiclient.TryLock(paths.DaemonLock())
	if errors.Is(err, apiclient.ErrLocked) {
		return ErrRunning
	}
	if err != nil {
		return err
	}
	defer lock.Close()
	server, err := build()
	if err != nil {
		return err
	}
	// Holding the lock makes any socket left here a dead daemon's.
	if err := os.Remove(paths.Socket()); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove stale socket: %w", err)
	}
	listener, err := net.Listen("unix", paths.Socket())
	if err != nil {
		return err
	}
	defer os.Remove(paths.Socket())
	if err := os.Chmod(paths.Socket(), 0o600); err != nil {
		_ = listener.Close()
		return err
	}
	var network net.Listener
	if server.deps.Listen != "" && server.deps.Pairings != nil {
		bound, err := net.Listen("tcp", server.deps.Listen)
		if err != nil {
			_ = listener.Close()
			return fmt.Errorf("listen on %s: %w", server.deps.Listen, err)
		}
		network = trustedListener{Listener: bound, logger: server.deps.Logger}
		server.mu.Lock()
		// SAFETY: a "tcp" listener's address is always a *net.TCPAddr.
		server.hello.Port = bound.Addr().(*net.TCPAddr).Port
		server.hello.Listen = bound.Addr().String()
		server.mu.Unlock()
		server.deps.Logger.Info("daemon.listening", "address", bound.Addr().String())
	}
	server.deps.Logger.Info("daemon.listening", "socket", paths.Socket(), "pid", os.Getpid(), "protocol", api.Current.String())
	server.socket = paths.Socket()
	defer func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		server.removeHooks(cleanup)
	}()
	return server.Serve(ctx, listener, network)
}

// hooks are the change hooks installed in one run of the multiplexer server.
type hooks struct {
	mu     sync.Mutex
	boot   string
	remove func(context.Context) error
}

// keepHooks installs the change hooks in the running server unless they are
// there: hooks die with their server, and the daemon may start before any
// server does. Without hooks the poll alone keeps the list current.
func (s *Server) keepHooks(ctx context.Context) {
	if s.deps.NotifyCommand == nil || s.socket == "" {
		return
	}
	events, err := mux.EventsOf(s.deps.Backend)
	if err != nil {
		return
	}
	booted, err := mux.BootIDOf(s.deps.Backend)
	if err != nil {
		return
	}
	boot, err := booted.BootID(ctx)
	s.hooks.mu.Lock()
	defer s.hooks.mu.Unlock()
	if err == nil {
		if err := s.widgets.restore(widgetCacheDir(s.socket), boot); err != nil {
			s.deps.Logger.Warn("daemon.widgets", "err", err.Error())
		}
	}
	if err != nil || boot == s.hooks.boot {
		return
	}
	// A notice the multiplexer does not end with its server, such as a
	// stream the daemon follows, would otherwise run beside the new one.
	if s.hooks.remove != nil {
		if err := s.hooks.remove(ctx); err != nil {
			s.deps.Logger.Warn("daemon.hooks", "err", err.Error())
		}
	}
	s.hooks.boot, s.hooks.remove = "", nil
	if boot == "" {
		return
	}
	remove, err := events.Notify(ctx, mux.Change{Command: s.deps.NotifyCommand(s.socket), Func: s.Refresh})
	if err != nil {
		s.deps.Logger.Warn("daemon.hooks", "err", err.Error())
		return
	}
	s.hooks.boot, s.hooks.remove = boot, remove
	s.deps.Logger.Info("daemon.hooks", "server", boot)
}

func (s *Server) removeHooks(ctx context.Context) {
	s.hooks.mu.Lock()
	defer s.hooks.mu.Unlock()
	if s.hooks.remove == nil {
		return
	}
	if err := s.hooks.remove(ctx); err != nil {
		s.deps.Logger.Warn("daemon.hooks", "err", err.Error())
	}
	s.hooks.boot, s.hooks.remove = "", nil
}

// Serve answers on the unix listener, and on network unless it is nil, until
// ctx ends.
func (s *Server) Serve(ctx context.Context, unix, network net.Listener) error {
	if s.automationsErr != nil {
		return s.automationsErr
	}
	// The workers write to the store, which the caller may close once Serve
	// returns, so they all end first, whether ctx or a listener ended Serve.
	ctx, stop := context.WithCancel(ctx)
	var workers sync.WaitGroup
	defer workers.Wait()
	defer stop()
	newServer := func(handler http.Handler) *http.Server {
		return &http.Server{
			Handler:           handler,
			ReadHeaderTimeout: 5 * time.Second,
			// Requests, and the WebSockets they upgrade to, end with ctx.
			BaseContext: func(net.Listener) context.Context { return ctx },
		}
	}
	local := newServer(s.Handler())
	local.ConnContext = withPeer
	servers := []*http.Server{local}
	listeners := []net.Listener{unix}
	if network != nil {
		servers = append(servers, newServer(s.networkHandler()))
		listeners = append(listeners, network)
	}
	if s.plugins != nil {
		defer s.plugins.Close()
		workers.Go(func() { s.watchPlugins(ctx) })
	}
	s.keepHooks(ctx)
	published := s.publishList()
	workers.Go(func() {
		// Saving the layout starts several processes, which on a busy machine
		// outlast a client waiting for the daemon to answer.
		if published {
			s.settleList()
		}
		s.refresher.run(ctx)
	})
	if s.deps.Worktrees != nil {
		s.deps.Worktrees.Reconcile(ctx)
	}
	s.startAutomations(ctx, &workers)
	if s.deps.Agents != nil {
		workers.Go(func() { s.saveAgents(ctx) })
		workers.Go(func() { s.runMoments(ctx) })
	}
	if s.deps.Standing != nil {
		workers.Go(func() { s.work.run(ctx, s.workReader()) })
		workers.Go(func() { s.lookups.run(ctx, s.lookUpAfterTurn) })
	}
	if s.deps.Deliverer != nil && s.canSend() {
		workers.Go(func() { s.deps.Deliverer.Run(ctx) })
		defer s.deps.Deliverer.Close()
	}
	served := make(chan error, len(servers))
	for index, server := range servers {
		go func() { served <- server.Serve(listeners[index]) }()
	}
	var err error
	select {
	case err = <-served:
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	for _, server := range servers {
		_ = server.Shutdown(shutdown)
	}
	s.drain(DrainGrace)
	stop()
	workers.Wait()
	s.waitForAutomationRuns()
	flush, cancel := storeContext()
	s.flushAgents(flush)
	cancel()
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

func (s *Server) Handler() *http.ServeMux {
	routes := http.NewServeMux()
	routes.HandleFunc("GET "+api.HelloPath, s.serveHello)
	routes.HandleFunc("GET "+api.RPCPath, s.serveRPC)
	routes.HandleFunc("GET "+api.MCPPath, s.serveMCP)
	routes.HandleFunc("POST "+api.AgentPath, s.serveAgentEvents)
	routes.HandleFunc("POST "+api.NotifyPath, func(w http.ResponseWriter, _ *http.Request) {
		s.Refresh()
		w.WriteHeader(http.StatusNoContent)
	})
	return routes
}

// compatible refuses a caller on another major protocol with 426. hello also
// answers callers that name no protocol, so any version can find the daemon.
func (s *Server) compatible(w http.ResponseWriter, r *http.Request, required bool) bool {
	w.Header().Set(api.ProtocolHeader, api.Current.String())
	w.Header().Set(api.HostHeader, string(s.deps.Self))
	header := r.Header.Get(api.ProtocolHeader)
	if header == "" {
		// A browser cannot set a header on a WebSocket upgrade.
		header = r.URL.Query().Get(api.ProtocolQuery)
	}
	if header == "" && !required {
		return true
	}
	theirs, err := api.ParseProtocol(header)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return false
	}
	if theirs.Major != api.Current.Major {
		mismatch := &api.MismatchError{Client: theirs, Daemon: api.Current, Host: string(s.deps.Self)}
		s.deps.Logger.Warn("daemon.protocol_mismatch", "client", theirs.String())
		http.Error(w, mismatch.Error(), http.StatusUpgradeRequired)
		return false
	}
	return true
}

// Both the private WebSocket and the encrypted network transport carry whole messages.
type messageConn interface {
	Read(context.Context) (websocket.MessageType, []byte, error)
	Write(context.Context, websocket.MessageType, []byte) error
	Close(websocket.StatusCode, string) error
	SetReadLimit(int64)
}

func (s *Server) serveRPC(w http.ResponseWriter, r *http.Request) {
	if !s.compatible(w, r, true) {
		return
	}
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		s.deps.Logger.Warn("daemon.accept", "err", err.Error())
		return
	}
	defer conn.CloseNow()
	s.runRPC(r.Context(), conn)
}

func (s *Server) runRPC(ctx context.Context, conn messageConn) {
	conn.SetReadLimit(api.MaxMessageBytes)
	for {
		kind, data, err := conn.Read(ctx)
		if err != nil || kind != websocket.MessageText {
			return
		}
		// Each call runs on its own, so a removal waiting on its hooks does
		// not hold up a switch; a reply to a closed connection is dropped.
		if !s.track() {
			return
		}
		go func() {
			defer s.inflight.Done()
			response, reply, then := s.dispatch(ctx, conn, data)
			written := false
			if then != nil {
				defer func() { then(written) }()
			}
			if !reply {
				return
			}
			payload, err := json.Marshal(response)
			if err != nil {
				s.deps.Logger.Error("daemon.encode", "err", err.Error())
				return
			}
			written = conn.Write(ctx, websocket.MessageText, payload) == nil
		}()
	}
}

// dispatch answers one message; reply is false for a notification. then, when
// set, runs after the reply, told whether it was written: a subscription's
// events must not overtake its result.
func (s *Server) dispatch(ctx context.Context, conn messageConn, data []byte) (response api.Response, reply bool, then func(written bool)) {
	response.JSONRPC = "2.0"
	if trimmed := bytes.TrimSpace(data); len(trimmed) > 0 && trimmed[0] == '[' {
		response.Error = &api.Error{Code: api.CodeInvalidRequest, Message: "batch requests are not supported"}
		return response, true, nil
	}
	var request api.Request
	if err := json.Unmarshal(data, &request); err != nil {
		response.Error = &api.Error{Code: api.CodeParse, Message: err.Error()}
		return response, true, nil
	}
	response.ID = request.ID
	if request.JSONRPC != "2.0" || request.Method == "" {
		response.Error = &api.Error{Code: api.CodeInvalidRequest, Message: "not a JSON-RPC 2.0 request"}
		return response, true, nil
	}
	started := time.Now()
	method, known := routes[request.Method]
	timeout := method.timeout
	if timeout == 0 {
		timeout = callTimeout
	}
	callCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var result any
	var err error
	switch {
	case !permitsNetworkMethod(ctx, request.Method):
		err = &api.Error{Code: api.CodeForbidden, Message: "this operation is for a daemon peer"}
	case !s.permitsMCP(ctx, request.Method):
		err = &api.Error{Code: api.CodeForbidden, Message: "this operation is not permitted by the host's MCP tool policy"}
	case request.Method == api.MethodSubscribe && request.ID != nil:
		result, then, err = s.subscribe(ctx, conn, request.Params)
	case request.Method == api.MethodPairRevoke && s.deps.Pairings != nil:
		method.audited = true
		result, then, err = s.revokePairing(ctx, request.Params)
	case known:
		result, err = method.call(s, callCtx, request.Params)
	default:
		err = &api.Error{Code: api.CodeMethodNotFound, Message: "unknown method " + request.Method}
	}
	if method.audited {
		s.audit(ctx, request.Method, method, request.Params, result, err)
	}
	if err != nil {
		s.deps.Logger.Warn("rpc", "method", request.Method, "ms", time.Since(started).Milliseconds(), "err", err.Error())
	} else if method.changes {
		s.Refresh()
	}
	if request.ID == nil {
		return response, false, then
	}
	if err != nil {
		response.Error = wireError(err)
		return response, true, nil
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		response.Error = &api.Error{Code: api.CodeInternal, Message: err.Error()}
		return response, true, nil
	}
	response.Result = encoded
	return response, true, then
}

// subscribe returns where the subscriber is synchronized, and the pump that
// then sends it each later event until the connection ends. A subscriber
// dropped for falling behind loses its connection, and resumes.
func (s *Server) subscribe(ctx context.Context, conn messageConn, params json.RawMessage) (api.SubscribeResult, func(bool), error) {
	var subscribeParams api.SubscribeParams
	if len(params) > 0 {
		if err := json.Unmarshal(params, &subscribeParams); err != nil {
			return api.SubscribeResult{}, nil, &api.Error{Code: api.CodeInvalidParams, Message: err.Error()}
		}
	}
	result, events := s.hub.subscribe(subscribeParams.After, subscribeParams.Generation)
	// Another host's daemon gets this host's own sessions: relaying is one hop.
	if subscribeParams.Own {
		result.Events = slices.DeleteFunc(result.Events, func(event api.Event) bool { return event.Relayed })
	} else if result.List != nil && s.peers != nil {
		merged := s.peers.Merge(*result.List)
		result.List = &merged
	}
	pump := func(written bool) {
		defer s.hub.unsubscribe(events)
		if !written {
			return
		}
		for {
			select {
			case <-ctx.Done():
				return
			case event, ok := <-events:
				if !ok {
					_ = conn.Close(websocket.StatusTryAgainLater, "fell behind the daemon's events")
					return
				}
				if event.Seq <= result.Seq || (subscribeParams.Own && event.Relayed) {
					continue
				}
				payload, err := json.Marshal(api.Notification{JSONRPC: "2.0", Method: api.MethodEvent, Params: event})
				if err != nil || conn.Write(ctx, websocket.MessageText, payload) != nil {
					return
				}
			}
		}
	}
	return result, pump, nil
}

func decodeParams[T any](params json.RawMessage, into *T) error {
	if len(params) == 0 {
		return &api.Error{Code: api.CodeInvalidParams, Message: "params are required"}
	}
	if err := json.Unmarshal(params, into); err != nil {
		return &api.Error{Code: api.CodeInvalidParams, Message: err.Error()}
	}
	return nil
}

// listSessions is every host's sessions: this one's and the relayed.
func (s *Server) listSessions() (api.SessionList, error) {
	list, err := s.ownSessions()
	if err != nil || s.peers == nil {
		return list, err
	}
	return s.peers.Merge(list), nil
}

// ownSessions is this host's sessions and agents only.
func (s *Server) ownSessions() (api.SessionList, error) {
	current, err := s.deps.Snapshots.Load()
	return s.listOf(current), err
}

// listOf is current as clients see it, with this host's agents.
func (s *Server) listOf(current snapshot.Snapshot) api.SessionList {
	list := wireList(current)
	list.Capabilities = s.feedbackCapabilities(s.feedbackEnabled())
	if problem := s.deps.Problem(); problem != "" {
		list.Warnings = []string{problem}
	}
	if s.deps.Agents != nil {
		list.Agents = s.wireAgents(s.deps.Agents.Agents(), time.Now())
		s.wireFailures(list.All)
	}
	return list
}

// client finds the client a call acts for: the one it names, else the one
// showing its pane or session, the most recently used when several do.
func (s *Server) client(ctx context.Context, switcher mux.ClientSwitcher, caller api.Caller) (mux.ClientID, error) {
	if ours := s.deps.Backend.Instance().Multiplexer(); caller.Multiplexer != "" && caller.Multiplexer != ours {
		return "", &api.Error{Code: api.CodeUnsupported, Message: fmt.Sprintf(
			"the caller runs in %s, and this host's daemon watches %s; set multiplexer in init.lua and restart the daemon", caller.Multiplexer, ours)}
	}
	switch {
	case caller.Client != "":
		return mux.ClientID(caller.Client), nil
	case caller.Pane != "":
		return switcher.PaneClient(ctx, mux.PaneID(caller.Pane))
	case caller.Session != "":
		clients, err := switcher.Clients(ctx)
		if err != nil {
			return "", err
		}
		var found mux.Client
		for _, client := range clients {
			if client.Session == mux.SessionID(caller.Session) && (found.ID == "" || client.Activity > found.Activity) {
				found = client
			}
		}
		if found.ID == "" {
			return "", fmt.Errorf("session %s: %w", caller.Session, mux.ErrNoClient)
		}
		return found.ID, nil
	}
	return "", &api.Error{Code: api.CodeInvalidParams, Message: "a client, pane or session is required"}
}

func (s *Server) switchSession(ctx context.Context, params api.SessionSwitchParams) error {
	if s.relayed(host.Name(params.Host)) {
		return s.switchRemote(ctx, params)
	}
	// Session ids are per server: another host's would name a session here.
	if params.Host != "" && params.Host != api.LocalHost && params.Host != string(s.deps.Self) {
		return &api.Error{Code: api.CodeUnknownHost, Message: fmt.Sprintf("%s is not in the hosts list", params.Host)}
	}
	if params.Session == "" {
		return &api.Error{Code: api.CodeInvalidParams, Message: "a session is required"}
	}
	switcher, err := mux.SwitcherOf(s.deps.Backend)
	if err != nil {
		return err
	}
	client, err := s.client(ctx, switcher, params.Caller)
	if err != nil {
		return err
	}
	if err := s.selectWindow(ctx, params.Session, params.Window); err != nil {
		return err
	}
	if err := switcher.SwitchClient(ctx, client, mux.SessionID(params.Session)); err != nil {
		return err
	}
	// The switch happened; an alert left set is only cosmetic.
	if err := s.deps.Sessions.clearAlert(ctx, mux.SessionID(params.Session)); err != nil {
		s.deps.Logger.Warn("daemon.clear_alert", "session", string(params.Session), "err", err.Error())
	}
	if s.callerOf(ctx, nil).person() {
		s.seenOnSwitch(params.Session, params.Window)
	}
	return nil
}

// selectWindow makes window, when one is named, the one this host's
// session shows, once it is found to be the session's.
func (s *Server) selectWindow(ctx context.Context, session, window string) error {
	if window == "" {
		return nil
	}
	owned, err := s.own(session, "")
	if err != nil {
		return err
	}
	if err := checkWindow(owned, window); err != nil {
		return err
	}
	switcher, err := mux.SwitcherOf(s.deps.Backend)
	if err != nil {
		return err
	}
	return switcher.SelectWindow(ctx, mux.WindowID(window))
}

// checkSetting refuses a setting the daemon does not keep before the call
// goes anywhere.
func checkSetting(_ *Server, _ context.Context, params *api.SessionSetParams) error {
	switch Setting(params.Setting) {
	case SettingCategory, SettingAlert, SettingRemoveBlocked, api.SettingLabel:
		return nil
	}
	return &api.Error{Code: api.CodeInvalidParams, Message: fmt.Sprintf("unknown setting %q; use category, alert, remove-blocked or label", params.Setting)}
}

func (s *Server) setSession(ctx context.Context, params api.SessionSetParams) error {
	current, err := s.deps.Snapshots.Load()
	if err != nil {
		return err
	}
	session, err := s.deps.Sessions.Resolve(params.Session, current, s.deps.Self)
	if err != nil {
		return invalidParams(err)
	}
	if params.Setting == api.SettingCategory && strings.EqualFold(params.Value, api.UncategorizedLabel(current.Categories)) {
		return &api.Error{Code: api.CodeInvalidParams, Message: "the missing-category tab is not a destination; choose a configured category or clear the assignment"}
	}
	if params.Setting == api.SettingLabel {
		return s.deps.Sessions.SetLabel(ctx, session.ShortID, params.Value)
	}
	set := func() error { return s.deps.Sessions.Set(ctx, session.ShortID, Setting(params.Setting), params.Value) }
	if Setting(params.Setting) == SettingRemoveBlocked && s.deps.Lifecycle != nil {
		return s.deps.Lifecycle.HoldKills(set)
	}
	return set()
}

// listAfterRemoval answers a removal with every host's rows, as the caller
// lists them, not only the owner's. When they cannot be read, the owner's
// list the answer carries stands in.
func (s *Server) listAfterRemoval(_ context.Context, _ api.SessionRemoveParams, removed *api.Removed) {
	if !removed.Refreshed {
		return
	}
	if current, err := s.listSessions(); err == nil {
		removed.Current = current
	}
}

// removeSession hands the caller's client to the most recent listed Session
// when it shows the target. The caller's row is a copy that a rename or a
// multiplexer restart can outdate, so only a listed Session still under the
// caller's name is removed; one no longer listed is already gone.
func (s *Server) removeSession(ctx context.Context, params api.SessionRemoveParams) (api.Removed, error) {
	// A removal another host forwards names no client here to move, and a
	// caller no client shows has none to move either.
	client := mux.NoClient
	if params.Caller != (api.Caller{}) {
		switcher, err := mux.SwitcherOf(s.deps.Backend)
		if err != nil {
			return api.Removed{}, err
		}
		client, err = s.client(ctx, switcher, params.Caller)
		if errors.Is(err, mux.ErrNoClient) {
			client = mux.NoClient
		} else if err != nil {
			return api.Removed{}, err
		}
	}
	current, err := s.deps.Snapshots.Load()
	if err != nil {
		return api.Removed{}, err
	}
	target := snapshot.Session{Host: host.Local, ID: params.Session.ID, Name: params.Name}
	for _, session := range current.All {
		if session.Ref() != target.Ref() {
			continue
		}
		if session.Name != target.Name {
			failure := fmt.Sprintf("%s is now named %q; refresh first", target.Ref(), session.Name)
			return api.Removed{Ref: wireRef(target.Ref()), Current: wireList(current), Refreshed: true, Failure: failure}, nil
		}
		boot := s.layoutBoot(ctx)
		result := s.deps.Lifecycle.Remove(target, current.Visible, client)
		if boot != "" && result.Failure == "" {
			s.saveLayout(boot, len(current.All) == 1 && len(result.Current.All) == 0)
		}
		removed := wireRemoved(result)
		if params.Caller.Session == target.ID && client != mux.NoClient {
			removed.Client = string(client)
		}
		return removed, nil
	}
	return api.Removed{Ref: wireRef(target.Ref()), Current: wireList(current), Refreshed: true}, nil
}
