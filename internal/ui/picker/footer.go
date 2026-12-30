package picker

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/ui/picker/core"
	"github.com/napisani/muxsy/internal/ui/picker/icons"
	"github.com/napisani/muxsy/internal/ui/present"
)

// statusLine is the line above the keys: an open reply or removal; else the
// latest message; else the selected row's alert and review.
func (m Model) statusLine(width int) string {
	styles := m.activeStyles()
	mode := m.core.Mode()
	switch mode {
	case core.ModeReply:
		draft, _ := m.core.Draft()
		return strings.Join(m.replyBar(draft, width), "\n")
	case core.ModeConfirm:
		return styles.Warning.Render(fitCell(m.confirmQuestion(), width))
	case core.ModeAnswer:
		if m.footer == "" {
			answering, _ := m.core.Answer()
			return styles.Filter.Render(fitCell(fmt.Sprintf("Answering %s (%s) in %s: it is %s",
				answering.Agent.ID, answering.Agent.Kind, answering.Session, present.StateText(answering.Agent)), width))
		}
	}
	if m.footer != "" {
		glyph, style := toneMark(m.footerTone, m)
		return style.Render(fitCell(glyph+m.footer, width))
	}
	if m.core.Screen() == core.ScreenAutomations {
		return styles.Warning.Render(fitCell(strings.Join(m.core.AutomationWarnings(), "; "), width))
	}
	if !mode.Listing() {
		return ""
	}
	return styles.Footer.Render(fitCell(m.rowDetail(), width))
}

// toneMark is the glyph and color a message of tone is drawn with.
func toneMark(tone footerTone, m Model) (string, lipgloss.Style) {
	styles := m.activeStyles()
	switch tone {
	case footerError:
		return "✗ ", styles.Error
	case footerWarning:
		return "⚠ ", styles.Warning
	case footerSuccess:
		return "✓ ", styles.Success
	}
	return "", styles.Text
}

// rowDetail is what the selected row carries beyond its columns: its alert
// and its review's title.
func (m Model) rowDetail() string {
	row, ok := m.selectedRow()
	if !ok {
		return ""
	}
	var details []string
	if entry, selected := m.selectedEntry(); selected {
		if panes := core.FailedPanes(entry); len(panes) > 0 {
			note := failureLabel(panes[0])
			for _, hint := range m.keymap.Hints(core.ModeNormal) {
				if hint.Action == core.SessionRecover {
					note += " · " + hint.Keys + " recover"
					break
				}
			}
			details = append(details, note)
		}
	}
	if row.Alert != "" {
		details = append(details, icons.Alert+" "+row.Alert)
	}
	if review := row.Metadata.Review; review.Found() {
		details = append(details, strings.Join(slices.DeleteFunc([]string{review.Label, reviewIndicators(review, ""), review.Title}, func(part string) bool { return part == "" }), " "))
	}
	return strings.Join(details, " · ")
}

// removalQuestion names the Session a removal would end and what goes with
// it.
func (m Model) removalQuestion(session api.Session) string {
	where := ""
	if session.Ref().Remote() {
		where = " on " + session.Host
	}
	gone := "the session"
	switch count := len(session.Windows); {
	case count == 1:
		gone = "its window"
	case count > 1:
		gone = fmt.Sprintf("its %d windows", count)
	}
	var agents []string
	for _, agent := range m.core.SessionAgents(session) {
		agents = append(agents, fmt.Sprintf("%s (%s)", agent.Kind, present.Qualified(agent.Host, agent.ID)))
	}
	if len(agents) > 0 {
		gone += " and " + strings.Join(agents, ", ")
	}
	return fmt.Sprintf("Remove %s%s? It ends %s.", session.Name, where, gone)
}

