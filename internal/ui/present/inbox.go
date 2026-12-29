package present

import (
	"cmp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/napisani/muxsy/api"
)

// InboxRow is one agent of the inbox with the session that shows its pane.
type InboxRow struct {
	Agent api.Agent
	// Session is nil when no visible session lists the agent's pane.
	Session *api.Session
	// Section is the agent's state facet, or SectionPinned, and SectionTitle
	// how it reads.
	Section, SectionTitle string
	// Group is the facet value the row is listed under, when the inbox is
	// grouped, and GroupTitle how it reads.
	Group, GroupTitle string
}

// MatchesSearch filters by the agent's kind, address or labels, or as its
// session is filtered.
func (row InboxRow) MatchesSearch(query string) bool {
	names := []string{row.Agent.Kind, Qualified(AgentHost(row.Agent), row.Agent.ID)}
	facts := LabelFacts(row.Agent.Labels)
	if row.Session != nil {
		names = append(names, SearchNames(*row.Session)...)
		facts = append(facts, SearchFacts(*row.Session)...)
	}
	return SearchMatches(query, names...) || FactsMatch(query, facts)
}

// SectionPinned holds the agents a person pinned, whatever their state.
const SectionPinned = "pinned"

// Inbox is the list's agents under what they need from a person, their state
// facet, in its reading order and the one that returned most recently first.
// Pinned agents come before them all in a section of their own, by session
// name, so that a pinned one stays where it is as it works. Every client
// orders an inbox alike.
func Inbox(list api.SessionList) []InboxRow {
	placement := Place(list.Visible())
	rows := make([]InboxRow, len(list.Agents))
	for index, agent := range list.Agents {
		rows[index] = InboxRow{Agent: agent, Session: placement.SessionOf(agent)}
	}
	sort.SliceStable(rows, func(i, j int) bool { return before(rows[i], rows[j]) })
	ordered := make([]InboxRow, 0, len(rows))
	for _, row := range rows {
		if row.Pinned() {
			row.Section, row.SectionTitle = SectionPinned, "Pinned"
			ordered = append(ordered, row)
		}
	}
	rows = slices.DeleteFunc(rows, InboxRow.Pinned)
	state := func(row InboxRow) FacetValues { return row.Agent.Facets }
	for _, section := range GroupByFacet(NewFacets(list.Facets), rows, state, api.FacetState) {
		for _, row := range section.Rows {
			row.Section, row.SectionTitle = section.Value, section.Title
			ordered = append(ordered, row)
		}
	}
	return ordered
}

// InboxGrouped groups the rows of each section by their values of key, keeping
// the order within a group. A row with two values is listed under both. Its
// input is the sorted result of Inbox.
func InboxGrouped(rows []InboxRow, facets Facets, key string) []InboxRow {
	var grouped []InboxRow
	for start := 0; start < len(rows); {
		end := start + 1
		for end < len(rows) && rows[end].Section == rows[start].Section {
			end++
		}
		for _, group := range GroupByFacet(facets, rows[start:end], InboxRow.Facets, key) {
			for _, row := range group.Rows {
				row.Group, row.GroupTitle = group.Value, group.Title
				grouped = append(grouped, row)
			}
		}
		start = end
	}
	return grouped
}

// before orders the agents of one section.
func before(a, b InboxRow) bool {
	if a.Pinned() && b.Pinned() {
		if c := cmp.Compare(a.sessionName(), b.sessionName()); c != 0 {
			return c < 0
		}
	} else if c := returned(b).Compare(returned(a)); c != 0 {
		return c < 0
	}
	return cmp.Compare(Qualified(AgentHost(a.Agent), a.Agent.ID), Qualified(AgentHost(b.Agent), b.Agent.ID)) < 0
}

// Pinned reports whether a person pinned the row's agent.
func (row InboxRow) Pinned() bool { return row.Agent.Attention != nil && row.Agent.Attention.Pinned }

// Folded reports whether the inbox keeps the row out of sight until asked.
func (row InboxRow) Folded() bool {
	return row.Section == string(api.AttentionSnoozed) || row.Section == string(api.AttentionSettled)
}

func (row InboxRow) sessionName() string {
	if row.Session == nil {
		return ""
	}
	return strings.ToLower(row.Session.Name)
}

// returned is when the agent last changed state: the Attention's time, else
// the agent's own.
func returned(row InboxRow) time.Time {
	if row.Agent.Attention != nil {
		return row.Agent.Attention.ReturnedAt
	}
	return row.Agent.Since
}
