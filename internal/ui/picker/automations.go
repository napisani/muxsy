package picker

import (
	"cmp"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/ui/picker/core"
	"github.com/napisani/muxsy/internal/ui/present"
)

// automationScreen is the automations screen's state, kept apart from the
// sessions' so switching back finds both as they were.
type automationScreen struct {
	// query is the screen's own filter.
	query string
	// selected is the selected automation's address, cursor its row.
	selected  string
	inspected string
	cursor    int
	// runs shows the selected automation's latest runs in the detail box,
	// hidden hides the box, and scroll is how far down it is paged.
	runs   bool
	view   string
	hidden bool
	scroll int
}

// openAutomations switches between the sessions and the automations,
// listing the automations again on the way in.
func (m Model) openAutomations() (Model, tea.Cmd) {
	if m.core.Screen() != core.ScreenAutomations && !m.core.HasAutomationHost() {
		m.say("Automations are disabled on all hosts", footerWarning)
		return m, nil
	}
	m.core.ShowScreen(core.ScreenAutomations)
	m.say("", footerNormal)
	if m.core.Screen() != core.ScreenAutomations {
		return m, nil
	}
	return m, tea.Batch(run(m.core.LoadAutomations()), m.loadRuns())
}

// shownAutomations are the automations the screen's filter shows.
func (m Model) shownAutomations() []api.Automation {
	return m.core.AutomationList(m.auto.query)
}

func (m Model) selectedAutomation() (api.Automation, bool) {
	shown := m.shownAutomations()
	if len(shown) == 0 {
		return api.Automation{}, false
	}
	return shown[min(m.auto.cursor, len(shown)-1)], true
}

// reconcileAutomation keeps the selection on the same automation as the
// list changes, else on the row under the cursor.
func (m *Model) reconcileAutomation() {
	shown := m.shownAutomations()
	for index, automation := range shown {
		if automation.Address == m.auto.selected {
			m.auto.cursor = index
			return
		}
	}
	m.auto.cursor = min(max(m.auto.cursor, 0), max(len(shown)-1, 0))
	if len(shown) > 0 {
		m.auto.selected, m.auto.inspected = shown[m.auto.cursor].Address, ""
	}
}

func (m *Model) moveAutomation(to int) tea.Cmd {
	shown := m.shownAutomations()
	if len(shown) == 0 {
		return nil
	}
	m.auto.cursor = min(max(to, 0), len(shown)-1)
	m.auto.selected, m.auto.scroll, m.auto.inspected = shown[m.auto.cursor].Address, 0, ""
	return m.loadRuns()
}

// loadRuns reads the selected automation's runs while the box shows them.
func (m Model) loadRuns() tea.Cmd {
	automation, ok := m.selectedAutomation()
	if !ok || m.core.Screen() != core.ScreenAutomations || m.auto.hidden {
		return nil
	}
	return run(m.core.LoadRuns(automation.Address, m.auto.view))
}

