package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"slices"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/delivery"
	"github.com/napisani/muxsy/internal/agents/kinds"
	"github.com/napisani/muxsy/internal/auth"
	"github.com/napisani/muxsy/internal/automations"
	"github.com/napisani/muxsy/internal/category"
	"github.com/napisani/muxsy/internal/command"
	"github.com/napisani/muxsy/internal/config"
	"github.com/napisani/muxsy/internal/daemon"
	"github.com/napisani/muxsy/internal/enrich"
	"github.com/napisani/muxsy/internal/enrich/project"
	"github.com/napisani/muxsy/internal/enrich/review"
	"github.com/napisani/muxsy/internal/forge"
	"github.com/napisani/muxsy/internal/forge/github"
	"github.com/napisani/muxsy/internal/hook"
	"github.com/napisani/muxsy/internal/host"
	"github.com/napisani/muxsy/internal/lifecycle"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/plugins"
	"github.com/napisani/muxsy/internal/plugins/luaplugin"
	"github.com/napisani/muxsy/internal/relay"
	"github.com/napisani/muxsy/internal/restore"
	"github.com/napisani/muxsy/internal/snapshot"
	"github.com/napisani/muxsy/internal/spawn"
	"github.com/napisani/muxsy/internal/store"
	"github.com/napisani/muxsy/internal/store/sqlite"
	"github.com/napisani/muxsy/internal/vcs/git"
	"github.com/napisani/muxsy/internal/webui"
	"github.com/napisani/muxsy/internal/worktrees"
)

// maxDaemonLog is the size at which the daemon starts a fresh log, keeping
// one previous file.
const maxDaemonLog = 10 << 20

func runDaemon(args []string, env environment) int {
	paths, err := apiclient.DefaultPaths()
	if err != nil {
		_, _ = fmt.Fprintln(env.stderr, err)
		return 1
	}
	switch {
	case len(args) == 0:
	case len(args) == 1 && args[0] == "stop":
		return runDaemonStop(paths, env)
	case len(args) == 1 && args[0] == "reset-state":
		return runResetState(paths, env)
	case len(args) >= 1 && args[0] == "ensure":
		return runEnsure(paths, env, args[1:])
	default:
		usage(env.stderr)
		return 2
	}
	if err := paths.Prepare(); err != nil {
		_, _ = fmt.Fprintln(env.stderr, err)
		return 1
	}
	logger, closeLog, err := openDaemonLog(paths.Log())
	if err != nil {
		_, _ = fmt.Fprintln(env.stderr, err)
		return 1
	}
	defer func() { _ = closeLog() }()
	// Unset, so the commands the daemon runs do not inherit it.
	onDemand := os.Getenv(onDemandVariable) == "1"
	_ = os.Unsetenv(onDemandVariable)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var live *config.Live
	var database *sqlite.DB
	err = daemon.Run(ctx, paths, func() (*daemon.Server, error) {
		stateDir, err := store.DefaultDir()
		if err != nil {
			return nil, err
		}
		// Starting with an empty database would lose every id and setting.
		db, err := sqlite.Open(ctx, store.DatabasePath(stateDir))
		if err != nil {
			return nil, err
		}
		database = db
		runner := command.Logged(command.Local{}, logger, string(host.Local))
		server, configured, err := newServer(ctx, runner, env.configPath, db, paths.Dir, logger, onDemand)
		if err != nil {
			return nil, err
		}
		live = configured
		return server, nil
	})
	if database != nil {
		_ = database.Close()
	}
	if live != nil && live.Close(daemon.DrainGrace) {
		logger.Warn("config.hooks_abandoned", "grace", daemon.DrainGrace.String())
	}
	if errors.Is(err, daemon.ErrRunning) {
		// A service and an on-demand start may race; the loser's exit is success.
		_, _ = fmt.Fprintln(env.stderr, err)
		return 0
	}
	if err != nil {
		logger.Error("daemon.exit", "err", err.Error())
		_, _ = fmt.Fprintln(env.stderr, err)
		return 1
	}
	logger.Info("daemon.stopped")
	return 0
}

