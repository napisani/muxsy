package picker

import (
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/ui/picker/core"
	"github.com/napisani/muxsy/internal/ui/picker/icons"
	"github.com/napisani/muxsy/internal/ui/present"
)

// inboxScreen is the inbox's state, kept apart from the sessions' so
// switching back finds both as they were.
type inboxScreen struct {
	bulk  bulkMarks
	shown bool
	query string
	// selected is the selected agent's address and cursor its place among the
	// rows listed; offset is the first line drawn.
	selected string
	// group tells apart an agent listed under two groups.
	group  string
	cursor int
	offset int
	// hidden lists the snoozed and settled agents, which the inbox folds.
	hidden bool
}

// inboxLine is one line of the inbox's list: a group's heading or a note
// (row is -1), or the row'th agent.
type inboxLine struct {
	text string
	row  int
}

// openInbox shows the inbox, or the sessions again.
func (m Model) openInbox() (Model, tea.Cmd) {
	m.core.ShowScreen(core.ScreenInbox)
	m.previewScroll = 0
	m.say("", footerNormal)
	m.previewLoop++
	if m.core.Screen() != core.ScreenInbox {
		m.clampViewport()
		return m, tea.Batch(m.loadPreview(), m.lookupSelected(), m.tickIfPreview())
	}
	m.reconcileInbox()
	return m, tea.Batch(m.loadPreview(), m.tickIfPreview())
}

// tickIfPreview starts the preview's refresh when it is shown.
func (m Model) tickIfPreview() tea.Cmd {
	if !m.core.PreviewShown() {
		return nil
	}
	return m.tickPreview()
}

// inboxRows are the agents listed: all but the snoozed and settled ones,
// unless they are asked for.
func (m Model) inboxRows() []present.InboxRow {
	all := m.matchingInboxRows()
	if m.inbox.hidden {
		return all
	}
	rows := make([]present.InboxRow, 0, len(all))
	for _, row := range all {
		if !row.Folded() {
			rows = append(rows, row)
		}
	}
	return rows
}

func (m Model) matchingInboxRows() []present.InboxRow {
	rows := m.core.Inbox()
	if m.inbox.query == "" {
		return rows
	}
	return slices.DeleteFunc(slices.Clone(rows), func(row present.InboxRow) bool {
		return !row.MatchesSearch(m.inbox.query)
	})
}

// inboxFolded counts the matching snoozed and settled agents the inbox folds.
func (m Model) inboxFolded() int {
	if m.inbox.hidden {
		return 0
	}
	return len(oneEach(m.matchingInboxRows())) - len(oneEach(m.inboxRows()))
}

func (m Model) selectedInboxRow() (present.InboxRow, bool) {
	rows := m.inboxRows()
	if len(rows) == 0 {
		return present.InboxRow{}, false
	}
	return rows[min(max(m.inbox.cursor, 0), len(rows)-1)], true
}

// inboxEntry is the Entry of the selected agent, which the preview, a reply
// and an answer work on.
func (m Model) inboxEntry() (core.Entry, bool) {
	row, ok := m.selectedInboxRow()
	if !ok {
		return core.Entry{}, false
	}
	return core.InboxEntry(row)
}

// reconcileInbox keeps the selection on the same agent as the list changes,
// else on the row under the cursor.
func (m *Model) reconcileInbox() {
	rows := m.inboxRows()
	if len(rows) == 0 {
		m.inbox.selected, m.inbox.cursor, m.inbox.offset = "", 0, 0
		return
	}
	found := -1
	for index, row := range rows {
		if core.InboxAddress(row) == m.inbox.selected && (found < 0 || row.Group == m.inbox.group) {
			found = index
		}
	}
	if found >= 0 {
		m.inbox.cursor, m.inbox.group = found, rows[found].Group
		m.clampInbox()
		return
	}
	m.inbox.cursor = min(max(m.inbox.cursor, 0), len(rows)-1)
	m.inbox.selected, m.inbox.group = core.InboxAddress(rows[m.inbox.cursor]), rows[m.inbox.cursor].Group
	m.clampInbox()
}