func (m Model) updateAutomations(msg tea.KeyPressMsg) (Model, tea.Cmd) {
	mode := m.core.Mode()
	action, bound := m.keymap.Lookup(mode, msg.String())
	if key, merged := escaped(msg); merged && !bound {
		m.core.TypeFilter(false)
		return m.updateAutomations(key)
	}
	if !bound {
		if typed(&m.auto.query, msg, mode == core.ModeAutomationFilter) {
			return m, m.moveAutomation(0)
		}
		return m, nil
	}
	if m.core.Blocked(action) {
		return m, nil
	}
	automation, selected := m.selectedAutomation()
	switch action {
	case core.SelectionUp:
		return m, m.moveAutomation(m.auto.cursor - 1)
	case core.SelectionDown:
		return m, m.moveAutomation(m.auto.cursor + 1)
	case core.SelectionFirst:
		return m, m.moveAutomation(0)
	case core.SelectionLast:
		return m, m.moveAutomation(len(m.shownAutomations()) - 1)
	case core.FilterFocus:
		m.core.TypeFilter(true)
	case core.FilterLeave:
		m.core.TypeFilter(false)
	case core.FilterBackspace:
		if backspaced(&m.auto.query) {
			return m, m.moveAutomation(0)
		}
	case core.ScreenSwitch:
		return m.openAutomations()
	case core.InboxToggle:
		return m.openInbox()
	case core.AutomationPause:
		if selected {
			return m, run(m.core.ToggleAutomation(automation))
		}
	case core.AutomationRun:
		if selected {
			m.say("Running "+automation.Address+"…", footerProgress)
			return m, run(m.core.RunAutomation(automation))
		}
	case core.AutomationRemove:
		switch {
		case !selected:
		case automation.Source == api.SourcePlugin:
			m.say(automation.Address+" is defined by a plugin: remove it there, or pause it here", footerWarning)
		case automation.Source == api.SourceConfig:
			m.say(automation.Address+" is defined in init.lua: remove it there, or pause it here", footerWarning)
		default:
			m.core.AskRemoveAutomation(automation)
			m.say("", footerNormal)
		}
	case core.AutomationPrevious, core.AutomationNext:
		runs, _, _ := m.core.Runs(automation.Address)
		if selected && !m.auto.hidden && len(runs) > 0 {
			index := m.inspectedRun(runs)
			if action == core.AutomationPrevious {
				index = max(0, index-1)
			} else {
				index = min(index+1, len(runs)-1)
			}
			m.auto.scroll, m.auto.inspected = 0, ""
			if index < len(runs)-1 {
				m.auto.inspected = runs[index].ID
			}
		}
	case core.AutomationDetail, core.AutomationWork:
		m.auto.scroll = 0
		if action == core.AutomationWork || m.auto.view == "work" {
			m.auto.inspected = ""
		}
		if action == core.AutomationWork && m.auto.view != "work" {
			m.auto.runs, m.auto.view = true, "work"
		} else {
			m.auto.runs, m.auto.view = !m.auto.runs || m.auto.view == "work", ""
		}
		return m, m.loadRuns()
	case core.PreviewToggle:
		m.auto.hidden = !m.auto.hidden
		return m, m.loadRuns()
	case core.PreviewScrollUp:
		m.auto.scroll = max(m.auto.scroll-m.detailPage(), 0)
	case core.PreviewScrollDown:
		m.auto.scroll = min(m.auto.scroll+m.detailPage(), m.detailEnd())
	case core.HelpToggle:
		m.openHelp()
	case core.PickerClose:
		return m, tea.Quit
	}
	return m, nil
}

// automationEvent shows what an automation call or notice came to.
func (m Model) automationEvent(event core.Event) (Model, tea.Cmd) {
	switch msg := event.(type) {
	case core.AutomationsChanged:
		return m, tea.Batch(m.loadRuns(), m.awaitUpdate())
	case core.AutomationsLoaded:
		if msg.Err != nil {
			m.say(failure("list the automations", msg.Err), footerError)
		}
		selected := m.auto.selected
		m.reconcileAutomation()
		if m.auto.selected != selected {
			m.auto.scroll = 0
			return m, m.loadRuns()
		}
		return m, nil
	case core.AutomationActed:
		m.say(actedText(msg))
	case core.RunsLoaded:
		selected, ok := m.selectedAutomation()
		if msg.Err != nil && ok && selected.Address == msg.Address && m.auto.runs {
			m.say(failure("read the runs of "+msg.Address, msg.Err), footerError)
		}
	}
	return m, nil
}

