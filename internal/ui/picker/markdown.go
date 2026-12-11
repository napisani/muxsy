package picker

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/glamour/v2"
	"charm.land/lipgloss/v2"

	"github.com/napisani/muxsy/internal/ui/picker/theme"
	"github.com/napisani/muxsy/internal/ui/present"
)

// markdownKept bounds the renderings kept; past it, every one goes.
const markdownKept = 16

// markdown holds agents' replies rendered for the preview, at the preview's
// width. Rendering runs off the input loop, since a long reply with code
// takes a while; until it is done the reply shows plain.
type markdown struct {
	width    int
	rendered map[string][]string
	pending  map[string]bool
}

// markdownRendered is a reply rendered width cells wide.
type markdownRendered struct {
	cache *markdown
	text  string
	width int
	lines []string
}

// lines is text as the preview shows it width cells wide: rendered, or plain
// until it is.
func (m *markdown) lines(text string, width int, style lipgloss.Style) []string {
	if lines, ok := m.rendered[text]; ok && m.width == width {
		return lines
	}
	return wrapText(present.Printable(text), width, style.Render)
}

// render renders text width cells wide in styles' colors, unless that is
// done or under way; a new width drops the renderings of the old one.
func (m *markdown) render(text string, width int, styles theme.Styles) tea.Cmd {
	if m.width != width || m.rendered == nil {
		m.width, m.rendered, m.pending = width, make(map[string][]string), make(map[string]bool)
	}
	if _, done := m.rendered[text]; done || m.pending[text] {
		return nil
	}
	m.pending[text] = true
	return func() tea.Msg {
		return markdownRendered{cache: m, text: text, width: width, lines: renderMarkdown(text, width, styles)}
	}
}

// store keeps a rendering made for the current width.
func (m *markdown) store(done markdownRendered) {
	if done.cache != m || done.width != m.width {
		return
	}
	delete(m.pending, done.text)
	if len(m.rendered) >= markdownKept {
		m.rendered = make(map[string][]string)
	}
	m.rendered[done.text] = done.lines
}

// renderMarkdown is text rendered as markdown, made as safe to draw as a
// pane capture; text that does not render is wrapped as it is.
func renderMarkdown(text string, width int, styles theme.Styles) []string {
	text = present.Printable(text)
	renderer, err := glamour.NewTermRenderer(
		glamour.WithStyles(styles.Markdown),
		glamour.WithWordWrap(width),
		glamour.WithChromaFormatter("terminal16m"),
	)
	if err != nil {
		return wrapText(text, width, styles.Text.Render)
	}
	out, err := renderer.Render(text)
	if err != nil {
		return wrapText(text, width, styles.Text.Render)
	}
	return strings.Split(strings.Trim(present.Colors(out), "\n"), "\n")
}