// keyLine is the keys of mode that apply now, in priority order, as many as
// fit; in normal mode, "keys" for the rest keeps the right edge.
func (m Model) keyLine(mode core.Mode, width int) string {
	styles := m.activeStyles()
	hints := m.keymap.Hints(mode)
	var help core.Hint
	right := ""
	for _, hint := range hints {
		if hint.Action == core.HelpToggle && (mode == core.ModeNormal || mode == core.ModeAutomations || mode == core.ModeInbox) {
			help = hint
			right = hint.Keys + " " + hint.Label
		}
	}
	room := width - ansi.StringWidth(right) - 1
	var parts []string
	used := 0
	for _, hint := range hints {
		if !hint.Footer || !m.applies(mode, hint.Action) {
			continue
		}
		text := strings.TrimSpace(hint.Keys + " " + hint.Label)
		gap := 0
		if used > 0 {
			gap = 2
		}
		if used+gap+ansi.StringWidth(text) > room {
			break
		}
		part := styles.Footer.Render(hint.Label)
		if hint.Keys != "" {
			part = styles.Key.Render(hint.Keys) + " " + part
		}
		parts = append(parts, part)
		used += gap + ansi.StringWidth(text)
	}
	line := strings.Join(parts, "  ")
	if right == "" {
		return line
	}
	padding := strings.Repeat(" ", max(width-used-ansi.StringWidth(right), 1))
	return line + padding + styles.Key.Render(help.Keys) + " " + styles.Footer.Render(help.Label)
}

// applies reports whether action does something for the selected row, so
// the key line shows only what works.
func (m Model) applies(mode core.Mode, action core.Action) bool {
	if action == core.SessionChanges {
		entry, ok := m.selectedEntry()
		return ok && entry.Session.Host == api.LocalHost && m.execDiff != nil && len(m.diffCommand) > 0 && paneForDiff(entry) != ""
	}
	if mode == core.ModeInbox {
		_, ok := m.selectedInboxRow()
		switch action {
		case core.SessionSwitch, core.AgentReply, core.AgentCopyReply, core.InboxSeen, core.InboxSettle, core.InboxSnooze, core.InboxPin:
			return ok
		}
		return true
	}
	if mode == core.ModeAutomations {
		automation, ok := m.selectedAutomation()
		switch action {
		case core.AutomationPause, core.AutomationRun, core.AutomationDetail:
			return ok
		case core.AutomationPrevious, core.AutomationNext:
			runs, _, _ := m.core.Runs(automation.Address)
			return ok && !m.auto.hidden && len(runs) > 1
		case core.AutomationRemove:
			return ok && automation.Source == api.SourceRuntime
		case core.PreviewScrollUp, core.PreviewScrollDown:
			return ok && !m.auto.hidden
		}
		return true
	}
	if !mode.Listing() {
		return true
	}
	entry, ok := m.selectedEntry()
	switch action {
	case core.MetadataRefresh:
		return len(m.core.Rows()) != 0
	case core.SessionSwitch, core.SessionReassignCategory:
		return ok
	case core.AgentReply, core.AgentCopyReply:
		_, err := m.core.ReplyTarget(entry)
		return ok && err == nil
	case core.WindowsToggle:
		return ok && core.Folds(entry.Session)
	case core.SessionRecover:
		return ok
	case core.SessionRemove:
		return ok && entry.Window == nil
	case core.ReviewOpen:
		return ok && entry.Session.Metadata.Review.Found()
	case core.PreviewText, core.PreviewScrollUp, core.PreviewScrollDown:
		return m.core.PreviewShown()
	}
	return true
}

// failure says what could not be done and, where muxsy knows, what to do.
func failure(doing string, err error) string {
	reason := err.Error()
	switch {
	case errors.Is(err, api.ErrNoClient):
		reason = "no terminal shows this picker; open it from a key binding in your multiplexer"
	case errors.Is(err, context.DeadlineExceeded):
		reason = "the daemon did not answer in time"
	case errors.Is(err, api.ErrSessionGone):
		reason = "the session is gone"
	case errors.Is(err, api.ErrRenamed):
		reason = "the session was renamed; the list has its new name"
	}
	return "Could not " + doing + ": " + reason
}