// actedText is what a pause, resume, run or removal came to, and its tone.
func actedText(acted core.AutomationActed) (string, footerTone) {
	switch {
	case acted.Err != nil && acted.Action == core.AutomationRun:
		return failure("run "+acted.Address, acted.Err), footerError
	case acted.Err != nil && acted.Action == core.AutomationRemove:
		return failure("remove "+acted.Address, acted.Err), footerError
	case acted.Err != nil:
		return failure("pause or resume "+acted.Address, acted.Err), footerError
	case acted.Action == core.AutomationRemove:
		return "Removed " + acted.Address, footerSuccess
	case acted.Action == core.AutomationPause && acted.Paused:
		return "Paused " + acted.Address, footerSuccess
	case acted.Action == core.AutomationPause:
		return "Resumed " + acted.Address, footerSuccess
	case acted.Run.Outcome == api.RunSkipped:
		return acted.Address + " skipped: " + acted.Run.Reason, footerWarning
	case acted.Run.Outcome == api.RunFailed:
		return acted.Address + " failed: " + acted.Run.Reason, footerError
	}
	return "Started " + acted.Address, footerSuccess
}

// automationLines is the screen above the status and key lines: the list,
// then the selected automation's detail box under it.
func (m Model) automationLines(width int) []string {
	styles := m.activeStyles()
	shown := m.shownAutomations()
	lines := []string{m.headerLine(width), m.automationFilterLine(len(shown), width)}
	page, box := m.automationLayout(shown)
	now := m.now()
	widths := automationWidths(shown, now, width)
	header := automationRow("STATE", "AUTOMATION", "SOURCE", "TRIGGER", "NEXT", "LAST", widths)
	lines = append(lines, styles.Heading.Render(fitCell(header, width)))
	loaded, err := m.core.AutomationsLoadedOnce()
	switch {
	case !loaded && err != nil:
		lines = append(lines, styles.Error.Render(fitCell("  "+failure("list the automations", err), width)))
	case !loaded:
		lines = append(lines, styles.Stale.Render("  Loading…"))
	case len(shown) == 0 && m.auto.query != "":
		lines = append(lines, "  No matching automations")
	case len(shown) == 0:
		lines = append(lines, "  No automations: add one in init.lua or with muxsy automation add")
	}
	offset := automationOffset(shown, m.auto.cursor, page)
	used := 0
	for index := offset; index < len(shown) && used < page; index++ {
		automation := shown[index]
		if page > 1 && (index == offset || shown[index-1].Host != automation.Host) {
			if used+2 > page {
				break
			}
			lines = append(lines, m.automationHeading(automation.Host, shown, width))
			used++
		}
		used++
		line := automationRow(
			stateLabel(automation),
			automation.Name,
			sourceLabel(automation.Source),
			present.Trigger(automation),
			nextText(automation, now),
			lastText(automation.LastRun, now),
			widths,
		)
		line = fitCell(line, width)
		if index == m.auto.cursor {
			line = selectedLine(line, styles)
		} else if automation.Pause != "" {
			line = styles.Stale.Render(line)
		}
		lines = append(lines, line)
	}
	if box > 0 {
		for range page - max(used, 1) {
			lines = append(lines, "")
		}
		lines = append(lines, m.automationBox(width, box)...)
	}
	return lines
}

// automationLayout splits the room between the list and the detail box, as
// layout does for the sessions.
func (m Model) automationLayout(shown []api.Automation) (page, box int) {
	rows := len(shown)
	for i, job := range shown {
		if i == 0 || job.Host != shown[i-1].Host {
			rows++
		}
	}
	page, box = m.split(rows, !m.auto.hidden)
	// Even a short terminal can fit a group heading and one job above the detail.
	if !m.auto.hidden && box == 0 && page >= minPreviewHeight+2 {
		return page - minPreviewHeight, minPreviewHeight
	}
	return page, box
}

// The first visible row needs its host heading even halfway through a group.
func automationOffset(shown []api.Automation, cursor, page int) int {
	start := min(cursor, max(len(shown)-1, 0))
	used := 2
	for start > 0 && used < page {
		used++
		if shown[start].Host != shown[start-1].Host {
			used++
		}
		if used <= page {
			start--
		}
	}
	return start
}

