package picker

import (
	"fmt"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/ui/picker/core"
	"github.com/napisani/muxsy/internal/ui/picker/icons"
	"github.com/napisani/muxsy/internal/ui/picker/theme"
	"github.com/napisani/muxsy/internal/ui/present"
)

// defaultStyles is built once because View runs every frame.
var defaultStyles = theme.KanagawaDragon().Styles()

// activeStyles falls back to Kanagawa Dragon so a Model needs no setup.
func (m Model) activeStyles() theme.Styles {
	if m.styles == nil {
		return defaultStyles
	}
	return *m.styles
}

func (m Model) View() tea.View {
	width := m.width
	if width <= 0 {
		width = 80
	}
	if m.recovery != nil {
		return m.recoveryView(width)
	}
	if m.diffChoice != nil {
		return m.comparisonView(width)
	}
	if m.createNotice != nil {
		return m.createNoticeView(width)
	}
	switch m.core.Mode() {
	case core.ModeCreateForm:
		return m.screen(m.createFormLines(width), core.ModeCreateForm, width)
	case core.ModeForkForm:
		return m.screen(m.forkFormLines(width), core.ModeForkForm, width)
	case core.ModeHelp:
		return m.screen(append([]string{m.headerLine(width)}, m.helpView(width)...), core.ModeHelp, width)
	case core.ModeFacets:
		return m.screen(m.facetMenuView(width), core.ModeFacets, width)
	case core.ModeAnswer:
		answering, _ := m.core.Answer()
		return m.screen(m.answerBox(answering, width, m.answerHeight()), core.ModeAnswer, width)
	}
	switch m.core.Screen() {
	case core.ScreenInbox:
		return m.inboxView(width)
	case core.ScreenAutomations:
		return m.screen(m.automationLines(width), m.core.Mode(), width)
	case core.ScreenSessions:
	}
	styles := m.activeStyles()
	visible := m.visibleRows()
	projectStyles := projectStyleAssignments(m.core.Rows(), styles)
	stackMarks := stackMarkAssignments(m.core.Rows(), styles)
	hostStyles := m.hostStyleAssignments(styles)
	now := m.now()
	// The category chooser takes the filter's place, under the tabs it moves
	// a session between.
	second := m.filterLine(len(visible), width)
	switch m.core.Mode() {
	case core.ModeCategoryChooser:
		second = m.categoryChooser(width)
	case core.ModeLabel:
		second = m.labelLine(width)
	}
	lines := []string{m.headerLine(width), second}

	entries := m.entries()
	body := sessionLines(entries)
	page, box := m.layout(len(body))
	listWidth, previewWidth := m.columns()
	jumpWidth := 6
	stateWidth := m.stateColumnWidth(visible)
	hostWidth := 0
	if len(hostStyles) > 0 {
		hostWidth = hostColumnWidth(visible, now)
	}
	sessionWidth, projectWidth, reviewWidth, hostWidth := tableWidths(m.sessionCells(entries), visible, m.workMarks(visible), listWidth, stateWidth, jumpWidth, hostWidth)
	widths := columnWidths{state: stateWidth, jump: jumpWidth, host: hostWidth, session: sessionWidth, project: projectWidth, review: reviewWidth, total: listWidth}
	lines = append(lines, styles.Heading.Render(renderColumnsWithReview("", "STATE", "JUMP", "HOST", "SESSION", "PROJECT", "REVIEW", widths)))

	if len(entries) == 0 {
		lines = append(lines, fitCell("  No matching sessions", listWidth))
	}
	end := min(m.offset+page, len(body))
	for _, listed := range body[min(m.offset, end):end] {
		if listed.row < 0 {
			lines = append(lines, styles.Heading.Render(fitCell(" "+listed.text, listWidth)))
			continue
		}
		entry := entries[listed.row]
		selected := entry.Key() == m.selected && entry.Group == m.selectedGroup
		marker := ""
		if entry.Window != nil {
			line := renderColumnsWithReview(marker, m.windowStatus(entry), "", "", m.sessionCell(entry), "", "", widths)
			if selected {
				line = selectedLine(line, styles)
			}
			lines = append(lines, line)
			continue
		}
		row := entry.Session
		status := m.displayStatus(row)
		review := row.Metadata.Review
		mark, marked := stackMarks[core.StackKeyOf(row.Metadata.Project, review)]
		label := reviewDisplay(review, mark.shape, m.workMark(row))
		hostText := hostCell(row, now)
		line := renderColumnsWithReview(marker, status, m.core.Tag(row.Ref()), hostText, m.sessionCell(entry), row.Metadata.Project, label, widths)
		if row.Freshness == api.Stale {
			if selected {
				line = selectedLine(" "+styles.Stale.Render(line[1:]), styles)
			} else {
				line = styles.Stale.Render(line)
			}
			lines = append(lines, line)
			continue
		}
		if style, ok := hostStyles[row.Host]; ok && hostWidth > 0 {
			line = colorFirstCell(line, hostText, hostWidth, style)
		}
		if style, ok := projectStyles[row.Metadata.Project]; ok {
			line = colorCell(line, row.Metadata.Project, projectWidth, style)
		}
		line = colorCell(line, label, reviewWidth, reviewStyle(review, styles))
		if marked {
			line = colorStackMark(line, mark, core.StackFraction(review), reviewStyle(review, styles))
		}
		if work := m.workMark(row); work != "" {
			line = colorCell(line, work, lipgloss.Width(work), styles.Warning)
		}
		if indicator, style := checkIndicator(row.Metadata.Review.Checks, styles); indicator != "" {
			line = colorCell(line, indicator, lipgloss.Width(indicator), style)
		}
		if indicator, style := verdictIndicator(row.Metadata.Review.Verdict, styles); indicator != "" {
			line = colorCell(line, indicator, lipgloss.Width(indicator), style)
		}
		if selected {
			line = selectedLine(line, styles)
		}
		lines = append(lines, line)
	}
	switch {
	case box > 0 && previewWidth > 0:
		// Beside the table, the box runs from the column headings down.
		lines = append(lines[:2:2], beside(lines[2:], listWidth, m.previewBox(previewWidth, box))...)
	case box > 0:
		// The box sits right under the list, as tall as the rows left.
		for range page - max(end-m.offset, 1) {
			lines = append(lines, "")
		}
		lines = append(lines, m.previewBox(width, box)...)
	}

	return m.screen(lines, m.core.Mode(), width)
}

