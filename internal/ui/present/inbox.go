package present

import (
	"cmp"
	"sort"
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
