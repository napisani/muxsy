package picker

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/napisani/muxsy/internal/ui/present"
)

// minPromptWidth is the least width the text of a prompt is wrapped to, so a
// long label cannot squeeze it to nothing.
const minPromptWidth = 10

// promptRows draws a prompt, the text of a reply or of a new Session's first
// message, for both to look and wrap alike. The text starts after prefix, is
// wrapped at word ends to fit width, and ends in the cursor when cursor is
// set; the rows after
// the first are indented under the text. Of more than maxRows, the last
// show, so the cursor does.
func (m Model) promptRows(prefix, text string, width, maxRows int, cursor bool) []string {
	styles := m.activeStyles()
	indent := strings.Repeat(" ", lipgloss.Width(prefix))
	room := max(width-lipgloss.Width(prefix), minPromptWidth)
	// The cursor is wrapped with the text, so it moves to the next row
	// when the last word fills one.
	shown := present.Printable(text)
	if cursor {
		shown += "▌"
	}
	rows := strings.Split(ansi.Wrap(shown, room, ""), "\n")
	rows = rows[max(len(rows)-max(maxRows, 1), 0):]
	for index, row := range rows {
		lead := indent
		if index == 0 {
			lead = prefix
		}
		rows[index] = lead + styles.Filter.Render(row)
	}
	return rows
}

func (m Model) skillRows(width int) []string {
	matches, selected, note := m.core.SkillSuggestions()
	styles := m.activeStyles()
	if note != "" {
		return []string{styles.Stale.Render(fitCell("  "+note, width))}
	}
	if len(matches) == 0 {
		return nil
	}
	rows := []string{styles.Stale.Render(fitCell("  Skills · ↑ ↓ choose · Tab inserts · Esc dismisses", width))}
	for i, skill := range matches {
		marker := "    "
		if i == selected {
			marker = "  › "
		}
		name := present.Printable(skill.Name)
		if skill.Description != "" {
			name += " — " + strings.Join(strings.Fields(present.Printable(skill.Description)), " ")
		}
		row := fitCell(marker+name, width)
		if i == selected {
			row = styles.Selected.Render(row)
		}
		rows = append(rows, row)
	}
	return rows
}