// defaultListen keeps the network listener on this machine; other hosts
// reach it through an ssh tunnel, or init.lua opts into a wider address.
const defaultListen = "127.0.0.1:0"

// configCheckInterval is how often the daemon looks for an edited init.lua.
const configCheckInterval = 5 * time.Second

// newServer wires the daemon: the local Host, init.lua reloaded as it
// changes, the snapshot it filters and the lifecycle its hooks run around.
func newServer(ctx context.Context, runner command.Runner, configPath string, db *sqlite.DB, runtimeDir string, logger *slog.Logger, onDemand bool) (*daemon.Server, *config.Live, error) {
	// init.lua's hooks reach the local host only when they run, by when it
	// exists; the host's multiplexer comes from init.lua.
	var local *host.CommandHost
	self := host.SelfName()
	live := config.NewLive(configPath, config.Deps{
		Host: self,
		Runner: func(name host.Name) (command.Runner, error) {
			if name != host.Local {
				return nil, fmt.Errorf("unknown host %q", name)
			}
			return local, nil
		},
		Logger:   logger,
		Events:   configEvents(),
		Settings: configSettings(),
	})
	if problem := live.Problem(); problem != "" {
		return nil, nil, fmt.Errorf("cannot start with invalid configuration: %s", problem)
	}
	capabilities := configuredCapabilities(live)
	var automationStore store.Automations
	if !capabilities.Automations {
		if err := db.Automations().RecordDisabled(ctx, time.Now()); err != nil {
			return nil, nil, fmt.Errorf("record that automations are disabled: %w", err)
		}
	} else {
		automationStore = db.Automations()
	}
	newBackend, err := backendFor(configuredMultiplexer(live))
	if err != nil {
		return nil, nil, err
	}
	backend := newBackend(runner)
	local = host.NewCommandHost(host.Local, runner, newBackend, git.New(runner))
	logger.Info("daemon.multiplexer", "instance", string(backend.Instance()))
	var layouts restore.Snapshots
	unrestorable := mux.Restorable(backend)
	if unrestorable != nil {
		capabilities.RestoreSnapshots = false
	}
	if capabilities.RestoreSnapshots {
		layouts = db.Layouts()
	}
	configuredHosts := func() []host.Config {
		if !capabilities.FederationDial {
			return nil
		}
		configs, _ := host.Setting.Get(live)
		return configs
	}
	programs := kinds.All()
	tracked, deliverer, err := agentRuntime(ctx, db, backend, programs, capabilities, logger)
	if err != nil {
		return nil, nil, err
	}
	categories := func() []string { names, _ := category.Setting.Get(live); return names }
	sessions := daemon.NewSessions(db.Sessions(), backend.Instance(), categories)
	loader := snapshot.NewLocalLoader(sessions.Source(local), logger)
	hooks := &plugins.Hooks{Next: live}
	loader.SetHooks(hooks)
	viewers := daemon.NewViewers(backend, db.Viewers(), logger)
	forges := append(forge.Set{github.New(runner)}, testForges()...)
	spawner := &spawn.Spawner{
		Backend: backend, Hooks: hooks, Settings: live, Programs: programs, Agents: tracked,
		LaunchDisabled: !capabilities.AgentLaunch, Find: command.Find,
		ModelCatalog: agents.NewModelCatalog(runner, time.Now),
		SkillCatalog: agents.NewSkillCatalog(agentSetup(), time.Now),
	}
	if deliverer != nil && capabilities.AgentSend {
		spawner.Deliver = deliverer.Enqueue
	}
	if capabilities.InstallMCP {
		spawner.MCP = mcpServer(runtimeDir)
	}
	names := lifecycle.NewNames(backend)
	spawner.Names = names
	trees := worktrees.New(worktrees.Deps{
		VCS: git.New(runner), Worktrees: db.Worktrees(), RepoTrust: db.RepoTrust(), Backend: backend, Hooks: hooks, Settings: live, Layouts: live, Forges: forges,
		Agents: spawner, Names: names, Runner: runner, Self: selfCommand(), Host: string(self), Logger: logger,
		MutationsDisabled: !capabilities.Worktrees, AgentLaunchDisabled: !capabilities.AgentLaunch,
	})
	if !capabilities.Worktrees {
		if err := trees.SuspendRemovals(ctx); err != nil {
			return nil, nil, fmt.Errorf("keep pending worktree removals: %w", err)
		}
	}
	spawner.Worktrees = trees
	sessionLifecycle := lifecycle.NewManager(lifecycle.Deps{
		Multiplexer: backend, Snapshots: loader, Hooks: hooks, Logger: logger,
		Blocks: sessions, Viewers: viewers, Worktrees: trees, Names: names,
	})
	enrichers := []enrich.Enricher{project.New()}
	if capabilities.ReviewMetadata {
		enrichers = append(enrichers, review.New(forges))
	}
	// The relay publishes into the server it is part of, made just below.
	var server *daemon.Server
	var links *relay.Relay
	if capabilities.FederationDial {
		links = newRelay(self, db.Peers(), runtimeDir, logger, func(events []api.Event) { server.PublishRelayed(events) })
	}
	// configureErr is the last hosts setting the relay refused, or empty.
	var configureErr atomic.Pointer[string]
	relayProblem := func() string {
		if problem := configureErr.Load(); problem != nil {
			return *problem
		}
		return ""
	}
	var web http.Handler
	var managePlugins func(api.PluginParams) (api.PluginStatus, error)
	var pluginSource string
	var library *webui.Library
	var manager *plugins.Manager
	var webApps []api.WebApp
	webConfig, _ := webui.Setting.Get(live)
	if capabilities.Web {
		routes, apps := webui.Mount(webConfig)
		web, webApps = routes, apps
		if webConfig.PluginSource != "" {
			library, err = webui.OpenPlugins(webConfig.PluginSource, routes, logger)
			if err != nil {
				return nil, nil, fmt.Errorf("web plugin directory: %w", err)
			}
			managePlugins = library.Manage
			pluginSource = webConfig.PluginSource
		}
	}
	listen := capabilityListener(live, self, capabilities)
	configure := func() {
		if links == nil {
			return
		}
		problem := ""
		if err := links.Configure(ctx, configuredHosts()); err != nil {
			logger.Warn("relay.hosts", "err", err.Error())
			problem = err.Error()
		}
		configureErr.Store(&problem)
	}
	reloaded := func() {
		configure()
		server.Refresh()
		if manager != nil {
			manager.Reload()
		}
		server.ConfigureAutomations()
	}
	server = daemon.New(daemon.Deps{
		Backend: backend, Snapshots: loader, Lifecycle: sessionLifecycle,
		Sessions: sessions, Self: self, Problem: live.Problem, Logger: logger, Version: Version,
		PollInterval:   func() time.Duration { return pollInterval(live) },
		ConfigStatus:   func() (api.ConfigStatus, error) { return configStatus(configPath, self, live, capabilities) },
		ValidateConfig: live.Validate,
		ReloadConfig:   func() error { return live.Apply(reloaded) },
		ConfigTypes:    configTypes,
		MeshStatus: func(ctx context.Context, params api.MeshStatusParams) (api.MeshStatus, error) {
			return meshStatus(ctx, live, self, params)
		},
		NotifyCommand:   notifyCommand,
		Listen:          listen,
		Capabilities:    &capabilities,
		Pairings:        auth.New(db.Pairings(), time.Now),
		Agents:          tracked,
		AgentStore:      db.Agents(),
		AgentEntries:    db.AgentEntries(),
		AutomationStore: automationStore,
		UIStore:         db.UISettings(),
		Pinned:          db.PinnedWidgets(),
		UIConfig:        live,
		WaitStore:       db.Waits(),
		Relay:           links,
		Viewers:         viewers,
		Windows:         daemon.NewWindows(backend, self, windowCommand(configuredHosts, logger)),
		CheckoutState:   local.CheckoutState,
		Standing:        local.Standing,
		Reviews:         git.LocalReviews{},
		Files:           git.LocalReviews{},
		Publisher:       forges,
		Enrichers:       enrichers,
		Deliverer:       deliverer,
		Audit:           db.AuditLog(),
		Spawner:         spawner,
		Layouts:         layouts,
		AgentPrograms:   programs,
		RestorePrograms: func() map[string]restore.Program {
			configured, _ := restore.Setting.Get(live)
			return configured
		},
		Worktrees:           trees,
		Hooks:               hooks,
		AutomationFunctions: live,
		Commands:            runner,
		AutomationConfig: func() []automations.Automation {
			configured, _ := automations.Setting.Get(live)
			return configured
		},
		CapabilityChecks: func() []api.Check {
			requested := configuredCapabilities(live)
			checks := capabilityChecks(capabilities, requested, unrestorable)
			checks = append(checks, policyCheck("listen", listen, capabilityListener(live, self, requested)))
			if config, _ := webui.Setting.Get(live); capabilities.Web && requested.Web && !webConfig.Equal(config) {
				checks = append(checks, api.Check{Area: api.AreaConfig, Subject: "web", Status: api.HealthWarn,
					Summary: "the configured web UI mounts differ from the running mounts", Fix: "restart the daemon to apply the requested mounts"})
			}
			return checks
		},
		OnDemand:      onDemand,
		AgentSetup:    agentSetup(),
		RelayProblem:  relayProblem,
		Web:           web,
		ManagePlugins: managePlugins,
		PluginSource:  pluginSource,
		PluginValues:  db.PluginValues(),
		WidgetSource:  webConfig.WidgetSource,
		WebApps:       webApps,
		Multiplexer:   func() string { return configuredMultiplexer(live) },
	})
	if library != nil {
		manager = plugins.NewManager(ctx, plugins.Ports{
			Runtime: luaplugin.Runtime{}, Host: server.PluginHost, Changed: server.PluginsChanged, Logger: logger,
			Config: func() map[string]plugins.Config {
				settings, _ := plugins.Setting.Get(live)
				return settings
			},
		})
		server.SetPlugins(manager, library)
		hooks.Attach(manager)
	}
	configure()
	go live.Watch(ctx, configCheckInterval, reloaded)
	return server, live, nil
}

