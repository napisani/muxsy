package present

import (
	"cmp"
	"sort"
	"time"

	"github.com/napisani/muxsy/api"
)

// InboxRow is one agent of the inbox with the session that shows its pane.
type InboxRow struct {
	Agent api.Agent
	// Session is nil when no visible session lists the agent's pane.
	Session *api.Session
	// Section is the agent's state facet, and SectionTitle how it reads.
	Section      api.AttentionStatus
	SectionTitle string
	// Group is the facet value the row is listed under, when the inbox is
	// grouped, and GroupTitle how it reads.
	Group, GroupTitle string
}

// MatchesSearch filters by the agent's kind or address, or its session name.
func (row InboxRow) MatchesSearch(query string) bool {
	name := ""
	if row.Session != nil {
		name = row.Session.Name
	}
	address := Qualified(AgentHost(row.Agent), row.Agent.ID)
	return SearchMatches(query, name, row.Agent.Kind, address)
}

// Inbox is the list's agents grouped by their state facet: what they need from
// a person, in its reading order. Within a group a pinned agent comes first and then
// the one that returned most recently, so every client orders an inbox alike.
func Inbox(list api.SessionList) []InboxRow {
	placement := Place(list.Visible())
	rows := make([]InboxRow, len(list.Agents))
	for index, agent := range list.Agents {
		rows[index] = InboxRow{Agent: agent, Session: placement.SessionOf(agent)}
	}
	sort.SliceStable(rows, func(i, j int) bool { return before(rows[i], rows[j]) })
	ordered := make([]InboxRow, 0, len(rows))
	state := func(row InboxRow) FacetValues { return row.Agent.Facets }
	for _, section := range GroupByFacet(NewFacets(list.Facets), rows, state, api.FacetState) {
		for _, row := range section.Rows {
			row.Section, row.SectionTitle = api.AttentionStatus(section.Value), section.Title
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
	if pinned(a) != pinned(b) {
		return pinned(a)
	}
	if c := returned(b).Compare(returned(a)); c != 0 {
		return c < 0
	}
	return cmp.Compare(Qualified(AgentHost(a.Agent), a.Agent.ID), Qualified(AgentHost(b.Agent), b.Agent.ID)) < 0
}

func pinned(row InboxRow) bool { return row.Agent.Attention != nil && row.Agent.Attention.Pinned }

// returned is when the agent last changed state: the Attention's time, else
// the agent's own.
func returned(row InboxRow) time.Time {
	if row.Agent.Attention != nil {
		return row.Agent.Attention.ReturnedAt
	}
	return row.Agent.Since
}
