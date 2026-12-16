package core

import (
	"context"
	"errors"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/ui/present"
)

const SettingInboxGrouping = "inbox_group_by_category"

// snoozeFor is how long a snooze lasts: long enough to get on with something
// else, short enough to forget about.
const snoozeFor = time.Hour

// markTimeout bounds one mark, which may be routed to another host; seenTimeout
// bounds the marks after a switch to another host's agent in all, which the
// person is waiting on.
const (
	markTimeout = 10 * time.Second
	seenTimeout = 3 * time.Second
)

// ErrNoAttention is an agent whose host sent no attention, since its muxsy is
// older than the protocol that carries it: there is nothing to mark.
var ErrNoAttention = errors.New("that host's muxsy is too old to mark its agents; upgrade it")

// ErrMarking is an agent whose last mark has not answered yet: a second press
// would be read from a list that does not show the first.
var ErrMarking = errors.New("still marking that agent")

// AgentMarked reports agent.mark. Agent is the agent as marked, whose
// attention the core takes at once, ahead of the daemon's list change.
type AgentMarked struct {
	Address string
	Action  api.MarkAction
	Bulk    bool
	Agent   api.Agent
	Err     error
}

func (AgentMarked) event() {}

// applyMarked takes a finished mark: the agent may be marked again, and the
// attention it came to is shown without waiting for the list.
func (c *Core) applyMarked(marked AgentMarked) {
	delete(c.marking, marked.Address)
	if marked.Err != nil || marked.Agent.Attention == nil {
		return
	}
	for index, agent := range c.agents {
		if present.Qualified(present.AgentHost(agent), agent.ID) == marked.Address {
			if agent.Attention != nil && agent.Attention.ReturnedAt.After(marked.Agent.Attention.ReturnedAt) {
				return
			}
			// A copy, so the list the daemon gave is left as it was.
			c.agents = append([]api.Agent(nil), c.agents...)
			c.agents[index].Attention = marked.Agent.Attention
			c.paneAgents = present.IndexAgents(c.agents)
			c.inboxRows = nil
			return
		}
	}
}

func (c *Core) InboxGrouped() bool { return c.inboxGrouped }

func (c *Core) setInboxGrouping(grouped bool) {
	if c.inboxGrouped != grouped {
		c.inboxGrouped = grouped
		c.inboxRows = nil
	}
}

// ToggleInboxGrouping saves the choice before moving rows so it takes effect
// only when it can also be restored on the next launch.
func (c *Core) ToggleInboxGrouping() Task {
	if c.savingInboxGrouping {
		return nil
	}
	c.savingInboxGrouping = true
	grouped := !c.inboxGrouped
	value := "off"
	if grouped {
		value = "on"
	}
	return func() Event {
		return InboxGroupingSaved{Grouped: grouped, Err: c.remember(SettingInboxGrouping, value)}
	}
}

// Inbox is the agents of every host grouped by what they need from a person,
// as every client shows an inbox (present.Inbox). The rows are kept until the
// list changes; callers leave them as they are.
func (c *Core) Inbox() []present.InboxRow {
	if c.inboxRows == nil {
		rows := present.Inbox(api.SessionList{All: c.rows, Agents: c.agents})
		if c.inboxGrouped {
			rows = present.InboxByCategory(rows, c.tabs.names)
		}
		c.inboxRows = rows
	}
	return c.inboxRows
}

// InboxAddress names an inbox row's agent as a person does: its id, with its
// host in front on another host.
func InboxAddress(row present.InboxRow) string {
	return present.Qualified(present.AgentHost(row.Agent), row.Agent.ID)
}

// InboxEntry is the Entry an inbox row stands for: its agent's pane, in the
// window that holds it, so the preview, a reply and a switch all go to that
// agent and that window. False when no visible session shows the pane.
func InboxEntry(row present.InboxRow) (Entry, bool) {
	if row.Session == nil {
		return Entry{}, false
	}
	for index := range row.Session.Windows {
		window := row.Session.Windows[index]
		for _, pane := range window.Panes {
			if pane.ID == row.Agent.Pane {
				return Entry{Session: *row.Session, Window: &window, Pane: row.Agent.Pane}, true
			}
		}
	}
	return Entry{Session: *row.Session, Pane: row.Agent.Pane}, true
}

