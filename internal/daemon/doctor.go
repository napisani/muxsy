package daemon

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/host"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/repoconfig"
	"github.com/napisani/muxsy/internal/store"
)

// peerCheckTimeout bounds asking one peer for its report, waiting for a link
// still making its first connection included.
const peerCheckTimeout = 20 * time.Second

// checkHost is host.check: this host's report, then every peer's, asked at
// once so one slow peer does not use up the others' time.
func (s *Server) checkHost(ctx context.Context, params api.HostCheckParams) (api.HostCheck, error) {
	result := api.HostCheck{Hosts: []api.HostReport{s.ownReport(ctx)}}
	if params.Local || s.peers == nil {
		return result, nil
	}
	names := s.peers.Names()
	reports := make([]api.HostReport, len(names))
	var asked sync.WaitGroup
	for index, peer := range names {
		asked.Go(func() { reports[index] = s.peerReport(ctx, peer) })
	}
	asked.Wait()
	result.Hosts = append(result.Hosts, reports...)
	return result, nil
}

func (s *Server) peerReport(ctx context.Context, peer host.Name) api.HostReport {
	ctx, cancel := context.WithTimeout(ctx, peerCheckTimeout)
	defer cancel()
	failed := func(summary, fix string) api.HostReport {
		return api.HostReport{Host: string(peer), Checks: []api.Check{{Area: api.AreaHost, Status: api.HealthFail, Summary: summary, Fix: fix}}}
	}
	connection, err := s.peers.Await(ctx, peer)
	if err != nil {
		return failed(err.Error(), fmt.Sprintf("check that %s is up and that `muxsy daemon ensure` works there", peer))
	}
	if takes(peer, connection, api.MethodHostCheck, api.CheckProtocol) != nil {
		report := failed("its muxsy is too old to check", "upgrade muxsy on "+string(peer))
		report.Protocol = connection.Protocol.String()
		return report
	}
	var theirs api.HostCheck
	askThere := fmt.Sprintf("run `muxsy doctor` on %s", peer)
	if err := connection.Client.Call(ctx, api.MethodHostCheck, api.HostCheckParams{Local: true}, &theirs); err != nil {
		return failed("could not check it: "+err.Error(), askThere)
	}
	if len(theirs.Hosts) == 0 {
		return failed("it answered with no report", askThere)
	}
	report := theirs.Hosts[0]
	report.Host = string(peer)
	if connection.Destination != "" {
		route := api.Check{Area: api.AreaHost, Status: api.HealthOK, Summary: "connected via " + connection.Destination}
		checks := []api.Check{route}
		for _, failure := range connection.RouteFailures {
			checks = append(checks, api.Check{Area: api.AreaHost, Status: api.HealthWarn, Summary: failure})
		}
		report.Checks = append(checks, report.Checks...)
	}
	return report
}

// ownReport checks this host: its daemon, init.lua and repos, agents and
// worktrees.
func (s *Server) ownReport(ctx context.Context) api.HostReport {
	report := api.HostReport{Host: string(s.deps.Self), Version: s.deps.Version, Protocol: api.Current.String()}
	report.Checks = append(report.Checks, s.daemonChecks()...)
	report.Checks = append(report.Checks, s.relayChecks()...)
	report.Checks = append(report.Checks, s.multiplexerChecks(ctx)...)
	report.Checks = append(report.Checks, s.configChecks(ctx)...)
	report.Checks = append(report.Checks, s.agentSetupChecks()...)
	report.Checks = append(report.Checks, s.worktreeChecks(ctx)...)
	return report
}

