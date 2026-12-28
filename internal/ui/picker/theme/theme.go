// Package theme owns every color and text style used by the picker. A Theme
// names a Palette of semantic color roles and derives the picker's styles
// from it; the view receives those styles and reads no package-level state.
package theme

import (
	"errors"
	"fmt"
	"regexp"

	"charm.land/glamour/v2/ansi"
	"charm.land/lipgloss/v2"
)

// Palette assigns a hex color to each semantic role. Selected is a background;
// every other role is a foreground. Text is body text, such as an agent's
// reply; Key marks the keys in hints and the selected row.
type Palette struct {
	Header   string
	Filter   string
	Heading  string
	Selected string
	Footer   string
	Text     string
	Key      string
	Error    string
	Success  string
	Warning  string
	Stale    string

	AgentTime   string
	InputTokens string

	PullRequestOpen   string
	PullRequestDraft  string
	PullRequestMerged string
	PullRequestClosed string

	// The ramps color successive projects, hosts and stacks, wrapping when
	// there are more items than colors.
	Projects []string
	Hosts    []string
	Stacks   []string
}

// Theme is a named Palette.
type Theme struct {
	Name string
	Palette
}

// Ramp is an ordered list of foreground styles that wraps around.
type Ramp struct{ styles []lipgloss.Style }

func newRamp(colors []string) Ramp {
	styles := make([]lipgloss.Style, len(colors))
	for index, color := range colors {
		styles[index] = lipgloss.NewStyle().Foreground(lipgloss.Color(color))
	}
	return Ramp{styles: styles}
}

func (ramp Ramp) Len() int { return len(ramp.styles) }

func (ramp Ramp) Style(index int) lipgloss.Style {
	if len(ramp.styles) == 0 {
		return lipgloss.NewStyle()
	}
	index %= len(ramp.styles)
	if index < 0 {
		index += len(ramp.styles)
	}
	return ramp.styles[index]
}

type PullRequestStyles struct {
	Open   lipgloss.Style
	Draft  lipgloss.Style
	Merged lipgloss.Style
	Closed lipgloss.Style
}

// Styles are the text styles a Theme derives for the view.
type Styles struct {
	Header      lipgloss.Style
	Filter      lipgloss.Style
	Heading     lipgloss.Style
	Selected    lipgloss.Style
	Footer      lipgloss.Style
	Text        lipgloss.Style
	Key         lipgloss.Style
	Error       lipgloss.Style
	Success     lipgloss.Style
	Warning     lipgloss.Style
	Stale       lipgloss.Style
	AgentTime   lipgloss.Style
	InputTokens lipgloss.Style
	Project     Ramp
	Host        Ramp
	Stack       Ramp
	PullRequest PullRequestStyles
	Markdown    ansi.StyleConfig
}

// Styles derives the view's styles from the Palette.
func (t Theme) Styles() Styles {
	foreground := func(color string) lipgloss.Style {
		return lipgloss.NewStyle().Foreground(lipgloss.Color(color))
	}
	palette := t.Palette
	return Styles{
		Header:   foreground(palette.Header).Bold(true),
		Filter:   foreground(palette.Filter),
		Heading:  foreground(palette.Heading),
		Selected: foreground(palette.Text).Background(lipgloss.Color(palette.Selected)).Bold(true),
		Footer:   foreground(palette.Footer),
		Text:     foreground(palette.Text),
		Key:      foreground(palette.Key).Bold(true),
		Error:    foreground(palette.Error),
		Success:  foreground(palette.Success),
		Warning:  foreground(palette.Warning),
		Stale:    foreground(palette.Stale),

		AgentTime:   foreground(palette.AgentTime),
		InputTokens: foreground(palette.InputTokens),

		Project:  newRamp(palette.Projects),
		Host:     newRamp(palette.Hosts),
		Stack:    newRamp(palette.Stacks),
		Markdown: t.markdownStyle(),
		PullRequest: PullRequestStyles{
			Open:   foreground(palette.PullRequestOpen),
			Draft:  foreground(palette.PullRequestDraft),
			Merged: foreground(palette.PullRequestMerged),
			Closed: foreground(palette.PullRequestClosed),
		},
	}
}