func (m *Model) moveInbox(to int) {
	rows := m.inboxRows()
	if len(rows) == 0 {
		return
	}
	m.inbox.cursor = min(max(to, 0), len(rows)-1)
	m.inbox.selected, m.inbox.group = core.InboxAddress(rows[m.inbox.cursor]), rows[m.inbox.cursor].Group
	m.previewScroll = 0
	m.clampInbox()
}

// inboxLines are the list's lines: each group under its heading, then a note
// of how many agents are folded.
func (m Model) inboxLines(rows []present.InboxRow) []inboxLine {
	var lines []inboxLine
	counts := map[string]int{}
	for _, row := range oneEach(rows) {
		counts[row.Section]++
	}
	if len(rows) == 0 {
		text := "Nothing needs you"
		if strings.TrimSpace(m.inbox.query) != "" {
			text = "No agents match the search"
		}
		lines = append(lines, inboxLine{text: text, row: -1})
	}
	section := ""
	for index, row := range rows {
		first := index == 0 || row.Section != section
		if first {
			section = row.Section
			lines = append(lines, inboxLine{text: fmt.Sprintf("%s (%d)", strings.ToUpper(row.SectionTitle), counts[section]), row: -1})
		}
		if row.GroupTitle != "" && (first || rows[index-1].Group != row.Group) {
			lines = append(lines, inboxLine{text: "  " + present.Printable(row.GroupTitle), row: -1})
		}
		lines = append(lines, inboxLine{row: index})
	}
	if folded := m.inboxFolded(); folded > 0 {
		lines = append(lines, inboxLine{text: fmt.Sprintf("%d snoozed or settled folded away", folded), row: -1})
	}
	return lines
}

// clampInbox scrolls the list to show the selected agent, and the heading
// above it when it is the group's first.
func (m *Model) clampInbox() {
	lines := m.inboxLines(m.inboxRows())
	page, _ := m.layout(len(lines))
	m.inbox.offset = scrolledTo(lines, m.inbox.cursor, m.inbox.offset, page)
}

// oneEach is rows without the repeats a grouped inbox lists an agent under.
func oneEach(rows []present.InboxRow) []present.InboxRow {
	seen := map[string]bool{}
	return slices.DeleteFunc(slices.Clone(rows), func(row present.InboxRow) bool {
		address := core.InboxAddress(row)
		repeated := seen[address]
		seen[address] = true
		return repeated
	})
}