// screen puts the status line and the key line under lines, at the foot of
// the popup so they never move.
func (m Model) screen(lines []string, mode core.Mode, width int) tea.View {
	status := m.statusLine(width)
	for len(lines) < m.height-1-strings.Count(status, "\n")-1 {
		lines = append(lines, "")
	}
	lines = append(lines, status, m.keyLine(mode, width))
	view := tea.NewView(strings.Join(lines, "\n"))
	view.AltScreen = true
	return view
}

// selectedLine marks the selected row with a bar in the key color as well as
// the band, so the selection shows without color too.
func selectedLine(line string, styles theme.Styles) string {
	_, rest, _ := strings.Cut(line, " ")
	return styles.Key.Render("▌") + styles.Selected.Render(rest)
}

// headerLine sums up every host: its sessions, agents and the links that are
// down; the category tabs take its right edge.
func (m Model) headerLine(width int) string {
	styles := m.activeStyles()
	tabs, tabsWidth := m.categoryTabs()
	// The tabs give way before the summary does, on a narrow popup.
	if tabsWidth > width/2 {
		tabs, tabsWidth = "", 0
	}
	summary := fitCell(m.summary(), max(width-tabsWidth-1, 1))
	padding := strings.Repeat(" ", max(width-lipgloss.Width(summary)-tabsWidth, 0))
	return styles.Header.Render(summary) + padding + tabs
}

