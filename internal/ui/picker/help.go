package picker

import (
	"slices"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/ui/picker/core"
	"github.com/napisani/muxsy/internal/ui/picker/icons"
	"github.com/napisani/muxsy/internal/ui/present"
)

// helpPage is how many help lines fit under the header, above the status
// and key lines.
func (m Model) helpPage() int { return max(m.height-3, 1) }

// helpView is the part of the help the scroll shows.
func (m Model) helpView(width int) []string {
	lines := m.helpLines(width)
	start := min(m.helpOffset, max(len(lines)-m.helpPage(), 0))
	return lines[start:min(start+m.helpPage(), len(lines))]
}

// helpLines is the whole help: every key by group, what the marks in the
// list mean, and this launch's warnings and errors.
func (m Model) helpLines(width int) []string {
	styles := m.activeStyles()
	var lines []string
	heading := func(title string) {
		if len(lines) > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, styles.Header.Render(title))
	}
	hints := m.keymap.Hints(core.ModeNormal)
	// The key column fits the longest keys, up to a third of the width.
	column := 0
	for _, hint := range slices.Concat(hints, m.keymap.Hints(core.ModeInsert), m.keymap.Hints(core.ModeReply), m.keymap.Hints(core.ModeAutomations), m.keymap.Hints(core.ModeInbox)) {
		column = max(column, lipgloss.Width(hint.Keys))
	}
	column = min(max(column, 8), max(width/3, 8))
	item := func(keys, text string) {
		lines = append(lines, "  "+styles.Key.Render(padCell(keys, column))+"  "+styles.Text.Render(fitCell(text, max(width-column-4, 1))))
	}
	for _, group := range core.Groups {
		heading(group)
		for _, hint := range hints {
			if hint.Group == group {
				item(hint.Keys, hint.Label)
			}
		}
	}
	heading("In the filter")
	for _, hint := range m.keymap.Hints(core.ModeInsert) {
		item(hint.Keys, hint.Label)
	}
	heading("Inbox")
	for _, hint := range m.keymap.Hints(core.ModeInbox) {
		item(hint.Keys, hint.Label)
	}
	heading("Automations")
	for _, hint := range m.keymap.Hints(core.ModeAutomations) {
		item(hint.Keys, hint.Label)
	}
	heading("While replying")
	for _, hint := range m.keymap.Hints(core.ModeReply) {
		item(hint.Keys, hint.Label)
	}
	heading("While answering an agent that waits")
	for _, hint := range m.keymap.Hints(core.ModeAnswer) {
		item(hint.Keys, hint.Label)
	}

	heading("Marks")
	for _, agent := range []api.Agent{
		{State: api.AgentWorking}, {State: api.AgentAwaitingApproval}, {State: api.AgentAwaitingInput}, {State: api.AgentBlocked},
		{State: api.AgentSettled, Outcome: api.OutcomeOK}, {State: api.AgentSettled, Outcome: api.OutcomeAborted},
		{State: api.AgentSettled, Outcome: api.OutcomeErrored}, {State: api.AgentUnknown},
	} {
		item(present.Icon(agent), "an agent "+present.StateText(agent))
	}
	item(icons.Alert, "the session has an alert; the line above the keys says it")
	item("▸3 ▾3", "a session of 3 windows, folded or listed under it")
	item("*", "the window a session shows")
	item(strings.Join([]string{icons.PullRequestOpen, icons.PullRequestDraft, icons.PullRequestMerged, icons.PullRequestClosed}, " "),
		"a pull request: open, draft, merged, closed")
	item(icons.ChecksPassing+" "+icons.ChecksFailing+" "+icons.ChecksPending, "its checks passed, failed, still running")
	item(icons.ReviewApproved+" "+icons.ReviewChangesRequested+" "+icons.ReviewRequired, "its review: approved, changes requested, needed")
	item("● 2/4", "its place in a stack of pull requests; one shape and color per stack")
	item("host 3m", "another host's row as the host last answered, 3 minutes ago; ? before it has")

	heading("Messages")
	if len(m.log) == 0 {
		lines = append(lines, "  "+styles.Footer.Render("No warnings or errors this launch"))
	}
	for index := len(m.log) - 1; index >= 0; index-- {
		entry := m.log[index]
		glyph, style := toneMark(entry.tone, m)
		lines = append(lines, "  "+styles.Footer.Render(entry.at.Format("15:04:05"))+" "+style.Render(fitCell(glyph+entry.text, max(width-11, 1))))
	}
	return lines
}
