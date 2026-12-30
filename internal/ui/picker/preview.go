package picker

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/ui/picker/core"
	"github.com/napisani/muxsy/internal/ui/present"
)

// sessionCells are the SESSION column's text for every entry, which sizes it.
func (m Model) sessionCells(entries []core.Entry) []string {
	cells := make([]string, len(entries))
	for index, entry := range entries {
		cells[index] = m.sessionCell(entry)
	}
	return cells
}

// sessionCell is a Session's name, with its window count when it folds, or a
// window's index and name under its Session; "*" marks the window the
// Session shows.
func (m Model) sessionCell(entry core.Entry) string {
	if window := entry.Window; window != nil {
		branch := "├─"
		if entry.Last {
			branch = "└─"
		}
		cell := fmt.Sprintf("  %s %d:%s", branch, window.Index, present.Printable(present.WindowName(entry.Session.Host, *window, m.core.PaneAgents())))
		if window.Active {
			cell += " *"
		}
		return cell
	}
	session := entry.Session
	if m.core.UnknownCategory(session) {
		session.Name += " [" + present.Printable(session.Category) + "]"
	}
	switch {
	case m.core.Unfolded(session):
		return fmt.Sprintf("%s ▾%d", session.Name, len(session.Windows))
	case core.Folds(session):
		return fmt.Sprintf("%s ▸%d", session.Name, len(session.Windows))
	}
	return session.Name
}

// windowStatus is the icons of the agents in a window's panes.
func (m Model) windowStatus(entry core.Entry) string {
	return m.core.Status(api.Session{Host: entry.Session.Host, Windows: []api.Window{*entry.Window}})
}

// previewWidth is the width of the preview box's text, beside the list or
// under it.
func (m Model) previewWidth() int {
	width := m.width
	if width <= 0 {
		width = 80
	}
	if _, preview := m.columns(); preview > 0 {
		width = preview
	}
	return max(width-4, 1)
}

func (m Model) previewFacts(entry core.Entry, width, height int) []string {
	if height < 5 {
		return nil
	}
	var facts []string
	for _, fact := range present.WorkFacts(entry.Session.Metadata) {
		facts = append(facts, fitCell(fact, width))
	}
	agent, err := m.core.ReplyTarget(entry)
	if err != nil {
		return facts[:min(len(facts), height-4)]
	}
	now := m.now()
	if activity := present.Activity(agent, now); activity != "" {
		facts = append(facts, fitCell(activity, width))
	}
	if resources := present.Resources(agent.Resources, now); resources != "" {
		facts = append(facts, wrapText(resources, max(1, width), nil)...)
	}
	// Leave both borders and at least two rows for paging.
	return facts[:min(len(facts), height-4)]
}

// previewBox draws the selected row's pane in a box height rows tall: its
// screen, or its agent's last reply, at its newest lines unless paged back.
func (m Model) previewBox(width, height int) []string {
	entry, ok := m.selectedEntry()
	if !ok {
		return m.box("preview", "", nil, width, height)
	}
	body := m.previewLines(entry, max(width-4, 1))
	facts := m.previewFacts(entry, width, height)
	box := m.scrollBox(m.previewTitle(entry), body, width, height-len(facts), m.previewScroll)
	for _, line := range facts {
		box = append(box, m.activeStyles().Stale.Render(line))
	}
	return box
}

func (m Model) answerHeight() int { return max(m.height-2, 3) }

func (m Model) answerLines(answering core.Answering, width int) []string {
	if !answering.Loaded {
		return []string{m.activeStyles().Stale.Render("Reading its screen…")}
	}
	screen := strings.TrimRight(present.Colors(answering.Screen), "\n ")
	return compact(wrapText(screen, max(width-4, 1), nil))
}

func (m Model) answerBox(answering core.Answering, width, height int) []string {
	title := fmt.Sprintf("answering %s › %s %s", answering.Session, answering.Agent.Kind, present.StateText(answering.Agent))
	return m.scrollBox(title, m.answerLines(answering, width), width, height, m.answerScroll)
}

func (m Model) scrollBox(title string, body []string, width, height, scroll int) []string {
	rows := height - 2
	end := len(body) - min(scroll, max(len(body)-rows, 0))
	start := max(end-rows, 0)
	var marks []string
	if start > 0 {
		marks = append(marks, fmt.Sprintf("↑ %d more", start))
	}
	if end < len(body) {
		marks = append(marks, fmt.Sprintf("↓ %d newer", len(body)-end))
	}
	return m.box(title, strings.Join(marks, " · "), body[start:end], width, height)
}

// box draws body in a bordered box height rows tall, with title and where
// the body is scrolled to on its top border.
func (m Model) box(title, position string, body []string, width, height int) []string {
	styles := m.activeStyles()
	inner, rows := max(width-4, 1), height-2
	if position != "" {
		position = " " + position + " ─"
	}
	title = fitCell(title, max(width-6-ansi.StringWidth(position), 1))
	fill := strings.Repeat("─", max(width-5-ansi.StringWidth(title)-ansi.StringWidth(position), 0))
	lines := make([]string, 0, height)
	lines = append(lines, styles.Heading.Render("╭─ "+title+" "+fill+position+"╮"))
	side := styles.Heading.Render("│")
	for index := range rows {
		line := ""
		if index < len(body) {
			line = body[index]
		}
		line = ansi.Truncate(line, inner, "")
		padding := strings.Repeat(" ", max(inner-ansi.StringWidth(line), 0))
		// A color the pane left set must not run into the border.
		lines = append(lines, side+" "+line+"\x1b[0m"+padding+" "+side)
	}
	return append(lines, styles.Heading.Render("╰"+strings.Repeat("─", max(width-2, 0))+"╯"))
}