func (m Model) summary() string {
	parts := []string{"muxsy", plural(len(m.core.Rows()), "session")}
	agents, waiting := 0, 0
	for _, agent := range m.core.Agents() {
		if agent.State == api.AgentExited {
			continue
		}
		if agent.State.Asking() {
			waiting++
		}
		agents++
	}
	if agents > 0 {
		text := plural(agents, "agent")
		if waiting > 0 {
			text += fmt.Sprintf(", %d waiting", waiting)
		}
		parts = append(parts, text)
	}
	now := m.now()
	for _, state := range m.core.HostStates() {
		switch {
		case state.Err != "":
			parts = append(parts, state.Name+" unreachable")
		case state.Freshness == api.Stale:
			parts = append(parts, state.Name+" stale "+scanAge(state.ScannedAt, now))
		case state.Freshness == api.Stored:
			parts = append(parts, state.Name+" connecting")
		}
	}
	return strings.Join(parts, " · ")
}

func plural(count int, noun string) string {
	if count == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", count, noun)
}

// categoryTabs are the categories, the shown one marked, and their width;
// none when there is only the default one.
func (m Model) categoryTabs() (string, int) {
	categories := m.core.Tabs()
	if len(categories) < 2 {
		return "", 0
	}
	styles := m.activeStyles()
	tabs := make([]string, len(categories))
	width := 0
	for index, category := range categories {
		tab := " " + category + " "
		width += lipgloss.Width(tab)
		if category == m.core.ActiveCategory() {
			tabs[index] = styles.Selected.Render(tab)
		} else {
			tabs[index] = styles.Heading.Render(tab)
		}
	}
	return strings.Join(tabs, ""), width
}

// filterLine is the filter, with how many sessions it shows and the sort on
// the right.
func (m Model) filterLine(shown, width int) string {
	right := fmt.Sprintf("%d of %d · sort: %s", shown, len(m.core.CategoryRows()), m.core.SortOrder().Label())
	// A filter in force is never hidden; the sort, then the count, give way.
	if summary := m.facetSummary(core.ScreenSessions); summary != "" {
		right = summary + " · " + right
		if lipgloss.Width(right) > width*2/3 {
			right = fitCell(summary, width*2/3)
		}
	} else if lipgloss.Width(right) > width/2 {
		right = ""
	}
	return m.searchLine(m.query, right, width)
}

func (m Model) searchLine(query, right string, width int) string {
	typing := m.core.TypingFilter()
	label := ""
	if !typing {
		label = "NORMAL"
	}
	return m.queryLine(label, query, typing, right, width)
}

// queryLine is a filter line: the mode's label, the query with a cursor
// while typing into it, and right at the right edge.
func (m Model) queryLine(label, query string, typing bool, right string, width int) string {
	styles := m.activeStyles()
	filter := "/ " + query
	if typing {
		filter += "▌"
	}
	if label != "" {
		filter = label + "  " + filter
	}
	left := fitCell(filter, max(width-lipgloss.Width(right)-1, 1))
	padding := strings.Repeat(" ", max(width-lipgloss.Width(left)-lipgloss.Width(right), 1))
	return styles.Filter.Render(left) + padding + styles.Footer.Render(right)
}

// categoryChooser asks which category the session goes to.
func (m Model) categoryChooser(width int) string {
	styles := m.activeStyles()
	choice, _ := m.core.Choice()
	prompt := "Move " + choice.Session.Name + " to "
	parts := []string{styles.Text.Render(prompt)}
	used := lipgloss.Width(prompt)
	for index, category := range m.core.Categories() {
		tab := " " + category + " "
		used += lipgloss.Width(tab)
		if used > width {
			break
		}
		if index == choice.Index {
			parts = append(parts, styles.Selected.Render(tab))
		} else {
			parts = append(parts, styles.Heading.Render(tab))
		}
	}
	return strings.Join(parts, "")
}

