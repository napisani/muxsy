package apiclient

import (
	"slices"
	"strings"

	"github.com/napisani/muxsy/api"
)

// Mirror is a SessionList kept current by applying a subscription's Events.
type Mirror struct {
	list api.SessionList
	seq  uint64
}

// NewMirror starts from a subscription's snapshot.
func NewMirror(list api.SessionList, seq uint64) *Mirror {
	return &Mirror{list: snapshotRows(list), seq: seq}
}

// Seq is the number of the last Event applied.
func (m *Mirror) Seq() uint64 { return m.seq }

// Apply folds event in, ignoring one already applied, and reports whether it
// changed the list.
func (m *Mirror) Apply(event api.Event) bool {
	if event.Seq <= m.seq {
		return false
	}
	m.seq = event.Seq
	switch event.Type {
	case api.EventSessionAdded, api.EventSessionChanged, api.EventSessionRemoved:
		if event.Session == nil {
			return false
		}
		kept := m.list.All[:0]
		for _, session := range m.list.All {
			if session.Host != event.Session.Host || session.ShortID != event.Session.ShortID {
				kept = append(kept, session)
			}
		}
		m.list.All = kept
		if event.Type != api.EventSessionRemoved {
			m.list.All = append(m.list.All, *event.Session)
		}
	case api.EventListChanged:
		if event.List == nil {
			return false
		}
		// The list's own fields are this host's; its rows and the other
		// hosts' states and agents come in their own events.
		all, states, agents := m.list.All, m.list.HostStates, m.list.Agents
		m.list = *event.List
		m.list.All = all
		m.list.HostStates = states
		m.list.Agents = append(slices.Clone(event.List.Agents), remoteAgents(agents)...)
	case api.EventHostChanged, api.EventHostRemoved:
		if event.List == nil || len(event.List.HostStates) != 1 {
			return false
		}
		state := event.List.HostStates[0]
		m.list.HostStates = slices.DeleteFunc(m.list.HostStates, func(held api.HostState) bool { return held.Name == state.Name })
		m.list.Agents = slices.DeleteFunc(m.list.Agents, func(agent api.Agent) bool { return agent.Host == state.Name })
		if event.Type == api.EventHostRemoved {
			m.list.All = slices.DeleteFunc(m.list.All, func(session api.Session) bool { return session.Host == state.Name })
			return true
		}
		m.list.HostStates = append(m.list.HostStates, state)
		slices.SortFunc(m.list.HostStates, func(a, b api.HostState) int { return strings.Compare(a.Name, b.Name) })
		m.list.Agents = append(m.list.Agents, event.List.Agents...)
		// A host's rows are as fresh as its link.
		for index := range m.list.All {
			if m.list.All[index].Host == state.Name {
				m.list.All[index].Freshness, m.list.All[index].ScannedAt = state.Freshness, state.ScannedAt
			}
		}
	default:
		return false
	}
	return true
}

// remoteAgents are the agents relayed from other hosts.
func remoteAgents(all []api.Agent) []api.Agent {
	return slices.DeleteFunc(slices.Clone(all), func(agent api.Agent) bool { return agent.Host == "" })
}

// List is the current SessionList, its rows in no particular order.
func (m *Mirror) List() api.SessionList {
	return snapshotRows(m.list)
}

// Apply compacts these slices in place. Other list fields are replaced whole.
func snapshotRows(list api.SessionList) api.SessionList {
	list.All = slices.Clone(list.All)
	list.HostStates = slices.Clone(list.HostStates)
	list.Agents = slices.Clone(list.Agents)
	return list
}