func agentRuntime(ctx context.Context, db *sqlite.DB, backend mux.Backend, programs agents.Programs, policy api.Capabilities, logger *slog.Logger) (*agents.Tracker, *delivery.Deliverer, error) {
	if !policy.AgentTrack {
		return nil, nil, nil
	}
	saved, err := db.Agents().Load(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("read the saved agents: %w", err)
	}
	tracked := agents.NewTracker(programs, saved.Agents, saved.Next, time.Now)
	book, err := daemon.NewStoreBook(ctx, db.Deliveries(), tracked)
	if err != nil {
		return nil, nil, fmt.Errorf("read the saved deliveries: %w", err)
	}
	deliverer := delivery.New(book, backend, tracked, programs, logger)
	if policy.AgentSend {
		if err := deliverer.Restore(); err != nil {
			logger.Warn("delivery.restore", "err", err.Error())
		}
	}
	return tracked, deliverer, nil
}

func newRelay(self host.Name, peers store.Peers, tunnelDir string, logger *slog.Logger, publish func([]api.Event)) *relay.Relay {
	transport := func(config host.Config) relay.Transport { return relay.NewSSH(config, tunnelDir) }
	return relay.New(self, storeTokens{peers}, transport, publish, logger)
}

// storeTokens keeps peers' tokens in the daemon's database.
type storeTokens struct{ peers store.Peers }

