package picker

import (
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/napisani/muxsy/internal/ui/picker/core"
	"github.com/napisani/muxsy/internal/ui/present"
)

// sessionEntries lists rows as entries, under each row's groups when the list
// is grouped.
func (m Model) sessionEntries() []core.Entry {
	rows := m.visibleRows()
	key := m.core.Group(core.ScreenSessions)
	if key == "" {
		return m.core.Entries(rows)
	}
	var entries []core.Entry
	for _, group := range present.GroupByFacet(m.core.Facets(), rows, m.core.SessionFacets, key) {
		for _, entry := range m.core.Entries(group.Rows) {
			entry.Group, entry.GroupTitle = group.Value, group.Title
			entries = append(entries, entry)
		}
	}
	return entries
}

// sessionLines are the sessions list's lines: each group's entries under its
// heading. row is the entry's index, -1 for a heading.
func sessionLines(entries []core.Entry) []inboxLine {
	lines := make([]inboxLine, 0, len(entries))
	for index, entry := range entries {
		if entry.GroupTitle != "" && (index == 0 || entries[index-1].Group != entry.Group) {
			count := 0
			for _, other := range entries {
				if other.Window == nil && other.Group == entry.Group {
					count++
				}
			}
			lines = append(lines, inboxLine{text: fmt.Sprintf("%s (%d)", present.Printable(entry.GroupTitle), count), row: -1})
		}
		lines = append(lines, inboxLine{row: index})
	}
	return lines
}

// scrolledTo is the offset that shows the cursor's line in a page of lines,
// with the headings above it when it is its group's first.
func scrolledTo(lines []inboxLine, cursor, offset, page int) int {
	at := 0
	for index, line := range lines {
		if line.row == cursor {
			at = index
		}
	}
	want := at
	for want > 0 && lines[want-1].row < 0 && at-want+1 < page {
		want--
	}
	if want < offset {
		offset = want
	}
	if at >= offset+page {
		offset = at - page + 1
	}
	return min(max(offset, 0), max(len(lines)-page, 0))
}

// facetSummary says what filters and groups screen's list, empty for nothing.
func (m Model) facetSummary(screen core.Screen) string {
	facets := m.core.Facets()
	var parts []string
	selected := m.core.Selection(screen)
	for _, item := range m.core.FacetItems(screen) {
		// Items come in their facets' order, so the summary reads the same
		// every time.
		if item.Heading && len(selected[item.Key]) > 0 {
			values := make([]string, len(selected[item.Key]))
			for index, value := range selected[item.Key] {
				values[index] = facets.ValueTitle(item.Key, value)
			}
			parts = append(parts, item.Key+"="+strings.Join(values, ","))
		}
	}
	if group := m.core.Group(screen); group != "" {
		parts = append(parts, "by "+group)
	}
	return present.Printable(strings.Join(parts, " · "))
}

// facetChoices are the menu's lines a key can choose.
func facetChoices(items []core.FacetItem) []int {
	var choices []int
	for index, item := range items {
		if !item.Heading {
			choices = append(choices, index)
		}
	}
	return choices
}

func (m Model) openFacetMenu() Model {
	m.facetCursor = 0
	m.say("", footerNormal)
	m.core.OpenFacetMenu()
	return m
}

func (m Model) updateFacetMenu(msg tea.KeyPressMsg) (Model, tea.Cmd) {
	action, _ := m.keymap.Lookup(core.ModeFacets, msg.String())
	screen := m.core.Screen()
	items := m.core.FacetItems(screen)
	choices := facetChoices(items)
	m.facetCursor = min(max(m.facetCursor, 0), max(len(choices)-1, 0))
	var task core.Task
	switch action {
	case core.ChooserNext:
		m.facetCursor = min(m.facetCursor+1, max(len(choices)-1, 0))
	case core.ChooserPrev:
		m.facetCursor = max(m.facetCursor-1, 0)
	case core.ChooserAssign:
		if len(choices) > 0 {
			item := items[choices[m.facetCursor]]
			task = m.core.ToggleFacet(screen, item.Key, item.Value)
		}
	case core.FacetClear:
		task = m.core.ClearFacets(screen)
	case core.SessionsGroup:
		task = m.core.CycleGroup(screen)
	case core.ChooserCancel:
		m.core.CloseFacetMenu()
	}
	m.reconcileList(screen)
	return m, run(task)
}

// reconcileList keeps screen's selection after its rows changed.
func (m *Model) reconcileList(screen core.Screen) {
	if screen == core.ScreenInbox {
		m.reconcileInbox()
		return
	}
	m.reconcileSelection(m.selected)
}

func (m Model) facetMenuView(width int) []string {
	styles := m.activeStyles()
	screen := m.core.Screen()
	items := m.core.FacetItems(screen)
	choices := facetChoices(items)
	group := m.core.Group(screen)
	if group == "" {
		group = "none"
	}
	lines := []string{
		m.headerLine(width),
		styles.Filter.Render(fitCell("Filter · group by: "+group, width)),
	}
	if len(items) == 0 {
		return append(lines, styles.Stale.Render("  Nothing to filter by yet"))
	}
	cursor := -1
	if len(choices) > 0 {
		cursor = choices[min(max(m.facetCursor, 0), len(choices)-1)]
	}
	body := make([]string, len(items))
	for index, item := range items {
		title := present.Printable(item.Title)
		if item.Heading {
			body[index] = styles.Heading.Render(fitCell(" "+title, width))
			continue
		}
		box := "[ ]"
		if item.Selected {
			box = "[x]"
		}
		line := fitCell(fmt.Sprintf("   %s %s  %d", box, title, item.Count), width)
		if index == cursor {
			line = selectedLine(line, styles)
		}
		body[index] = line
	}
	page := max(m.height-chromeHeight, 1)
	offset := max(min(cursor-page/2, len(body)-page), 0)
	return append(lines, body[offset:min(offset+page, len(body))]...)
}

// labelLine is the label prompt, which takes the filter's place.
func (m Model) labelLine(width int) string {
	session, _ := m.core.Labelling()
	held := make([]string, 0, len(session.Labels))
	for key, value := range session.Labels {
		held = append(held, key+"="+value)
	}
	slices.Sort(held)
	prompt := fmt.Sprintf("Label %s [%s]  key=value, key= removes: %s▌", session.Name, strings.Join(held, " "), m.labelText)
	return m.activeStyles().Filter.Render(fitCell(present.Printable(prompt), max(width, lipgloss.Width("▌"))))
}

func (m Model) updateLabel(msg tea.KeyPressMsg) (Model, tea.Cmd) {
	action, bound := m.keymap.Lookup(core.ModeLabel, msg.String())
	if !bound {
		typed(&m.labelText, msg, true)
		return m, nil
	}
	switch action {
	case core.FormBackspace:
		backspaced(&m.labelText)
	case core.FormCancel:
		m.core.CloseLabels()
	case core.FormSubmit:
		session, _ := m.core.Labelling()
		m.core.CloseLabels()
		if m.labelText != "" {
			return m, run(m.core.SetLabel(session, m.labelText))
		}
	}
	return m, nil
}
