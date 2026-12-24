package present

import "github.com/napisani/muxsy/api"

// pane names a pane across hosts: pane ids repeat from host to host, so
// a pane id alone can place an agent in another host's session.
type pane struct{ host, id string }

// Placement is which session shows each agent's pane.
type Placement struct{ sessions map[pane]*api.Session }

// Place indexes the panes of sessions, the ones a client lists: a
// SessionList's Visible for what a person sees, or All to include hidden ones.
func Place(sessions []api.Session) Placement {
	placed := make(map[pane]*api.Session)
	for index := range sessions {
		host := hostOf(sessions[index].Host)
		for _, window := range sessions[index].Windows {
			for _, p := range window.Panes {
				placed[pane{host, p.ID}] = &sessions[index]
			}
		}
	}
	return Placement{sessions: placed}
}

// SessionOf is the session showing agent's pane; nil when none of the placed
// sessions does.
func (p Placement) SessionOf(agent api.Agent) *api.Session {
	return p.sessions[pane{AgentHost(agent), agent.Pane}]
}

// AgentsIn are the agents running in the panes of windows on host, in pane
// order, exited ones included.
func AgentsIn(host string, windows []api.Window, agents []api.Agent) []api.Agent {
	host = hostOf(host)
	var found []api.Agent
	for _, window := range windows {
		for _, p := range window.Panes {
			for _, agent := range agents {
				if agent.Pane == p.ID && AgentHost(agent) == host {
					found = append(found, agent)
				}
			}
		}
	}
	return found
}

// AgentHost is the host an agent's rows are listed under: a daemon leaves
// its own agents' Host empty and lists its own sessions as local.
func AgentHost(agent api.Agent) string { return hostOf(agent.Host) }

// Selected are the agents selector names, each known by its run and its
// identity, bare or qualified with its host, as a person may name it.
func Selected(agents []api.Agent, selector api.Selector) []api.Agent {
	var selected []api.Agent
	for _, agent := range agents {
		host := AgentHost(agent)
		ids := []string{agent.ID, agent.Identity, host + "/" + agent.ID}
		if agent.Identity != "" {
			ids = append(ids, host+"/"+agent.Identity)
		}
		if selector.Matches(ids, agent.Labels, agent.Initiator) {
			selected = append(selected, agent)
		}
	}
	return selected
}

func hostOf(host string) string {
	if host == "" {
		return api.LocalHost
	}
	return host
}

// PaneAgents are a list's agents by the host and pane each runs in, so a
// client naming every window of a list finds each pane's agent at once.
type PaneAgents map[string]api.Agent

// IndexAgents indexes agents by pane; of two in one pane, the first listed
// is kept, as AgentsIn lists it first.
func IndexAgents(agents []api.Agent) PaneAgents {
	index := make(PaneAgents, len(agents))
	for _, agent := range agents {
		key := hostOf(AgentHost(agent)) + "\x00" + agent.Pane
		if _, taken := index[key]; !taken {
			index[key] = agent
		}
	}
	return index
}

// PaneProgram is what a pane runs, as a person names it: the kind of the
// agent in it, whose process the multiplexer may name by its runtime (Pi runs
// on Node), else the program the multiplexer reports.
func PaneProgram(host string, pane api.Pane, agents PaneAgents) string {
	if agent, ok := agents[hostOf(host)+"\x00"+pane.ID]; ok {
		return string(agent.Kind)
	}
	return pane.Program
}

// WindowName is a window's name as a person reads it. A multiplexer may name
// a window after its active pane's program unless someone named it, so a
// window still called that takes the program's name as PaneProgram gives it.
func WindowName(host string, window api.Window, agents PaneAgents) string {
	for _, pane := range window.Panes {
		if pane.Active && pane.Program != "" && window.Name == pane.Program {
			return PaneProgram(host, pane, agents)
		}
	}
	return window.Name
}