func (t storeTokens) Token(ctx context.Context, peer host.Config) (string, error) {
	saved, ok, err := t.peers.Get(ctx, peerTokenKey(peer))
	if err == nil && !ok {
		saved, ok, err = t.peers.Get(ctx, string(peer.Name))
	}
	if err != nil || !ok || saved.Target != peer.Target {
		return "", err
	}
	return saved.Token, nil
}

func (t storeTokens) SetToken(ctx context.Context, peer host.Config, token string) error {
	return t.peers.Put(ctx, peerTokenKey(peer), store.Peer{Token: token, Target: peer.Target})
}

func peerTokenKey(peer host.Config) string {
	return string(peer.Name) + "/" + peer.Target
}

// selfCommand starts this binary by absolute path, as a pane's shell may not
// have it on PATH.
func selfCommand() []string {
	self, err := os.Executable()
	if err != nil {
		return []string{"muxsy"}
	}
	return []string{self}
}

// notifyCommand is the Change command a multiplexer runs on each change:
// this binary, by absolute path, since the multiplexer's PATH may not hold it.
func notifyCommand(socket string) []string {
	self, err := os.Executable()
	if err != nil {
		return nil
	}
	return []string{self, "internal", "notify", socket}
}

// runNotify tells the daemon on socket that the multiplexer changed. The
// multiplexer runs it on each change and may show its failure to the person,
// so it says nothing and always succeeds.
func runNotify(socket string) int {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = apiclient.Notify(ctx, socket)
	return 0
}