// previewTitle names the row, its agent, what the agent is doing, who
// started it and its labels, and what the preview shows of it.
func (m Model) previewTitle(entry core.Entry) string {
	title := m.entryName(entry)
	if agent, err := m.core.ReplyTarget(entry); err == nil {
		title += " › " + agent.Kind + " " + present.StateText(agent)
		if !agent.Since.IsZero() {
			title += " " + scanAge(agent.Since, m.now()) + " ago"
		}
		if agent.Model != "" {
			title += " · " + present.Line(agent.Model)
		}
		if agent.Effort != "" {
			title += " · effort " + present.Line(agent.Effort)
		}
		if origin := present.Origin(agent.Initiator, agent.Labels); origin != "" {
			title += " · " + origin
		}
	}
	if m.core.PreviewReply() {
		return title + " · conversation"
	}
	return title + " · terminal"
}

// entryName is a Session's name, followed by the window on a window's row.
func (m Model) entryName(entry core.Entry) string {
	name := entry.Session.Name
	if window := entry.Window; window != nil {
		name += fmt.Sprintf(" › %d:%s", window.Index, present.Printable(present.WindowName(entry.Session.Host, *window, m.core.PaneAgents())))
	}
	return name
}

// previewLines is every line of entry's latest read, width cells wide: the
// reply of the agent a reply goes to, as markdown, or the pane's screen,
// under why it shows no reply; oldest first.
func (m Model) previewLines(entry core.Entry, width int) []string {
	styles := m.activeStyles()
	preview, loaded := m.core.PreviewOf(entry)
	switch {
	case !loaded:
		return []string{styles.Stale.Render("Loading…")}
	case preview.Err != nil:
		return wrapText(failure("read the preview", preview.Err), width, styles.Error.Render)
	case preview.Agent != "" && strings.TrimSpace(preview.Reply) == "":
		return []string{styles.Stale.Render("No reply yet from " + present.Printable(preview.Agent))}
	case preview.Agent != "":
		lines := m.markdown.lines(preview.Reply, width, styles.Text)
		if preview.Problem != "" {
			// The box opens at the end of what it shows.
			lines = append(append(lines, ""), wrapText("Only the last reply: "+present.Printable(preview.Problem), width, styles.Stale.Render)...)
		}
		return lines
	}
	var notice []string
	if preview.NoAgent != nil {
		notice = []string{styles.Stale.Render(sentence(preview.NoAgent.Error()) + "; showing the terminal")}
	}
	screen := compact(strings.Split(strings.TrimRight(present.Colors(preview.Screen), "\n "), "\n"))
	return append(notice, screen...)
}

// renderReply renders the selected row's reply, once it has one to show.
func (m Model) renderReply() tea.Cmd {
	entry, ok := m.selectedEntry()
	if !ok || !m.core.PreviewShown() || !m.core.PreviewReply() {
		return nil
	}
	if preview, loaded := m.core.PreviewOf(entry); loaded && preview.Err == nil && strings.TrimSpace(preview.Reply) != "" {
		return m.markdown.render(preview.Reply, m.previewWidth(), m.activeStyles())
	}
	return nil
}

// compact keeps one of each run of blank lines: an agent pads its screen
// between the conversation and its composer, which would fill a small box.
func compact(lines []string) []string {
	kept := make([]string, 0, len(lines))
	for index, line := range lines {
		blank := strings.TrimSpace(ansi.Strip(line)) == ""
		if blank && index > 0 && strings.TrimSpace(ansi.Strip(lines[index-1])) == "" {
			continue
		}
		kept = append(kept, line)
	}
	return kept
}

// wrapText breaks text into lines width wide, each drawn with style when one
// is given.
func wrapText(text string, width int, style func(...string) string) []string {
	lines := strings.Split(ansi.Wrap(text, width, ""), "\n")
	if style != nil {
		for index, line := range lines {
			lines[index] = style(line)
		}
	}
	return lines
}

// replyBar is the open reply on the status line: who it goes to and what is
// typed, wrapped over as many rows as it needs, with why it cannot be sent on
// the right of the first.
func (m Model) replyBar(draft string, width int) []string {
	styles := m.activeStyles()
	entry, _ := m.selectedEntry()
	label := "Reply"
	if agent, err := m.core.ReplyTarget(entry); err != nil {
		label += " (" + err.Error() + ")"
	} else {
		label += " to " + agent.Kind + " in " + m.entryName(entry)
	}
	label += ": "
	label = fitCell(label, max(width-minPromptWidth, 1))
	rows := m.promptRows(styles.Filter.Render(label), draft, width, m.replyRowLimit(), true)
	refusal := m.footer
	if room := width - ansi.StringWidth(rows[0]) - ansi.StringWidth(refusal) - 1; room >= 0 && refusal != "" {
		rows[0] += strings.Repeat(" ", room+1) + styles.Warning.Render(refusal)
	}
	return append(rows, m.skillRows(width)...)
}

// replyRowLimit is the most rows the reply bar takes from the list.
func (m Model) replyRowLimit() int { return min(6, max(1, m.height/3)) }

// lastCells is the end of text that fits width cells, marked with "…" when
// its start is cut.
func lastCells(text string, width int) string {
	if ansi.StringWidth(text) <= width {
		return text
	}
	runes := []rune(text)
	for start := range runes {
		if tail := string(runes[start:]); ansi.StringWidth(tail) < width {
			return "…" + tail
		}
	}
	return ""
}

// copyReply copies the last reply of the selected row's agent.
func (m Model) copyReply() (Model, tea.Cmd) {
	entry, ok := m.selectedEntry()
	if !ok {
		return m, nil
	}
	task, err := m.core.ReadReply(entry)
	if err != nil {
		m.say(sentence(err.Error()), footerWarning)
		return m, nil
	}
	return m, run(task)
}