// updateInbox handles a key of the inbox.
func (m Model) updateInbox(msg tea.KeyPressMsg) (Model, tea.Cmd) {
	mode := m.core.Mode()
	action, bound := m.keymap.Lookup(mode, msg.String())
	if key, merged := escaped(msg); merged && !bound {
		m.core.TypeFilter(false)
		return m.updateInbox(key)
	}
	if !bound {
		if typed(&m.inbox.query, msg, mode == core.ModeInboxFilter) {
			m.reconcileInbox()
		}
		return m, nil
	}
	if m.core.Blocked(action) {
		return m, nil
	}
	row, selected := m.selectedInboxRow()
	switch action {
	case core.FilterFocus:
		m.core.TypeFilter(true)
	case core.FilterLeave:
		m.core.TypeFilter(false)
	case core.FilterBackspace:
		if backspaced(&m.inbox.query) {
			m.reconcileInbox()
		}
	case core.SelectionUp:
		m.moveInbox(m.inbox.cursor - 1)
	case core.SelectionDown:
		m.moveInbox(m.inbox.cursor + 1)
	case core.SelectionFirst:
		m.moveInbox(0)
	case core.SelectionLast:
		m.moveInbox(len(m.inboxRows()) - 1)
	case core.SessionCreate:
		return m.openCreateForm()
	case core.SessionChanges:
		if !selected {
			return m, nil
		}
		return m.openChanges(row.Agent.ID)
	case core.SessionSwitch:
		if !selected {
			return m, nil
		}
		task := m.core.OpenAgent(row)
		if task == nil {
			m.say("No session shows that agent", footerWarning)
			return m, nil
		}
		return m, run(task)
	case core.AgentCopyReply:
		return m.copyReply()
	case core.AgentReply:
		return m.openReply()
	case core.InboxSeenAll, core.InboxSettleAll:
		return m.markMatching(action)
	case core.InboxSeen, core.InboxSettle, core.InboxSnooze, core.InboxPin:
		if !selected {
			return m, nil
		}
		task, err := m.core.MarkAgent(action, row)
		if err != nil {
			m.say(sentence(err.Error()), footerWarning)
			return m, nil
		}
		return m, run(task)
	case core.InboxGroup:
		task := m.core.CycleGroup(core.ScreenInbox)
		m.reconcileInbox()
		return m, run(task)
	case core.FacetMenu:
		return m.openFacetMenu(), nil
	case core.InboxHidden:
		m.inbox.hidden = !m.inbox.hidden
		m.reconcileInbox()
	case core.InboxToggle:
		return m.openInbox()
	case core.ScreenSwitch:
		return m.openAutomations()
	case core.PreviewToggle:
		return m.togglePreview()
	case core.PreviewText:
		return m.togglePreviewText()
	case core.PreviewScrollUp:
		m.scrollPreview(1)
	case core.PreviewScrollDown:
		m.scrollPreview(-1)
	case core.HelpToggle:
		m.openHelp()
	case core.PickerClose:
		return m, tea.Quit
	}
	return m, nil
}

type bulkMarks struct {
	queued                []tea.Cmd
	pending, done, failed int
}

func (m Model) markMatching(action core.Action) (Model, tea.Cmd) {
	if m.inbox.bulk.pending != 0 {
		return m, nil
	}
	var batch bulkMarks
	for _, row := range oneEach(m.matchingInboxRows()) {
		task, err := m.core.MarkAgent(action, row)
		if err != nil {
			batch.failed++
		} else if task != nil {
			batch.queued = append(batch.queued, run(task))
		}
	}
	batch.pending = len(batch.queued)
	if batch.pending == 0 {
		if batch.failed > 0 {
			m.say("Matching agents are already being marked", footerWarning)
		} else {
			m.say("No matching agents to mark", footerNormal)
		}
		return m, nil
	}
	// Keep a large Inbox from filling the daemon connection with mark calls.
	n := min(4, batch.pending)
	start := tea.Batch(batch.queued[:n]...)
	batch.queued = batch.queued[n:]
	m.inbox.bulk = batch
	m.say(fmt.Sprintf("Marking %d…", batch.pending), footerProgress)
	return m, start
}

func (m *Model) markedOne(marked core.AgentMarked) tea.Cmd {
	if !marked.Bulk {
		m.say(markedMessage(marked))
		return nil
	}
	batch := &m.inbox.bulk
	batch.pending--
	if marked.Err != nil {
		batch.failed++
	} else {
		batch.done++
	}
	if len(batch.queued) > 0 {
		next := batch.queued[0]
		batch.queued = batch.queued[1:]
		return next
	}
	if batch.pending == 0 {
		verb := "Marked seen"
		if marked.Action == api.MarkSettle {
			verb = "Settled"
		}
		message := fmt.Sprintf("%s: %d", verb, batch.done)
		if batch.failed > 0 {
			m.say(fmt.Sprintf("%s · %d failed", message, batch.failed), footerWarning)
		} else {
			m.say(message, footerSuccess)
		}
		*batch = bulkMarks{}
	}
	return nil
}