// runEnsure starts the daemon unless it runs and reports how to reach it,
// for a host that runs it over ssh before tunnelling to its port.
func runEnsure(paths apiclient.Paths, env environment, args []string) int {
	asJSON := len(args) == 1 && args[0] == "--json"
	if len(args) > 1 || (len(args) == 1 && !asJSON) {
		usage(env.stderr)
		return 2
	}
	ctx, cancel := context.WithTimeout(context.Background(), connectTimeout)
	defer cancel()
	client, err := apiclient.Connect(ctx, paths, startDaemon(paths))
	var hello api.Hello
	if err == nil {
		_ = client.Close()
		hello, err = apiclient.FetchHello(ctx, paths.Socket())
	}
	if err != nil {
		_, _ = fmt.Fprintln(env.stderr, err)
		return 1
	}
	if asJSON {
		_ = json.NewEncoder(env.stdout).Encode(apiclient.Reach{Port: hello.Port, Proto: hello.Protocol.String(), Caps: hello.Caps, Host: hello.Host, Multiplexer: hello.Multiplexer, Capabilities: hello.Capabilities})
		return 0
	}
	_, _ = fmt.Fprintf(env.stdout, "muxsy daemon %d on %s, protocol %s, port %d\n", hello.PID, hello.Host, hello.Protocol, hello.Port)
	return 0
}

// runResetState moves the state file aside so the next daemon starts empty.
// It refuses while a daemon runs, which would write the file again.
func runResetState(paths apiclient.Paths, env environment) int {
	if err := paths.Prepare(); err != nil {
		_, _ = fmt.Fprintln(env.stderr, err)
		return 1
	}
	lock, err := apiclient.TryLock(paths.DaemonLock())
	if err != nil {
		_, _ = fmt.Fprintln(env.stderr, "a muxsy daemon is running; stop it first with `muxsy daemon stop`")
		return 1
	}
	defer lock.Close()
	stateDir, err := store.DefaultDir()
	var moved string
	if err == nil {
		moved, err = sqlite.Reset(store.DatabasePath(stateDir), time.Now())
	}
	if err != nil {
		_, _ = fmt.Fprintln(env.stderr, err)
		return 1
	}
	if moved != "" {
		_, _ = fmt.Fprintf(env.stdout, "moved the database to %s\n", moved)
	}
	return 0
}

func openDaemonLog(path string) (*slog.Logger, func() error, error) {
	if info, err := os.Stat(path); err == nil && info.Size() > maxDaemonLog {
		_ = os.Rename(path, path+".1")
	}
	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, nil, fmt.Errorf("open the daemon log: %w", err)
	}
	return slog.New(slog.NewTextHandler(file, &slog.HandlerOptions{Level: slog.LevelInfo})), file.Close, nil
}

// stopTimeout covers a daemon draining calls and hooks for DrainGrace each,
// and removing its multiplexer's change notices.
const stopTimeout = 40 * time.Second