func (m Model) automationHeading(host string, shown []api.Automation, width int) string {
	count := 0
	for _, job := range shown {
		if job.Host == host {
			count++
		}
	}
	label := host
	if m.core.IsCurrentHost(host) {
		label = "THIS HOST · " + host
	}
	return m.activeStyles().Heading.Render(fitCell(fmt.Sprintf(" %s (%d)", label, count), width))
}

// detailPage is how far one Ctrl-D pages the detail box.
func (m Model) detailPage() int {
	_, box := m.automationLayout(m.shownAutomations())
	return max(box-3, 1)
}

// detailEnd is the furthest the detail box pages down: its last line at
// the bottom.
func (m Model) detailEnd() int {
	automation, ok := m.selectedAutomation()
	_, box := m.automationLayout(m.shownAutomations())
	if !ok || box < 3 {
		return 0
	}
	return max(len(m.detailLines(automation, m.previewWidth()))-(box-2), 0)
}

// detailLines are what the detail box shows of automation: its runs, or what
// it is.
func (m Model) detailLines(automation api.Automation, width int) []string {
	runs, loaded, err := m.core.Runs(automation.Address)
	var lines []string
	if loaded && err == nil && len(runs) > 0 {
		_, box := m.automationLayout(m.shownAutomations())
		lines = m.durationChart(runs, width, box)
	}
	if m.auto.runs {
		return append(lines, m.runLines(automation, width)...)
	}
	return append(lines, m.definitionLines(automation, width)...)
}

func (m Model) automationFilterLine(shown, width int) string {
	right := fmt.Sprintf("%d of %d automations", shown, len(m.core.AutomationList("")))
	if lipgloss.Width(right) > width/2 {
		right = ""
	}
	return m.queryLine("AUTOMATIONS", m.auto.query, m.core.TypingFilter(), right, width)
}

type automationColumns struct{ state, name, source, trigger, next, last int }

// automationWidths fits the columns to the rows; the name gives way
// first on a narrow popup.
func automationWidths(shown []api.Automation, now time.Time, width int) automationColumns {
	columns := automationColumns{
		state: len("STATE"), name: len("AUTOMATION"), source: len("Runtime"),
		trigger: len("TRIGGER"), next: len("NEXT"), last: len("LAST"),
	}
	for _, automation := range shown {
		columns.state = max(columns.state, utf8.RuneCountInString(stateLabel(automation)))
		columns.name = max(columns.name, utf8.RuneCountInString(automation.Name))
		columns.trigger = max(columns.trigger, utf8.RuneCountInString(present.Trigger(automation)))
		columns.next = max(columns.next, utf8.RuneCountInString(nextText(automation, now)))
		columns.last = max(columns.last, utf8.RuneCountInString(lastText(automation.LastRun, now)))
	}
	rest := columns.state + columns.source + columns.trigger + columns.next + columns.last + 11
	columns.name = max(min(columns.name, width-rest), 8)
	return columns
}

// automationRow lays a row out in columns, after the gap the selection bar
// takes.
func automationRow(state, name, source, trigger, next, last string, widths automationColumns) string {
	return fmt.Sprintf(
		" %s  %s  %s  %s  %s  %s",
		padCell(state, widths.state),
		padCell(name, widths.name),
		padCell(source, widths.source),
		padCell(trigger, widths.trigger),
		padCell(next, widths.next),
		fitCell(last, widths.last),
	)
}

func sourceLabel(source api.AutomationSource) string {
	switch source {
	case api.SourceConfig:
		return "Config"
	case api.SourcePlugin:
		return "Plugin"
	case api.SourceRuntime:
		return "Runtime"
	default:
		return "—"
	}
}

// stateLabel is where an automation stands, in a word or two.
func stateLabel(automation api.Automation) string {
	switch {
	case automation.LastRun != nil && !automation.LastRun.Started.IsZero() && automation.LastRun.Ended.IsZero():
		return "⟳ running"
	case automation.Pause == "":
		return "▶ on"
	case automation.Pause == api.PausedByUser:
		return "⏸ paused"
	case automation.Pause == api.PausedAtCap:
		return "⏸ at cap"
	case automation.Pause == api.PausedFailing:
		return "✗ failing"
	}
	return "◌ " + string(automation.Pause)
}