// MarkAgent applies action to the agent of row, as a person would: settle,
// snooze and pin are each undone by the same key, told from the marks the
// agent carries and not from the status shown, which another mark may cover.
// Seen is not undone. It refuses an agent with no attention, and one whose
// last mark has not answered.
func (c *Core) MarkAgent(action Action, row present.InboxRow) (Task, error) {
	attention := row.Agent.Attention
	bulk := action == InboxSeenAll || action == InboxSettleAll
	if bulk && !bulkEligible(attention, action) {
		return nil, nil
	}
	if attention == nil {
		return nil, ErrNoAttention
	}
	address := InboxAddress(row)
	params := api.MarkParams{Agent: address}
	now := time.Now()
	switch action {
	case InboxSeen, InboxSeenAll:
		// Through what the person was shown, so a result that landed after it
		// stays unread.
		params.Action, params.Through = api.MarkSeen, attention.ReturnedAt
	case InboxSettleAll:
		params.Action, params.Through = api.MarkSettle, attention.ReturnedAt
	case InboxSettle:
		params.Action = api.MarkSettle
		if !attention.SettledAt.IsZero() && !attention.ReturnedAt.After(attention.SettledAt) {
			params.Action = api.MarkUnsettle
		}
	case InboxSnooze:
		params.Action, params.Until = api.MarkSnooze, now.Add(snoozeFor)
		if attention.SnoozedUntil.After(now) {
			params.Action, params.Until = api.MarkUnsnooze, time.Time{}
		}
	case InboxPin:
		params.Action = api.MarkPin
		if attention.Pinned {
			params.Action = api.MarkUnpin
		}
	default:
		return nil, nil
	}
	if c.marking[address] {
		return nil, ErrMarking
	}
	if c.marking == nil {
		c.marking = make(map[string]bool)
	}
	c.marking[address] = true
	return func() Event {
		result, err := c.mark(params, markTimeout)
		c.deps.Logger.Info("action.mark", "agent", address, "action", string(params.Action), "err", errorText(err))
		return AgentMarked{Address: address, Action: params.Action, Bulk: bulk, Agent: result.Agent, Err: err}
	}, nil
}

func bulkEligible(attention *api.Attention, action Action) bool {
	if attention == nil || attention.ReturnedAt.IsZero() {
		return false
	}
	return attention.Status == api.AttentionUnread ||
		(attention.Status == api.AttentionNeedsYou && attention.Reason == api.ReasonFailed) ||
		(action == InboxSettleAll && attention.Status == api.AttentionIdle)
}

func (c *Core) mark(params api.MarkParams, timeout time.Duration) (api.MarkResult, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return c.deps.Daemon.Mark(ctx, params)
}

// OpenAgent switches to the window that holds the agent of row. A switch on
// this host marks the agents in that window seen there; on another host the
// daemon cannot tell a person from a forwarded call, so the picker marks
// them, each through what it showed, once the switch has happened, within
// seenTimeout. A mark that fails leaves the picker open with a warning, since
// the client has switched but the agents are still unread.
func (c *Core) OpenAgent(row present.InboxRow) Task {
	entry, ok := InboxEntry(row)
	if !ok {
		return nil
	}
	ref, window := entry.Session.Ref(), entry.Key().Window
	c.operation = operation{kind: operationSwitching, ref: ref}
	remote := present.AgentHost(row.Agent) != api.LocalHost
	shown := c.agentsInWindow(entry)
	return func() Event {
		err := c.switchTo(entry.Session, window)
		warning := ""
		if err == nil && remote {
			warning = c.markSeen(shown)
		}
		c.deps.Logger.Info("action.switch", "ref", ref.String(), "window", window, "agent", InboxAddress(row), "err", errorText(err), "warning", warning)
		return SwitchFinished{Ref: ref, Err: err, Warning: warning}
	}
}

// agentsInWindow is the agents the window of entry holds, which a switch to
// it shows.
func (c *Core) agentsInWindow(entry Entry) []api.Agent {
	window := api.Window{Panes: []api.Pane{{ID: entry.Pane}}}
	if entry.Window != nil {
		window = *entry.Window
	}
	return c.agentsIn(entry.Session.Host, []api.Window{window})
}

// markSeen marks agents seen through what the picker showed of each, and says
// why not when a mark failed.
func (c *Core) markSeen(agents []api.Agent) string {
	deadline := time.Now().Add(seenTimeout)
	for _, agent := range agents {
		if agent.Attention == nil {
			continue
		}
		address := present.Qualified(present.AgentHost(agent), agent.ID)
		seen := api.MarkParams{Agent: address, Action: api.MarkSeen, Through: agent.Attention.ReturnedAt}
		if _, err := c.mark(seen, max(time.Until(deadline), time.Millisecond)); err != nil {
			c.deps.Logger.Warn("action.mark", "agent", address, "err", err.Error())
			return "Switched, but could not mark " + address + " seen: " + present.Line(err.Error())
		}
	}
	return ""
}
