// Package facets derives each row's facet values from its facts, and defines
// the built-in facets. A new facet is added here and every client shows it.
package facets

import (
	"slices"

	"github.com/napisani/muxsy/api"
)

var states = []api.AttentionStatus{
	api.AttentionNeedsYou, api.AttentionUnread, api.AttentionWorking, api.AttentionIdle, api.AttentionSnoozed, api.AttentionSettled,
}

// onlyHere is the one value of api.FacetOnlyHere.
const onlyHere = "yes"

// Definitions are the built-in facets on a host whose init.lua configures
// categories.
func Definitions(categories []string) []api.Facet {
	other := api.UncategorizedLabel(categories)
	if len(categories) == 0 {
		// With none configured, an assignment left from before is no exception.
		categories, other = []string{"Default"}, "Default"
	}
	values := make([]string, len(states))
	for index, state := range states {
		values[index] = string(state)
	}
	return []api.Facet{
		{
			Key: api.FacetCategory, Title: "Category", Values: slices.Clone(categories),
			Default: categories[0], Other: other, None: "No session",
		},
		{Key: api.FacetHost, Title: "Host"},
		{Key: api.FacetRepo, Title: "Repo", None: "No repo"},
		{
			Key: api.FacetState, Title: "State", Values: values, None: "No agent",
			Names: map[string]string{
				string(api.AttentionNeedsYou): "Needs you", string(api.AttentionUnread): "Unread",
				string(api.AttentionWorking): "Working", string(api.AttentionIdle): "Idle",
				string(api.AttentionSnoozed): "Snoozed", string(api.AttentionSettled): "Settled",
			},
		},
		{Key: api.FacetKind, Title: "Agent", None: "No agent"},
		{
			Key: api.FacetOnlyHere, Title: "Work", Values: []string{onlyHere}, None: "Nothing only here",
			Names: map[string]string{onlyHere: "Only on this machine"},
		},
	}
}

// Reserved reports whether key names a built-in facet.
func Reserved(key string) bool {
	switch key {
	case api.FacetHost, api.FacetRepo, api.FacetCategory, api.FacetState, api.FacetKind, api.FacetOnlyHere:
		return true
	}
	return false
}

// Session is what session has of its own; a client adds its agents'.
func Session(session api.Session) map[string][]string {
	values := labelled(session.Labels)
	set(values, api.FacetHost, session.Host)
	set(values, api.FacetRepo, session.Metadata.Project)
	if session.Metadata.Work.OnlyHere() {
		set(values, api.FacetOnlyHere, onlyHere)
	}
	// Empty is the default category, unlike an agent with no session.
	values[api.FacetCategory] = []string{session.Category}
	return values
}

// Agent is what agent has of its own; a client adds its session's.
func Agent(agent api.Agent) map[string][]string {
	values := labelled(agent.Labels)
	host := agent.Host
	if host == "" {
		host = api.LocalHost
	}
	set(values, api.FacetHost, host)
	set(values, api.FacetState, string(state(agent)))
	set(values, api.FacetKind, agent.Kind)
	return values
}

// state is what agent needs from a person. A peer older than the protocol
// that carries Attention sends none, so its agents are placed by their state.
func state(agent api.Agent) api.AttentionStatus {
	switch {
	case agent.Attention != nil:
		return agent.Attention.Status
	case agent.State.Asking():
		return api.AttentionNeedsYou
	case agent.State == api.AgentWorking:
		return api.AttentionWorking
	}
	return api.AttentionIdle
}

func labelled(labels map[string]string) map[string][]string {
	values := make(map[string][]string, len(labels)+3)
	for key, value := range labels {
		if !Reserved(key) {
			set(values, key, value)
		}
	}
	return values
}

func set(values map[string][]string, key, value string) {
	if value != "" {
		values[key] = []string{value}
	}
}