// nextText is when a scheduled automation is next due.
func nextText(automation api.Automation, now time.Time) string {
	switch due := automation.NextDue; {
	case automation.Pause != "", due.IsZero():
		return "—"
	case !due.After(now):
		return "due"
	case due.Sub(now) < 24*time.Hour:
		return "in " + scanAge(now, due)
	default:
		return due.Local().Format("Mon 15:04")
	}
}

// lastText is how the latest run came out, and how long ago it started.
func lastText(last *api.AutomationRun, now time.Time) string {
	if last == nil {
		return "never"
	}
	if last.Ended.IsZero() {
		return "running"
	}
	outcome := present.ProgramOutcome(last.Outcome)
	return outcomeMark(last.Outcome) + " " + outcome + " " + scanAge(last.Started, now) + " ago"
}

func outcomeMark(outcome api.RunOutcome) string {
	switch outcome {
	case api.RunDone:
		return "✓"
	case api.RunSkipped:
		return "⤼"
	case api.RunFailed:
		return "✗"
	}
	return "⚠"
}

// automationBox draws the selected automation's definition, or its latest
// runs, paged from the top.
func (m Model) automationBox(width, height int) []string {
	automation, ok := m.selectedAutomation()
	if !ok {
		return m.box("details", "", nil, width, height)
	}
	inner, rows := max(width-4, 1), height-2
	title := automation.Address + " · definition"
	if m.auto.runs {
		title = automation.Address + " · " + cmp.Or(m.auto.view, "runs")
	}
	all := m.detailLines(automation, inner)
	start := min(m.auto.scroll, max(len(all)-rows, 0))
	end := min(start+rows, len(all))
	var marks []string
	if start > 0 {
		marks = append(marks, fmt.Sprintf("↑ %d more", start))
	}
	if end < len(all) {
		marks = append(marks, fmt.Sprintf("↓ %d more", len(all)-end))
	}
	return m.box(title, strings.Join(marks, " · "), all[start:end], width, height)
}

// definitionLines say what an automation is: when it runs, what it does
// and how, who made it, and where it stands.
func (m Model) definitionLines(automation api.Automation, width int) []string {
	styles := m.activeStyles()
	var lines []string
	field := func(name, value string) {
		if value == "" {
			return
		}
		for index, line := range wrapText(present.Printable(value), max(width-10, 10), nil) {
			label := ""
			if index == 0 {
				label = name
			}
			lines = append(lines, styles.Heading.Render(padCell(label, 9))+" "+line)
		}
	}
	when := present.Trigger(automation)
	if next := nextText(automation, m.now()); next != "—" {
		when += " (next " + next + ")"
	}
	field("Source", sourceLabel(automation.Source))
	field("When", when)
	field("Does", present.Does(automation))
	if target := automation.Target; target != nil {
		destination, launch := targetDescription(*target)
		field("Target", destination)
		field("Agent", cmp.Or(target.Kind, "Host default"))
		field("Model", cmp.Or(target.Model, "Default"))
		field("Effort", cmp.Or(target.Effort, "Default"))
		field("Directory", target.Dir)
		field("Worktree", target.Worktree)
		field("Profile", target.Profile)
		field("Launch", launch)
	} else if automation.Run != "" {
		field("Launch", "The Lua program decides whether and how to start agents.")
	}
	if automation.CloseAfter != "" {
		field("Closes", automation.CloseAfter+" after its agent finishes")
	}
	field("Prompt", automation.Prompt)
	field("Expected", automation.Expect)
	field("Revision", automation.Revision)
	field("Time zone", automation.TimeZone)
	for _, note := range automation.SetupNotes {
		field("Setup", note)
	}
	field("Policy", fmt.Sprintf("cap %d an hour · timeout %s · missed runs: %s", automation.Cap, automation.Timeout, automation.Missed))
	field("From", creatorText(automation))
	state := "running on its trigger"
	if automation.Pause != "" {
		state = "paused (" + string(automation.Pause) + ")"
	}
	if automation.Failures > 0 {
		state += fmt.Sprintf(" · %d failures in a row", automation.Failures)
	}
	field("State", state)
	if last := automation.LastRun; last != nil {
		field("Last run", runSummary(*last, m.now()))
	}
	if automation.Run != "" && automation.Run != "function" {
		lines = append(lines, "", styles.Heading.Render("Program"))
		for _, line := range strings.Split(automation.Run, "\n") {
			lines = append(lines, "  "+present.Printable(line))
		}
	}
	return lines
}

