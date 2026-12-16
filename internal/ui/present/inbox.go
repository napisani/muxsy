package present

import (
	"cmp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/napisani/muxsy/api"
)

// sections are the inbox's groups in the order a person reads them: an
// agent's Attention status names its group.
var sections = []api.AttentionStatus{
	api.AttentionNeedsYou, api.AttentionUnread, api.AttentionWorking, api.AttentionIdle, api.AttentionSnoozed, api.AttentionSettled,
}

// InboxRow is one agent of the inbox with the session that shows its pane.
type InboxRow struct {
	Agent api.Agent
	// Session is nil when no visible session lists the agent's pane.
	Session *api.Session
	Section api.AttentionStatus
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

// Inbox is the list's agents grouped by what they need from a person, the
// groups in reading order. Within a group a pinned agent comes first and then
// the one that returned most recently, so every client orders an inbox alike.
func Inbox(list api.SessionList) []InboxRow {
	placement := Place(list.Visible())
	rows := make([]InboxRow, len(list.Agents))
	for index, agent := range list.Agents {
		rows[index] = InboxRow{Agent: agent, Session: placement.SessionOf(agent), Section: sectionOf(agent)}
	}
	sort.SliceStable(rows, func(i, j int) bool { return before(rows[i], rows[j]) })
	return rows
}

// CategoryIndex resolves a session's category, falling back to the first
// configured category when it is unset or unknown.
func CategoryIndex(categories []string, name string) int {
	return max(slices.IndexFunc(categories, func(category string) bool {
		return strings.EqualFold(category, name)
	}), 0)
}

func (row InboxRow) CategoryIndex(categories []string) int {
	if row.Session == nil {
		return max(len(categories), 1)
	}
	return CategoryIndex(categories, row.Session.Category)
}

func InboxCategoryName(categories []string, index int) string {
	switch {
	case index >= max(len(categories), 1):
		return "No session"
	case len(categories) == 0 || categories[index] == "":
		return "Default"
	default:
		return categories[index]
	}
}

// InboxByCategory keeps attention first and the original order within each
// category. Its input is the sorted result of Inbox.
func InboxByCategory(rows []InboxRow, categories []string) []InboxRow {
	grouped := slices.Clone(rows)
	slices.SortStableFunc(grouped, func(a, b InboxRow) int {
		if a.Section != b.Section {
			return cmp.Or(cmp.Compare(rank(a.Section), rank(b.Section)), cmp.Compare(a.Section, b.Section))
		}
		return cmp.Compare(a.CategoryIndex(categories), b.CategoryIndex(categories))
	})
	return grouped
}

// sectionOf is the group of agent. A peer older than the protocol that
// carries Attention sends none, so its agents are placed by their state.
func sectionOf(agent api.Agent) api.AttentionStatus {
	if agent.Attention != nil {
		return agent.Attention.Status
	}
	switch {
	case agent.State.Asking():
		return api.AttentionNeedsYou
	case agent.State == api.AgentWorking:
		return api.AttentionWorking
	}
	return api.AttentionIdle
}

func before(a, b InboxRow) bool {
	if a.Section != b.Section {
		return rank(a.Section) < rank(b.Section)
	}
	if pinned(a) != pinned(b) {
		return pinned(a)
	}
	if c := returned(b).Compare(returned(a)); c != 0 {
		return c < 0
	}
	return cmp.Compare(Qualified(AgentHost(a.Agent), a.Agent.ID), Qualified(AgentHost(b.Agent), b.Agent.ID)) < 0
}

// rank puts a group this build does not know last.
func rank(section api.AttentionStatus) int {
	for index, known := range sections {
		if known == section {
			return index
		}
	}
	return len(sections)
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
