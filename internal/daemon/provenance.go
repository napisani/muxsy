package daemon

import (
	"cmp"
	"context"
	"os"
	"slices"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/delivery"
	"github.com/napisani/muxsy/internal/host"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/plugins"
	"github.com/napisani/muxsy/internal/snapshot"
)

// caller is who made a call, as the host it arrived at can tell: from the
// connection and the calling process, never from what the call says, except
// for the agent a paired host's daemon names on its own connection.
type caller struct {
	s *Server
	// agent is this host's calling agent: the nearest agent among the
	// ancestors of the process that connected.
	agent    agents.Agent
	isAgent  bool
	ancestry []int
	// named is the agent a paired host's daemon named as the call's sender.
	named *delivery.Sender
	// pairing is how a network connection was paired, and pairedHost that
	// pairing's label; network is any call over the network listener.
	paired     bool
	pairing    api.PairingKind
	pairedHost string
	network    bool
	mcp        bool
	// byDaemon is a process this daemon started, as for a hook or an
	// automation's command; the daemon's own process is not one.
	byDaemon bool
	// plugin is the web plugin whose backend made the call.
	plugin string
}

// callerOf is the caller behind ctx. from is the sender a call names, which
// counts only on a paired host's connection.
func (s *Server) callerOf(ctx context.Context, from *delivery.Sender) caller {
	c := caller{s: s, mcp: ctx.Value(mcpCaller{}) != nil}
	c.plugin, _, _ = plugins.CallerOf(ctx)
	c.ancestry, _ = ctx.Value(peerKey{}).([]int)
	c.pairing, _ = ctx.Value(pairingKindKey{}).(api.PairingKind)
	_, c.network = ctx.Value(connectionKey{}).(int)
	if _, c.paired = ctx.Value(pairingKey{}).(string); c.paired {
		c.pairedHost = s.pairedHost(ctx)
	}
	c.byDaemon = len(c.ancestry) > 1 && slices.Contains(c.ancestry[1:], os.Getpid())
	c.agent, c.isAgent = s.agentAmong(ctx, c.ancestry)
	if c.pairing == api.PairPeer {
		c.named = from
	}
	return c
}

// agentAmong is the nearest tracked agent among ancestry. An agent of a
// program that reports nothing is the process its pane runs.
func (s *Server) agentAmong(ctx context.Context, ancestry []int) (agents.Agent, bool) {
	if len(ancestry) == 0 || s.deps.Agents == nil {
		return agents.Agent{}, false
	}
	byPID := make(map[int]agents.Agent)
	for _, agent := range s.deps.Agents.Agents() {
		if agent.State == agents.Exited {
			continue
		}
		pid := agent.PID
		if program, ok := s.deps.Agents.Program(agent.ID); ok && pid == 0 {
			if _, silent := program.(agents.ScreenOnly); silent {
				pid, _ = s.deps.Backend.Process(ctx, agent.Pane)
			}
		}
		// A reported process is the agent's own; a pane's root only stands in.
		if _, taken := byPID[pid]; pid != 0 && (!taken || agent.PID != 0) {
			byPID[pid] = agent
		}
	}
	for _, pid := range ancestry {
		if agent, ok := byPID[pid]; ok {
			return agent, true
		}
	}
	return agents.Agent{}, false
}

// sender is the agent behind the call, as a message's envelope and the
// audit log name it: this host's calling agent, else the agent a paired host
// named; nil for anyone else.
func (c caller) sender() *delivery.Sender {
	if c.plugin != "" {
		return &delivery.Sender{ID: c.plugin, Kind: "plugin", Host: string(c.s.deps.Self)}
	}
	if !c.isAgent {
		return c.named
	}
	sender := &delivery.Sender{ID: c.agent.ID, Kind: string(c.agent.Kind), Host: string(c.s.deps.Self), Identity: c.agent.Identity}
	if current, err := c.s.deps.Snapshots.Load(); err == nil {
		for _, session := range current.All {
			for _, window := range session.Windows {
				if slices.ContainsFunc(window.Panes, func(pane snapshot.Pane) bool { return mux.PaneID(pane.ID) == c.agent.Pane }) {
					sender.Session = session.Name
				}
			}
		}
	}
	return sender
}

// automated reports whether an agent, a plugin, or a command muxsy runs for a
// hook or an automation, made the call: who may not answer dialogs or mark agents.
func (c caller) automated() bool { return c.isAgent || c.named != nil || c.byDaemon || c.plugin != "" }

// person reports whether a person made the call at this host's own socket:
// a call over the network carries no provenance beyond the agent it names,
// so it is no person here.
func (c caller) person() bool { return !c.network && !c.automated() }

// localPerson is a person whose process this host could read, as the actions
// that touch this host's own terminals require.
func (c caller) localPerson() bool { return len(c.ancestry) > 0 && c.person() }

// initiator is who starts an agent this call starts (ADR 0038).
func (c caller) initiator() agents.Initiator {
	switch {
	case c.isAgent:
		return agents.Initiator{Kind: agents.ByAgent, ID: cmp.Or(c.agent.Identity, c.agent.ID)}
	case c.named != nil:
		// A forwarded sender's ids are qualified with its host already.
		return agents.Initiator{Kind: agents.ByAgent, ID: cmp.Or(c.named.Identity, c.named.ID)}
	case c.pairing == api.PairPeer && c.pairedHost != "":
		return agents.Initiator{Kind: agents.ByPeer, ID: c.pairedHost}
	case c.plugin != "":
		return agents.Initiator{Kind: agents.ByAutomation, ID: c.plugin}
	case c.byDaemon:
		return agents.Initiator{Kind: agents.ByAutomation}
	}
	return agents.Initiator{Kind: agents.ByPerson}
}

// forwarded is the sender a call this host forwards names: its own calling
// agent, qualified as the peer sees it. A sender this host learned from
// another, or one a client wrote into the call, is never passed on.
func (c caller) forwarded() *api.Sender {
	if !c.isAgent {
		return nil
	}
	from := wireSender(c.sender())
	from.ID, from.Identity = qualify(c.s.deps.Self, from.ID), qualify(c.s.deps.Self, from.Identity)
	return from
}

// agentInPeerOf reports whether a peer names one of this host's own agents as
// a call's sender, which no other host can speak for.
func (c caller) agentInPeerOf(self host.Name) bool {
	return c.named != nil && host.Name(c.named.Host) == self
}