func targetDescription(target api.AutomationTarget) (destination, launch string) {
	if target.New != "" {
		return "New session: " + target.New, "Starts a new agent each run."
	}
	destination = "Session: " + target.Session
	if target.Dir == "" {
		return destination, "Requires an existing agent (no directory set)."
	}
	return destination, "Uses the existing agent, or starts one with these settings if needed."
}

// creatorText is where an automation came from.
func creatorText(automation api.Automation) string {
	creator := automation.Creator
	switch {
	case automation.Source == api.SourceConfig:
		return "init.lua on " + automation.Host
	case automation.Source == api.SourcePlugin:
		return "plugin on " + automation.Host
	case creator.Kind == "agent":
		text := "agent " + creator.Agent
		if creator.AgentKind != "" {
			text += " (" + creator.AgentKind + ")"
		}
		if creator.Session != "" {
			text += " in " + creator.Session
		}
		return text
	case creator.Pairing != "":
		return "a person on " + creator.Pairing
	}
	return "a person"
}

// runSummary is one run in a line: how it came out, when and why.
func runSummary(run api.AutomationRun, now time.Time) string {
	text := lastText(&run, now) + " · " + run.Trigger
	if run.Reason != "" {
		text += " · " + run.Reason
	}
	return text + " · " + durationLabel(runDuration(run, now))
}

// runLines are an automation's latest runs, newest first, each with the
// muxsy functions it called.
func (m Model) runLines(automation api.Automation, width int) []string {
	styles := m.activeStyles()
	runs, loaded, err := m.core.Runs(automation.Address)
	switch {
	case err != nil:
		return []string{styles.Error.Render(failure("read the runs", err))}
	case !loaded:
		return []string{styles.Stale.Render("Loading…")}
	case len(runs) == 0:
		return []string{"No runs yet"}
	}
	var lines []string
	if m.core.WorkOverflow(automation.Address) {
		lines = append(lines, "Some unresolved work exceeded the retention limit.")
	}
	for index := len(runs) - 1; index >= 0; index-- {
		run := runs[index]
		started := run.Started.Local().Format("Mon 15:04")
		lines = append(lines, fitCell(present.Printable(started+"  "+run.ID+" "+runSummary(run, m.now())), width))
		if run.Expect != "" {
			lines = append(lines, wrapText("  Expected: "+present.Printable(run.Expect), width, nil)...)
		}
		if run.Revision != "" {
			lines = append(lines, "  Revision: "+run.Revision)
		}
		if run.AgentWork != nil {
			lines = append(lines, fitCell("  "+present.AgentWork(run.AgentWork), width))
		}
		for _, call := range run.Calls {
			text := "  " + call.Fn
			for _, part := range []string{call.Target, call.Send, call.Error} {
				if part != "" {
					text += " " + part
				}
			}
			if call.Exit != nil {
				text += fmt.Sprintf(" exit %d", *call.Exit)
			}
			lines = append(lines, styles.Footer.Render(fitCell(present.Printable(text), width)))
			if status := present.CallWork(call); status != "" {
				lines = append(lines, wrapText(present.Printable("  "+status), width, nil)...)
			}
		}
	}
	return lines
}