func tableWidths(cells []string, rows []api.Session, marks []string, terminalWidth, stateWidth, jumpWidth, hostWidth int) (sessionWidth, projectWidth, reviewWidth, host int) {
	sessionWidth, projectWidth, reviewWidth = lipgloss.Width("SESSION"), lipgloss.Width("PROJECT"), lipgloss.Width("REVIEW")
	for _, cell := range cells {
		sessionWidth = max(sessionWidth, lipgloss.Width(cell))
	}
	for index, row := range rows {
		if width := lipgloss.Width(row.Metadata.Project); width > projectWidth {
			projectWidth = width
		}
		// Every stack shape is one cell wide, like the generic icon.
		if width := lipgloss.Width(reviewDisplay(row.Metadata.Review, "", marks[index])); width > reviewWidth {
			reviewWidth = width
		}
	}
	// Metadata never gets a wider column than the longest Session name.
	if projectWidth > sessionWidth {
		projectWidth = sessionWidth
	}
	if reviewWidth > sessionWidth {
		reviewWidth = sessionWidth
	}
	available := terminalWidth - stateWidth - jumpWidth - reviewWidth - 6
	if hostWidth > 0 {
		available--
	}
	// Keep a recognizable fragment of each label, sharing spare space.
	metadata := max(available-sessionWidth, 0)
	host = min(hostWidth, max(4, metadata/2, metadata-projectWidth))
	projectWidth = min(projectWidth, max(4, metadata-host))
	sessionWidth = min(sessionWidth, max(1, available-host-projectWidth))
	return
}

func (m Model) stateColumnWidth(rows []api.Session) int {
	width := lipgloss.Width("STATE")
	for _, row := range rows {
		status := m.displayStatus(row)
		if candidate := lipgloss.Width(status); candidate > width {
			width = candidate
		}
	}
	if width > 16 {
		return 16
	}
	return width
}

func (m Model) displayStatus(row api.Session) string {
	if _, isRemoving := m.core.Removing()[row.Ref()]; isRemoving {
		return icons.Removing
	}
	status := m.core.Status(row)
	if row.Alert == "" && len(core.FailedPanes(core.Entry{Session: row})) == 0 {
		return status
	}
	if status == "" {
		return icons.Alert
	}
	return icons.Alert + " " + status
}

// reviewDisplay shows the stack family's shape beside the position, or the
// generic stack icon when shape is empty, and work after it.
func reviewDisplay(review api.LineReview, shape, work string) string {
	if !review.Found() {
		return work
	}
	parts := []string{reviewIcon(review) + " " + review.Label}
	if indicators := reviewIndicators(review, shape); indicators != "" {
		parts = append(parts, indicators)
	}
	if work != "" {
		parts = append(parts, work)
	}
	return strings.Join(parts, " ")
}

// workMark marks work only row's checkout has, as the commits not pushed and
// the files edited.
func (m Model) workMark(row api.Session) string {
	if len(present.MarkedWork(row.Metadata.Work, m.core.SessionAgents(row))) == 0 {
		return ""
	}
	var parts []string
	if ahead := row.Metadata.Work.Ahead; ahead > 0 {
		parts = append(parts, fmt.Sprintf("↑%d", ahead))
	}
	if edits := row.Metadata.Work.Uncommitted; edits > 0 {
		parts = append(parts, fmt.Sprintf("±%d", edits))
	}
	return strings.Join(parts, " ")
}

func (m Model) workMarks(rows []api.Session) []string {
	marks := make([]string, len(rows))
	for index, row := range rows {
		marks[index] = m.workMark(row)
	}
	return marks
}

func reviewIndicators(review api.LineReview, shape string) string {
	indicators := make([]string, 0, 3)
	if indicator := stackIndicator(review, shape); indicator != "" {
		indicators = append(indicators, indicator)
	}
	// Only the indicator text is used, so no styles are passed.
	if indicator, _ := checkIndicator(review.Checks, theme.Styles{}); indicator != "" {
		indicators = append(indicators, indicator)
	}
	if indicator, _ := verdictIndicator(review.Verdict, theme.Styles{}); indicator != "" {
		indicators = append(indicators, indicator)
	}
	return strings.Join(indicators, " ")
}

