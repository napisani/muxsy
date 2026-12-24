package api

import (
	"slices"
	"strings"
)

// Initiator kinds: who started an agent.
const (
	InitiatorPerson     = "person"
	InitiatorAgent      = "agent"
	InitiatorAutomation = "automation"
	InitiatorPeer       = "peer"
)

// Initiator is who started an agent (3.39): a person; an agent, by its
// identity (g4), or its run (a9) before it has one, qualified with its host
// when another host's; an automation by its address (mac/nightly); or a peer
// host that forwarded the call without naming an agent.
type Initiator struct {
	Kind string `json:"kind"`
	ID   string `json:"id,omitempty"`
}

// RelayedFrom is the initiator as another host sees it once host passes it
// on: an agent of host, which host names bare, gets host's name. An
// automation's address, and an agent host learned from elsewhere, already
// name their host.
func (i *Initiator) RelayedFrom(host string) *Initiator {
	if i == nil {
		return nil
	}
	relayed := *i
	if relayed.Kind == InitiatorAgent && relayed.ID != "" && !strings.Contains(relayed.ID, "/") {
		relayed.ID = host + "/" + relayed.ID
	}
	return &relayed
}

// Selector names a set of agents (3.39): every agent that is one of Agents
// (a run such as a3, or an identity such as g3), carries every one of Labels,
// and was started by Initiator. A field left empty matches every agent; a
// selector with no field set names none and is refused.
type Selector struct {
	Agents    []string          `json:"agents,omitempty"`
	Labels    map[string]string `json:"labels,omitempty"`
	Initiator string            `json:"initiator,omitempty"`
}

// To is the selector as host reads it: host names its own agents and their
// initiators bare, so a host/ prefix naming host is dropped. Ids of other
// hosts stay as they are.
func (s Selector) To(host string) Selector {
	local := func(id string) string {
		if rest, ok := strings.CutPrefix(id, host+"/"); ok {
			return rest
		}
		return id
	}
	translated := Selector{Labels: s.Labels, Initiator: local(s.Initiator)}
	for _, id := range s.Agents {
		translated.Agents = append(translated.Agents, local(id))
	}
	return translated
}

// Empty reports whether the selector names nothing.
func (s Selector) Empty() bool {
	return len(s.Agents) == 0 && len(s.Labels) == 0 && s.Initiator == ""
}

// Matches reports whether an agent known by ids (its run, its identity, or
// both, each maybe qualified as host/id) with labels and initiator is one the
// selector names. Initiator matches the initiator's id, or its kind when it
// has none, as "person".
func (s Selector) Matches(ids []string, labels map[string]string, initiator *Initiator) bool {
	if len(s.Agents) > 0 && !slices.ContainsFunc(ids, func(id string) bool { return id != "" && slices.Contains(s.Agents, id) }) {
		return false
	}
	for key, value := range s.Labels {
		if got, ok := labels[key]; !ok || got != value {
			return false
		}
	}
	if s.Initiator != "" {
		if initiator == nil {
			return false
		}
		if initiator.ID != s.Initiator && (initiator.ID != "" || initiator.Kind != s.Initiator) {
			return false
		}
	}
	return true
}