// multiplexerChecks name the multiplexer this daemon watches, and the linked
// hosts whose sessions cannot open from here: those of the other multiplexer,
// and those this multiplexer's clients do not reach.
func (s *Server) multiplexerChecks(ctx context.Context) []api.Check {
	if s.deps.Backend == nil {
		return nil
	}
	ours := s.deps.Backend.Instance().Multiplexer()
	watched := api.Check{Area: api.AreaMultiplexer, Subject: ours, Status: api.HealthOK, Summary: "watched; its server runs"}
	if booted, err := mux.BootIDOf(s.deps.Backend); err == nil {
		switch boot, err := booted.BootID(ctx); {
		case err != nil:
			watched.Status, watched.Summary = api.HealthWarn, "watched, but cannot tell whether its server runs: "+err.Error()
		case boot == "":
			watched.Summary = "watched; no server runs yet"
		}
	}
	checks := []api.Check{watched}
	if s.deps.Multiplexer != nil {
		if named := s.deps.Multiplexer(); named != ours {
			checks = append(checks, api.Check{
				Area: api.AreaMultiplexer, Subject: named, Status: api.HealthWarn,
				Summary: fmt.Sprintf("init.lua names %s, which the daemon watches only once it restarts", named),
				Fix:     "muxsy daemon stop; the next muxsy command, or the login service, starts it again",
			})
		}
	}
	if s.peers == nil {
		return checks
	}
	var reached []string
	peers, peersErr := mux.PeerSessionsOf(s.deps.Backend)
	if peersErr == nil {
		var err error
		if reached, err = peers.PeerHosts(ctx); err != nil {
			return append(checks, api.Check{Area: api.AreaMultiplexer, Subject: ours, Status: api.HealthWarn, Summary: "cannot list the hosts its clients reach: " + err.Error()})
		}
	}
	for _, peer := range s.peers.Names() {
		connection, err := s.peers.Peer(peer)
		if err != nil {
			continue
		}
		switch {
		case connection.Multiplexer != ours:
			checks = append(checks, api.Check{
				Area: api.AreaMultiplexer, Subject: string(peer), Status: api.HealthWarn,
				Summary: fmt.Sprintf("runs %s; its sessions list here, but open only from a %s host", connection.Multiplexer, connection.Multiplexer),
			})
		case peersErr == nil && !slices.ContainsFunc(reached, func(label string) bool { return strings.EqualFold(label, string(peer)) }):
			checks = append(checks, api.Check{
				Area: api.AreaMultiplexer, Subject: string(peer), Status: api.HealthWarn,
				Summary: fmt.Sprintf("%s's clients reach no host called %s, so its sessions do not open here", ours, peer),
				Fix:     fmt.Sprintf("add %s's %s server to this host's %s hosts, called %s", peer, ours, ours, peer),
			})
		}
	}
	return checks
}

func (s *Server) daemonChecks() []api.Check {
	if s.deps.OnDemand {
		return []api.Check{{
			Area: api.AreaDaemon, Status: api.HealthWarn,
			Summary: "a command started this daemon; no login service restarts it after a crash or an upgrade",
			// A service started while this daemon runs exits at once, and is not restarted.
			Fix: "run `muxsy daemon` as a login service (launchd or systemd), stop this daemon with `muxsy daemon stop`, then start the service",
		}}
	}
	return []api.Check{{Area: api.AreaDaemon, Status: api.HealthOK, Summary: "run by a login service or by hand, not started on demand"}}
}

// relayChecks reports configured hosts this daemon does not link to.
func (s *Server) relayChecks() []api.Check {
	if s.deps.RelayProblem == nil {
		return nil
	}
	if problem := s.deps.RelayProblem(); problem != "" {
		return []api.Check{{Area: api.AreaDaemon, Status: api.HealthFail, Summary: "other hosts are not linked: " + problem, Fix: "fix the hosts setting in init.lua, or the cause named"}}
	}
	return nil
}

