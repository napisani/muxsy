package picker

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/glamour/v2"
	"charm.land/glamour/v2/ansi"
	glamourstyles "charm.land/glamour/v2/styles"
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
	text  string
	width int
	lines []string
}

// lines is text as the preview shows it width cells wide: rendered, or plain
// until it is.
func (m *markdown) lines(text string, width int) []string {
	if lines, ok := m.rendered[text]; ok && m.width == width {
		return lines
	}
	return wrapText(present.Printable(text), width, nil)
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
	style := markdownStyle(styles)
	return func() tea.Msg {
		return markdownRendered{text: text, width: width, lines: renderMarkdown(text, width, style)}
	}
}

// store keeps a rendering made for the current width.
func (m *markdown) store(done markdownRendered) {
	delete(m.pending, done.text)
	if done.width != m.width {
		return
	}
	if len(m.rendered) >= markdownKept {
		m.rendered = make(map[string][]string)
	}
	m.rendered[done.text] = done.lines
}

// renderMarkdown is text rendered as markdown, made as safe to draw as a
// pane capture; text that does not render is wrapped as it is.
func renderMarkdown(text string, width int, style ansi.StyleConfig) []string {
	text = present.Printable(text)
	renderer, err := glamour.NewTermRenderer(glamour.WithStyles(style), glamour.WithWordWrap(width))
	if err != nil {
		return wrapText(text, width, nil)
	}
	out, err := renderer.Render(text)
	if err != nil {
		return wrapText(text, width, nil)
	}
	return strings.Split(strings.Trim(present.Colors(out), "\n"), "\n")
}

// markdownStyle is Glamour's dark style in the theme's colors, without the
// margins and blank lines it puts around a document, which a box has.
func markdownStyle(styles theme.Styles) ansi.StyleConfig {
	style := glamourstyles.DarkStyleConfig
	text, accent, muted := hex(styles.Text), hex(styles.Key), hex(styles.Heading)
	zero := uint(0)
	style.Document = ansi.StyleBlock{StylePrimitive: ansi.StylePrimitive{Color: &text}, Margin: &zero}
	style.Heading.Color = &accent
	// Headings are told apart by color and weight; the "##" marks Glamour
	// keeps would spend a narrow box's columns.
	for _, heading := range []*ansi.StyleBlock{&style.H1, &style.H2, &style.H3, &style.H4, &style.H5, &style.H6} {
		*heading = ansi.StyleBlock{StylePrimitive: ansi.StylePrimitive{Bold: style.Heading.Bold}}
	}
	style.BlockQuote.Color = &muted
	style.HorizontalRule.Color = &muted
	style.Link.Color = &accent
	style.LinkText.Color = &accent
	inlineCode := hex(styles.Filter)
	style.Code.Color = &inlineCode
	style.Code.BackgroundColor = nil

	style.CodeBlock.Margin = &zero
	// Glamour prefers its embedded Chroma palette over a named theme.
	style.CodeBlock.Chroma = nil
	style.CodeBlock.Theme = "catppuccin-mocha"
	return style
}

// hex is a style's foreground as "#rrggbb", the form Glamour takes; empty,
// which Glamour leaves uncolored, when the style sets none.
func hex(style lipgloss.Style) string {
	foreground := style.GetForeground()
	if _, none := foreground.(lipgloss.NoColor); none || foreground == nil {
		return ""
	}
	r, g, b, _ := foreground.RGBA()
	return fmt.Sprintf("#%02x%02x%02x", r>>8, g>>8, b>>8)
}