// markedMessage says what a mark came to, in the footer.
func markedMessage(marked core.AgentMarked) (string, footerTone) {
	if marked.Err != nil {
		return failure("mark "+marked.Address, marked.Err), footerError
	}
	verbs := map[api.MarkAction]string{
		api.MarkSeen: "Marked seen", api.MarkSnooze: "Snoozed for an hour", api.MarkUnsnooze: "Snooze ended",
		api.MarkSettle: "Settled", api.MarkUnsettle: "Brought back", api.MarkPin: "Pinned", api.MarkUnpin: "Unpinned",
	}
	return verbs[marked.Action] + ": " + marked.Address, footerSuccess
}

// inboxView draws the inbox: its groups, and under them the selected agent's
// preview, as the sessions' view does.
func (m Model) inboxView(width int) tea.View {
	styles := m.activeStyles()
	rows := m.inboxRows()
	body := m.inboxLines(rows)
	page, box := m.layout(len(body))
	listWidth, previewWidth := m.columns()
	scrolled := m.inboxScrolled(body, page)
	agentWidth, sessionWidth := inboxWidths(rows, listWidth)
	if summary := m.facetSummary(core.ScreenInbox); summary != "" {
		scrolled = strings.TrimPrefix(scrolled+" · "+summary, " · ")
	}
	var second string
	if m.core.TypingFilter() || m.inbox.query != "" {
		second = m.searchLine(m.inbox.query, scrolled, width)
	} else {
		second = m.inboxSummary(width, scrolled)
	}
	lines := []string{
		styles.Header.Render(fitCell("muxsy · Inbox", width)),
		second,
		styles.Heading.Render(fitCell(" "+padCell("STATE", 7)+padCell("AGENT", agentWidth+2)+padCell("SESSION", sessionWidth+2)+"WHAT", listWidth)),
	}
	end := min(m.inbox.offset+page, len(body))
	for _, line := range body[min(m.inbox.offset, end):end] {
		if line.row < 0 {
			lines = append(lines, styles.Heading.Render(fitCell(" "+line.text, listWidth)))
			continue
		}
		rendered := m.inboxRowLine(rows[line.row], listWidth, agentWidth, sessionWidth)
		if line.row == m.inbox.cursor {
			rendered = selectedLine(rendered, styles)
		}
		lines = append(lines, rendered)
	}
	switch {
	case box > 0 && previewWidth > 0:
		// Beside the list, the box runs from the column headings down.
		lines = append(lines[:2:2], beside(lines[2:], listWidth, m.previewBox(previewWidth, box))...)
	case box > 0:
		for range page - max(end-m.inbox.offset, 1) {
			lines = append(lines, "")
		}
		lines = append(lines, m.previewBox(width, box)...)
	}
	return m.screen(lines, m.core.Mode(), width)
}

func inboxWidths(rows []present.InboxRow, width int) (agent, session int) {
	for _, row := range rows {
		session = max(session, lipgloss.Width(inboxSessionName(row)))
	}
	// Reserve the pin, state and gaps (12), and enough of WHAT to read a wait.
	available := width - 12 - 20
	agent = min(16, max(12, available-session))
	return agent, min(max(24, session), max(10, available-agent))
}

// inboxSummary counts what needs the person, and says why the inbox is empty
// when it is.
func (m Model) inboxSummary(width int, scrolled string) string {
	styles := m.activeStyles()
	counts := map[api.AttentionStatus]int{}
	for _, row := range oneEach(m.core.Inbox()) {
		if len(row.Agent.Facets[api.FacetState]) > 0 {
			counts[api.AttentionStatus(row.Agent.Facets[api.FacetState][0])]++
		}
	}
	var parts []string
	if n := counts[api.AttentionNeedsYou]; n > 0 {
		parts = append(parts, styles.Warning.Render(fmt.Sprintf("%d need you", n)))
	}
	if n := counts[api.AttentionUnread]; n > 0 {
		parts = append(parts, styles.Success.Render(fmt.Sprintf("%d unread", n)))
	}
	if n := counts[api.AttentionWorking]; n > 0 {
		parts = append(parts, styles.Filter.Render(fmt.Sprintf("%d working", n)))
	}
	left := styles.Stale.Render("  No agent needs you")
	if len(parts) > 0 {
		left = "  " + strings.Join(parts, styles.Stale.Render(" · "))
	}
	if scrolled == "" {
		return left
	}
	padding := strings.Repeat(" ", max(width-lipgloss.Width(left)-lipgloss.Width(scrolled)-1, 1))
	return left + padding + styles.Stale.Render(scrolled)
}