func (s *Server) configChecks(ctx context.Context) []api.Check {
	var checks []api.Check
	problem := ""
	if s.deps.Problem != nil {
		problem = s.deps.Problem()
	}
	if problem != "" {
		checks = append(checks, api.Check{Area: api.AreaConfig, Subject: "init.lua", Status: api.HealthFail, Summary: problem, Fix: "fix init.lua; the daemon reloads it when it changes"})
	} else {
		checks = append(checks, api.Check{Area: api.AreaConfig, Subject: "init.lua", Status: api.HealthOK, Summary: "loaded"})
	}
	if s.deps.CapabilityChecks != nil {
		checks = append(checks, s.deps.CapabilityChecks()...)
	}
	if s.deps.Worktrees == nil {
		return checks
	}
	repos, err := s.deps.Worktrees.Repos(ctx)
	if err != nil {
		return append(checks, api.Check{Area: api.AreaConfig, Subject: "repos", Status: api.HealthWarn, Summary: "cannot list repos: " + err.Error()})
	}
	for _, repo := range repos {
		switch repo.Config.Kind {
		case repoconfig.Untrusted:
			checks = append(checks, api.Check{
				Area: api.AreaConfig, Subject: repo.Root, Status: api.HealthWarn,
				Summary: "its .muxsy.lua is not trusted, so muxsy makes no worktrees of it",
				Fix:     "muxsy repo trust " + repo.Root,
			})
		case repoconfig.Invalid:
			checks = append(checks, api.Check{
				Area: api.AreaConfig, Subject: repo.Root, Status: api.HealthWarn,
				Summary: "its .muxsy.lua is invalid: " + repo.Config.Problem, Fix: "fix " + repo.Config.Path,
			})
		}
	}
	return checks
}

func (s *Server) agentSetupChecks() []api.Check {
	if s.deps.Spawner == nil || s.deps.AgentSetup.Getenv == nil || (s.deps.Capabilities != nil && !s.deps.Capabilities.AgentTrack) {
		return nil
	}
	installed, _ := s.deps.Spawner.Kinds()
	var checks []api.Check
	for _, kind := range installed {
		checker, ok := s.deps.Spawner.Programs[kind].(agents.SetupChecker)
		if !ok {
			continue
		}
		env := s.deps.AgentSetup
		env.MCPDisabled = s.deps.Capabilities != nil && s.deps.Capabilities.MCP == api.MCPOff
		for _, finding := range checker.CheckSetup(env) {
			checks = append(checks, wireFinding(api.AreaAgent, string(kind), finding))
		}
	}
	return checks
}

func (s *Server) worktreeChecks(ctx context.Context) []api.Check {
	if s.deps.Worktrees == nil {
		return nil
	}
	var checks []api.Check
	orphaned, err := s.deps.Worktrees.Orphaned(ctx)
	if err != nil {
		checks = append(checks, api.Check{Area: api.AreaWorktree, Status: api.HealthWarn, Summary: "cannot tell which setups are stuck: " + err.Error()})
	}
	for _, entry := range orphaned {
		checks = append(checks, api.Check{
			Area: api.AreaWorktree, Subject: entry.Path, Status: api.HealthFail,
			Summary: "setup stopped: no session is left to run it",
			Fix:     "muxsy worktree setup " + entry.Path,
		})
	}
	listed, err := s.deps.Worktrees.List(ctx, "")
	if err != nil {
		checks = append(checks, api.Check{Area: api.AreaWorktree, Status: api.HealthWarn, Summary: "cannot read the worktrees: " + err.Error()})
	}
	for _, entry := range listed {
		switch entry.State {
		case store.SetupFailed:
			checks = append(checks, api.Check{
				Area: api.AreaWorktree, Subject: entry.Path, Status: api.HealthFail,
				Summary: "setup failed: " + entry.Reason, Fix: "muxsy worktree setup " + entry.Path,
			})
		case store.Kept:
			checks = append(checks, api.Check{
				Area: api.AreaWorktree, Subject: entry.Path, Status: api.HealthWarn,
				Summary: "a removal kept it: " + entry.Reason,
				Fix:     "commit or discard its changes, then `muxsy worktree remove " + entry.Path + "`",
			})
		}
	}
	if !slices.ContainsFunc(checks, func(check api.Check) bool { return check.Status != api.HealthOK }) {
		checks = append(checks, api.Check{Area: api.AreaWorktree, Status: api.HealthOK, Summary: fmt.Sprintf("%d worktrees, none stuck or failed", len(listed))})
	}
	return checks
}