func reviewStyle(review api.LineReview, styles theme.Styles) lipgloss.Style {
	switch review.State {
	case api.ReviewDraft:
		return styles.Review.Draft
	case api.ReviewMerged:
		return styles.Review.Merged
	case api.ReviewClosed:
		return styles.Review.Closed
	default:
		return styles.Review.Open
	}
}

func colorCell(line, value string, width int, style lipgloss.Style) string {
	visible := fitCell(value, width)
	if visible == "" {
		return line
	}
	index := strings.LastIndex(line, visible)
	if index < 0 {
		return line
	}
	return line[:index] + style.Render(visible) + line[index+len(visible):]
}

func stackIndicator(review api.LineReview, shape string) string {
	fraction := core.StackFraction(review)
	if fraction == "" {
		return ""
	}
	if shape == "" {
		shape = icons.Stack
	}
	return shape + " " + fraction
}

type stackMark struct {
	shape string
	style lipgloss.Style
}

// stackMarkAssignments turns the core's Stack slots into this theme's shapes
// and colors.
func stackMarkAssignments(rows []api.Session, styles theme.Styles) map[core.StackKey]stackMark {
	shapes := icons.StackShapes()
	slots := core.AssignStacks(rows, len(shapes), styles.Stack.Len())
	marks := make(map[core.StackKey]stackMark, len(slots))
	for key, slot := range slots {
		marks[key] = stackMark{shape: shapes[slot.Shape], style: styles.Stack.Style(slot.Color)}
	}
	return marks
}

// colorStackMark colors the shape alone; the fraction keeps the review's color.
func colorStackMark(line string, mark stackMark, fraction string, prStyle lipgloss.Style) string {
	segment := mark.shape + " " + fraction
	index := strings.LastIndex(line, segment)
	if index < 0 {
		return line
	}
	return line[:index] + mark.style.Render(mark.shape) + prStyle.Render(" "+fraction) + line[index+len(segment):]
}

func checkIndicator(status api.Checks, styles theme.Styles) (string, lipgloss.Style) {
	switch status {
	case api.ChecksPassing:
		return icons.ChecksPassing, styles.Success
	case api.ChecksFailing:
		return icons.ChecksFailing, styles.Error
	case api.ChecksPending:
		return icons.ChecksPending, styles.Warning
	default:
		return "", lipgloss.NewStyle()
	}
}

func verdictIndicator(status api.Verdict, styles theme.Styles) (string, lipgloss.Style) {
	switch status {
	case api.VerdictApproved:
		return icons.ReviewApproved, styles.Success
	case api.VerdictChangesRequested:
		return icons.ReviewChangesRequested, styles.Error
	case api.VerdictNeeded:
		return icons.ReviewRequired, styles.Warning
	default:
		return "", lipgloss.NewStyle()
	}
}

func projectStyleAssignments(rows []api.Session, styles theme.Styles) map[string]lipgloss.Style {
	projects := make(map[string]struct{})
	for _, row := range rows {
		if row.Metadata.Project != "" {
			projects[row.Metadata.Project] = struct{}{}
		}
	}
	names := make([]string, 0, len(projects))
	for project := range projects {
		names = append(names, project)
	}
	sort.Strings(names)

	assignments := make(map[string]lipgloss.Style, len(names))
	paletteSize := styles.Project.Len()
	if paletteSize == 0 {
		return assignments
	}
	for index, project := range names {
		assignments[project] = styles.Project.Style(index)
	}
	return assignments
}

func reviewIcon(review api.LineReview) string {
	switch review.State {
	case api.ReviewDraft:
		return icons.ReviewDraft
	case api.ReviewMerged:
		return icons.ReviewMerged
	case api.ReviewClosed:
		return icons.ReviewClosed
	default:
		return icons.ReviewOpen
	}
}

type columnWidths struct {
	state, jump, host, session, project, review, total int
}