var hexColor = regexp.MustCompile(`^#([0-9a-fA-F]{3}|[0-9a-fA-F]{6})$`)

// Validate reports every color that is not #rgb or #rrggbb, naming its role.
// Lip Gloss renders an unparsable color as black, so a typo would otherwise
// show as an unreadable screen.
// ColorError is a theme role whose value is no hex color.
type ColorError struct{ Role, Value string }

func (e *ColorError) Error() string { return fmt.Sprintf("%s: %q is not a hex color", e.Role, e.Value) }

func (t Theme) Validate() error {
	var problems []error
	check := func(role, value string) {
		if !hexColor.MatchString(value) {
			problems = append(problems, &ColorError{Role: role, Value: value})
		}
	}
	p := t.Palette
	for _, role := range []struct{ name, value string }{
		{"Header", p.Header}, {"Filter", p.Filter}, {"Heading", p.Heading},
		{"Selected", p.Selected}, {"Footer", p.Footer}, {"Text", p.Text}, {"Key", p.Key}, {"Error", p.Error},
		{"Success", p.Success}, {"Warning", p.Warning}, {"Stale", p.Stale},
		{"AgentTime", p.AgentTime}, {"InputTokens", p.InputTokens},
		{"PullRequestOpen", p.PullRequestOpen}, {"PullRequestDraft", p.PullRequestDraft},
		{"PullRequestMerged", p.PullRequestMerged}, {"PullRequestClosed", p.PullRequestClosed},
	} {
		check(role.name, role.value)
	}
	for _, ramp := range []struct {
		name   string
		colors []string
	}{{"Projects", p.Projects}, {"Hosts", p.Hosts}, {"Stacks", p.Stacks}} {
		for index, value := range ramp.colors {
			check(fmt.Sprintf("%s[%d]", ramp.name, index), value)
		}
	}
	if len(problems) == 0 {
		return nil
	}
	return fmt.Errorf("theme %q: %w", t.Name, errors.Join(problems...))
}

const catppuccinMochaName = "catppuccin-mocha"

// CatppuccinMocha is the cooler, higher-saturation alternative to Dragon.
func CatppuccinMocha() Theme {
	return Theme{Name: catppuccinMochaName, Palette: Palette{
		Header: "#89b4fa",
		Filter: "#cba6f7",
		// Every text role is at least 4.4:1 against the base, #1e1e2e.
		Heading:  "#9399b2",
		Selected: "#34406b",
		Footer:   "#a6adc8",
		Text:     "#cdd6f4",
		Key:      "#89b4fa",
		Error:    "#f38ba8",
		Success:  "#a6e3a1",
		Warning:  "#f9e2af",
		Stale:    "#7f849c",

		AgentTime:   "#94e2d5",
		InputTokens: "#89b4fa",

		PullRequestOpen:   "#a6e3a1",
		PullRequestDraft:  "#9399b2",
		PullRequestMerged: "#cba6f7",
		PullRequestClosed: "#f38ba8",

		// Ordered to maximize perceptual contrast between adjacent colors.
		Projects: []string{
			"#f5c2e7", "#94e2d5", "#cba6f7", "#89dceb",
			"#eba0ac", "#74c7ec", "#fab387", "#89b4fa",
			"#f9e2af", "#b4befe", "#a6e3a1", "#f2cdcd",
		},
		Hosts:  []string{"#f9e2af", "#94e2d5", "#f5c2e7", "#fab387", "#89dceb", "#b4befe"},
		Stacks: []string{"#f38ba8", "#fab387", "#f9e2af", "#a6e3a1", "#94e2d5", "#89b4fa", "#cba6f7"},
	}}
}

// Builtin finds a built-in theme by name.
func Builtin(name string) (Theme, bool) {
	switch name {
	case kanagawaDragonName:
		return KanagawaDragon(), true
	case catppuccinMochaName:
		return CatppuccinMocha(), true
	default:
		return Theme{}, false
	}
}