// runDaemonStop asks the running daemon to exit and waits until it has.
func runDaemonStop(paths apiclient.Paths, env environment) int {
	ctx, cancel := context.WithTimeout(context.Background(), stopTimeout)
	defer cancel()
	// The pid to signal comes from the socket, so the socket must be this user's.
	err := paths.Prepare()
	var hello api.Hello
	if err == nil {
		hello, err = apiclient.FetchHello(ctx, paths.Socket())
	}
	if errors.Is(err, apiclient.ErrNoDaemon) {
		return 0
	}
	if err == nil && hello.PID <= 0 {
		err = fmt.Errorf("the daemon reported pid %d", hello.PID)
	}
	if err == nil {
		err = syscall.Kill(hello.PID, syscall.SIGTERM)
	}
	// The socket closes first; the daemon still drains and removes its hooks.
	for err == nil {
		if syscall.Kill(hello.PID, 0) != nil {
			return 0
		}
		select {
		case <-ctx.Done():
			err = fmt.Errorf("daemon %d did not stop", hello.PID)
		case <-time.After(20 * time.Millisecond):
		}
	}
	_, _ = fmt.Fprintln(env.stderr, err)
	return 1
}

// onDemandVariable marks a daemon a client started, for muxsy doctor.
const onDemandVariable = "MUXSY_ON_DEMAND"

// agentSetup is where the agents' config files are; without a home there is
// nothing to check.
func agentSetup() agents.SetupEnv {
	home, err := os.UserHomeDir()
	if err != nil {
		return agents.SetupEnv{}
	}
	return agents.SetupEnv{Home: home, Getenv: os.Getenv}
}

// startDaemon runs this binary as a detached daemon. It drops the variables
// that name the caller's pane or client in its multiplexer, which the daemon
// must never inherit.
func startDaemon(paths apiclient.Paths) apiclient.Starter {
	return func() (<-chan error, error) {
		self, err := os.Executable()
		if err != nil {
			return nil, err
		}
		return command.StartDetached(self, []string{"daemon"}, paths.Log(), []string{onDemandVariable + "=1"}, api.CallerVariables...)
	}
}

// connectTimeout bounds reaching the daemon, including a cold start.
const connectTimeout = 15 * time.Second

// windowCommand is the program a window onto a peer runs: muxsy's reconnect
// loop around ssh, or mosh, to `muxsy internal attach-client` there.
func windowCommand(hosts func() []host.Config, logger *slog.Logger) func(host.Name, string, string) ([]string, error) {
	return func(peer host.Name, destination, id string) ([]string, error) {
		configs := hosts()
		index := slices.IndexFunc(configs, func(config host.Config) bool { return config.Name == peer })
		if index < 0 {
			return nil, fmt.Errorf("%s is not in the hosts list", peer)
		}
		config := configs[index]
		if !slices.Contains(config.Destinations(), destination) {
			return nil, fmt.Errorf("%s's SSH destinations changed; try again once the link reconnects", peer)
		}
		self, err := os.Executable()
		if err != nil {
			return nil, err
		}
		remote := config.Muxsy
		if remote == "" {
			remote = "muxsy"
		}
		ssh := command.SSH{Target: destination}
		var connector host.Connector = host.SSHConnector{SSH: ssh}
		if config.Attach == host.AttachMosh {
			if _, err := command.Find("mosh"); err == nil {
				connector = host.MoshConnector{SSH: ssh}
			} else {
				logger.Warn("windows.mosh", "peer", string(peer), "err", "mosh is not installed; attaching over ssh")
			}
		}
		attach := connector.Command(remote, "internal", "attach-client", "--id", id)
		return append([]string{self, "internal", "host-window", string(peer), "--"}, attach...), nil
	}
}

func capabilityListener(settings hook.Settings, self host.Name, policy api.Capabilities) string {
	if !policy.Web && !policy.FederationAccept {
		return ""
	}
	return listenAddress(settings, self)
}

// listenAddress is this host's own entry's listen in init.lua's hosts list,
// else init.lua's listen, else defaultListen: one init.lua opens a listener
// only on the hosts that name one.
func listenAddress(settings hook.Settings, self host.Name) string {
	configs, _ := host.Setting.Get(settings)
	if own, ok := host.Own(configs, self); ok && own.Listen != "" {
		return own.Listen
	}
	if address, ok := daemon.ListenSetting.Get(settings); ok {
		return address
	}
	return defaultListen
}