// inboxScrolled says how many agents are above and below the lines shown, so a
// list longer than its page is never taken for the whole of it.
func (m Model) inboxScrolled(body []inboxLine, page int) string {
	above, below := 0, 0
	for index, line := range body {
		switch {
		case line.row < 0:
		case index < m.inbox.offset:
			above++
		case index >= m.inbox.offset+page:
			below++
		}
	}
	var marks []string
	if above > 0 {
		marks = append(marks, fmt.Sprintf("↑ %d above", above))
	}
	if below > 0 {
		marks = append(marks, fmt.Sprintf("↓ %d more", below))
	}
	return strings.Join(marks, " · ")
}

func inboxSessionName(row present.InboxRow) string {
	if row.Session == nil {
		return "(no session shows it)"
	}
	return present.Printable(row.Session.Name)
}

// inboxRowLine is one agent: its pin and state, its program and address, its
// session, and what it needs.
func (m Model) inboxRowLine(row present.InboxRow, width, agentWidth, sessionWidth int) string {
	pin := "  "
	if row.Agent.Attention != nil && row.Agent.Attention.Pinned {
		pin = icons.Pinned
	}
	session := inboxSessionName(row)
	kind := present.Printable(row.Agent.Kind)
	address := core.InboxAddress(row)
	if host := present.AgentHost(row.Agent); host != api.LocalHost {
		space := agentWidth - lipgloss.Width(row.Agent.ID) - 2
		kind = fitCell(kind, max(1, space-1))
		address = fitCell(host, max(1, space-lipgloss.Width(kind))) + "/" + row.Agent.ID
	}
	agent := kind + " " + address
	what, style := m.inboxWhat(row)
	prefix := " " + pin + " " + padCell(present.Icon(row.Agent), 4) +
		padCell(agent, agentWidth) + "  " + padCell(session, sessionWidth) + "  "
	return prefix + style.Render(fitCell(what, max(width-lipgloss.Width(prefix), 1)))
}

// inboxWhat is what an agent needs, in words, with how long ago it came back,
// and the style that sets it apart.
func (m Model) inboxWhat(row present.InboxRow) (string, lipgloss.Style) {
	styles := m.activeStyles()
	attention := row.Agent.Attention
	if attention == nil {
		return present.StateText(row.Agent), styles.Stale
	}
	age := ago(m.now().Sub(attention.ReturnedAt))
	switch attention.Status {
	case api.AttentionNeedsYou:
		if attention.Reason == api.ReasonFailed {
			return "its turn failed · " + age, styles.Warning
		}
		return present.StateText(row.Agent) + " · " + age, styles.Warning
	case api.AttentionUnread:
		if attention.Reason == api.ReasonExited {
			return "exited · " + age, styles.Success
		}
		return "finished · " + age, styles.Success
	case api.AttentionWorking:
		return "working · " + age, styles.Text
	case api.AttentionSnoozed:
		return "snoozed until " + attention.SnoozedUntil.Local().Format("15:04"), styles.Stale
	case api.AttentionSettled:
		return "settled", styles.Stale
	}
	return "idle", styles.Stale
}

// ago is how long since, in the biggest unit that fits.
func ago(since time.Duration) string {
	switch {
	case since < time.Minute:
		return "now"
	case since < time.Hour:
		return fmt.Sprintf("%dm", int(since/time.Minute))
	case since < 48*time.Hour:
		return fmt.Sprintf("%dh", int(since/time.Hour))
	}
	return fmt.Sprintf("%dd", int(since/(24*time.Hour)))
}