// renderColumnsWithReview omits the HOST column when its width is zero.
func renderColumnsWithReview(marker, state, tag, hostText, name, project, review string, widths columnWidths) string {
	line := padCell(marker, 1) + " " + padCell(state, widths.state) + " " + padCell(tag, widths.jump) + " "
	if widths.host > 0 {
		line += padCell(hostText, widths.host) + " "
	}
	line += padCell(name, widths.session) + " " + padCell(project, widths.project) + " " + padCell(review, widths.review)
	return fitCell(line, widths.total)
}

// hostCell is empty for local rows. Remote rows not read during this launch
// show how long ago their Host last answered.
func hostCell(row api.Session, now time.Time) string {
	if !row.Ref().Remote() {
		return ""
	}
	if row.Freshness == api.Live {
		return string(row.Host)
	}
	return string(row.Host) + " " + scanAge(row.ScannedAt, now)
}

func scanAge(scannedAt, now time.Time) string {
	if scannedAt.IsZero() {
		return "?"
	}
	age := now.Sub(scannedAt)
	switch {
	case age < time.Minute:
		return "<1m"
	case age < time.Hour:
		return fmt.Sprintf("%dm", int(age.Minutes()))
	case age < 48*time.Hour:
		return fmt.Sprintf("%dh", int(age.Hours()))
	default:
		return fmt.Sprintf("%dd", int(age.Hours()/24))
	}
}

func hostColumnWidth(rows []api.Session, now time.Time) int {
	width := lipgloss.Width("HOST")
	for _, row := range rows {
		if candidate := lipgloss.Width(hostCell(row, now)); candidate > width {
			width = candidate
		}
	}
	if width > 20 {
		return 20
	}
	return width
}

// hostStyleAssignments colors each remote Host, in configuration order. It is
// empty when the picker knows of no remote Host.
func (m Model) hostStyleAssignments(styles theme.Styles) map[string]lipgloss.Style {
	var names []string
	seen := make(map[string]bool)
	add := func(name string) {
		if name != api.LocalHost && !seen[name] {
			seen[name] = true
			names = append(names, name)
		}
	}
	for _, state := range m.core.HostStates() {
		add(state.Name)
	}
	for _, row := range m.core.Rows() {
		add(row.Host)
	}
	assignments := make(map[string]lipgloss.Style, len(names))
	for index, name := range names {
		assignments[name] = styles.Host.Style(index)
	}
	return assignments
}

// colorFirstCell styles a column that precedes the SESSION column, so its text
// is found before any session name that repeats it.
func colorFirstCell(line, value string, width int, style lipgloss.Style) string {
	visible := fitCell(value, width)
	if visible == "" {
		return line
	}
	index := strings.Index(line, visible)
	if index < 0 {
		return line
	}
	return line[:index] + style.Render(visible) + line[index+len(visible):]
}

func renderColumns(marker, state, tag, name string, stateWidth, jumpWidth, sessionWidth, totalWidth int) string {
	line := padCell(marker, 1) + " " + padCell(state, stateWidth) + " " + padCell(tag, jumpWidth) + " " + fitCell(name, sessionWidth)
	return fitCell(line, totalWidth)
}

func joinEdges(left, right string, width int) string {
	space := width - lipgloss.Width(left) - lipgloss.Width(right)
	if space < 1 {
		return fitCell(left, width)
	}
	return left + strings.Repeat(" ", space) + right
}

func padCell(value string, width int) string {
	value = fitCell(value, width)
	padding := width - lipgloss.Width(value)
	if padding > 0 {
		value += strings.Repeat(" ", padding)
	}
	return value
}

func fitCell(value string, width int) string {
	if width <= 0 {
		return ""
	}
	if lipgloss.Width(value) <= width {
		return value
	}
	if width == 1 {
		return "…"
	}
	var result strings.Builder
	for _, r := range value {
		candidate := result.String() + string(r)
		if lipgloss.Width(candidate)+1 > width {
			break
		}
		result.WriteRune(r)
	}
	return result.String() + "…"
}
