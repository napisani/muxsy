package theme

import (
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
	"testing"

	"charm.land/lipgloss/v2"
)

func mochaStyles() Styles { return CatppuccinMocha().Styles() }

func TestCatppuccinMochaProjectRampIsDistinctAndOrdered(t *testing.T) {
	styles := mochaStyles()
	wantOrder := []any{
		lipgloss.Color("#f5c2e7"), lipgloss.Color("#94e2d5"),
		lipgloss.Color("#cba6f7"), lipgloss.Color("#89dceb"),
		lipgloss.Color("#eba0ac"), lipgloss.Color("#74c7ec"),
		lipgloss.Color("#fab387"), lipgloss.Color("#89b4fa"),
		lipgloss.Color("#f9e2af"), lipgloss.Color("#b4befe"),
		lipgloss.Color("#a6e3a1"), lipgloss.Color("#f2cdcd"),
	}
	if styles.Project.Len() != len(wantOrder) {
		t.Fatalf("project ramp has %d colors, want %d", styles.Project.Len(), len(wantOrder))
	}
	for index, want := range wantOrder {
		if got := styles.Project.Style(index).GetForeground(); !reflect.DeepEqual(got, want) {
			t.Fatalf("project color %d=%v want=%v", index, got, want)
		}
	}
	for left := 0; left < styles.Project.Len(); left++ {
		for right := left + 1; right < styles.Project.Len(); right++ {
			leftColor := styles.Project.Style(left).GetForeground()
			rightColor := styles.Project.Style(right).GetForeground()
			if reflect.DeepEqual(leftColor, rightColor) {
				t.Fatalf("project colors %d and %d are both %v", left, right, leftColor)
			}
		}
	}
}

func TestCatppuccinMochaRoleStyles(t *testing.T) {
	styles := mochaStyles()
	for _, test := range []struct {
		name  string
		style lipgloss.Style
		color string
	}{
		{
			name:  "header",
			style: styles.Header,
			color: "#89b4fa",
		},
		{
			name:  "filter",
			style: styles.Filter,
			color: "#cba6f7",
		},
		{
			name:  "heading",
			style: styles.Heading,
			color: "#9399b2",
		},
		{
			name:  "footer",
			style: styles.Footer,
			color: "#a6adc8",
		},
		{
			name:  "text",
			style: styles.Text,
			color: "#cdd6f4",
		},
		{
			name:  "key",
			style: styles.Key,
			color: "#89b4fa",
		},
		{
			name:  "error",
			style: styles.Error,
			color: "#f38ba8",
		},
		{
			name:  "success",
			style: styles.Success,
			color: "#a6e3a1",
		},
		{
			name:  "warning",
			style: styles.Warning,
			color: "#f9e2af",
		},
		{
			name:  "stale",
			style: styles.Stale,
			color: "#7f849c",
		},
		{
			name:  "pull request open",
			style: styles.PullRequest.Open,
			color: "#a6e3a1",
		},
		{
			name:  "pull request draft",
			style: styles.PullRequest.Draft,
			color: "#9399b2",
		},
		{
			name:  "pull request merged",
			style: styles.PullRequest.Merged,
			color: "#cba6f7",
		},
		{
			name:  "pull request closed",
			style: styles.PullRequest.Closed,
			color: "#f38ba8",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got, want := test.style.GetForeground(), any(lipgloss.Color(test.color)); !reflect.DeepEqual(got, want) {
				t.Fatalf("foreground=%v want=%v", got, want)
			}
		})
	}
	if got, want := styles.Selected.GetBackground(), any(lipgloss.Color("#34406b")); !reflect.DeepEqual(got, want) {
		t.Fatalf("selected background=%v want=%v", got, want)
	}
	if !styles.Header.GetBold() || !styles.Selected.GetBold() || !styles.Key.GetBold() || styles.Stale.GetFaint() {
		t.Fatal("header, selected and keys must be bold, and stale rows not faint")
	}
}

// Text stays readable on the base: WCAG's 4.5:1, less a rounding margin for
// the dimmest role, stale rows.
func TestEveryTextRoleIsReadableOnTheBase(t *testing.T) {
	for _, test := range []struct {
		theme Theme
		base  string
	}{{theme: KanagawaDragon(), base: "#1f1f28"}, {theme: CatppuccinMocha(), base: "#1e1e2e"}} {
		t.Run(test.theme.Name, func(t *testing.T) {
			p := test.theme.Palette
			for role, color := range map[string]string{
				"Header": p.Header, "Filter": p.Filter, "Heading": p.Heading, "Footer": p.Footer, "Text": p.Text,
				"Key": p.Key, "Error": p.Error, "Success": p.Success, "Warning": p.Warning, "Stale": p.Stale,
			} {
				if ratio := contrast(color, test.base); ratio < 4.4 {
					t.Errorf("%s %s is %.2f:1 on the base", role, color, ratio)
				}
			}
			if ratio := contrast(p.Text, p.Selected); ratio < 4.5 {
				t.Errorf("text on the selection is %.2f:1", ratio)
			}
		})
	}
}

// contrast is WCAG's contrast ratio of two #rrggbb colors.
func contrast(a, b string) float64 {
	luminance := func(hex string) float64 {
		var channels [3]float64
		for index := range channels {
			var value int
			fmt.Sscanf(hex[1+2*index:3+2*index], "%x", &value)
			channel := float64(value) / 255
			if channel <= 0.03928 {
				channels[index] = channel / 12.92
			} else {
				channels[index] = math.Pow((channel+0.055)/1.055, 2.4)
			}
		}
		return 0.2126*channels[0] + 0.7152*channels[1] + 0.0722*channels[2]
	}
	light, dark := luminance(a), luminance(b)
	if light < dark {
		light, dark = dark, light
	}
	return (light + 0.05) / (dark + 0.05)
}

func TestStylesAreDerivedFromThePalette(t *testing.T) {
	palette := CatppuccinMocha().Palette
	palette.Header = "#010203"
	palette.Selected = "#040506"
	palette.PullRequestMerged = "#070809"
	palette.Stacks = []string{"#111111", "#222222"}
	styles := Theme{Name: "custom", Palette: palette}.Styles()
	if got, want := styles.Header.GetForeground(), any(lipgloss.Color("#010203")); !reflect.DeepEqual(got, want) {
		t.Fatalf("header=%v want=%v", got, want)
	}
	if got, want := styles.Selected.GetBackground(), any(lipgloss.Color("#040506")); !reflect.DeepEqual(got, want) {
		t.Fatalf("selected=%v want=%v", got, want)
	}
	if got, want := styles.PullRequest.Merged.GetForeground(), any(lipgloss.Color("#070809")); !reflect.DeepEqual(got, want) {
		t.Fatalf("merged=%v want=%v", got, want)
	}
	if styles.Stack.Len() != 2 {
		t.Fatalf("stack ramp has %d colors, want 2", styles.Stack.Len())
	}
}

func TestRampWrapsAndSurvivesBeingEmpty(t *testing.T) {
	ramp := newRamp([]string{"#111111", "#222222"})
	if got, want := ramp.Style(3).GetForeground(), ramp.Style(1).GetForeground(); !reflect.DeepEqual(got, want) {
		t.Fatalf("index 3 did not wrap to 1: %v vs %v", got, want)
	}
	if got, want := ramp.Style(-1).GetForeground(), ramp.Style(1).GetForeground(); !reflect.DeepEqual(got, want) {
		t.Fatalf("index -1 did not wrap to 1: %v vs %v", got, want)
	}
	if empty := newRamp(nil); empty.Len() != 0 || !reflect.DeepEqual(empty.Style(5).GetForeground(), lipgloss.NewStyle().GetForeground()) {
		t.Fatalf("empty ramp must yield an unstyled style, got len=%d", empty.Len())
	}
}

func TestBuiltinLooksThemesUpByName(t *testing.T) {
	for name, want := range map[string]Theme{"catppuccin-mocha": CatppuccinMocha(), "kanagawa-dragon": KanagawaDragon()} {
		t.Run(name, func(t *testing.T) {
			got, ok := Builtin(name)
			if !ok || !reflect.DeepEqual(got, want) {
				t.Fatalf("Builtin(%q) = %+v, %v", name, got, ok)
			}
		})
	}
	if _, ok := Builtin("no-such-theme"); ok {
		t.Fatal("unknown theme name reported as found")
	}
}

func TestBuiltinThemesValidate(t *testing.T) {
	for _, builtin := range []Theme{KanagawaDragon(), CatppuccinMocha()} {
		if err := builtin.Validate(); err != nil {
			t.Errorf("built-in theme invalid: %v", err)
		}
	}
}

func TestValidateRejectsMalformedColorsAndNamesTheRole(t *testing.T) {
	for _, test := range []struct {
		name   string
		mutate func(*Palette)
		want   string
	}{
		{
			name:   "role",
			mutate: func(p *Palette) { p.Header = "blue" },
			want:   "Header",
		},
		{
			name:   "empty role",
			mutate: func(p *Palette) { p.Selected = "" },
			want:   "Selected",
		},
		{
			name:   "wrong length",
			mutate: func(p *Palette) { p.Error = "#12345" },
			want:   "Error",
		},
		{
			name:   "non hex",
			mutate: func(p *Palette) { p.Warning = "#12345g" },
			want:   "Warning",
		},
		{
			name:   "ramp entry",
			mutate: func(p *Palette) { p.Hosts = []string{"#ffffff", "oops"} },
			want:   "Hosts[1]",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			custom := CatppuccinMocha()
			test.mutate(&custom.Palette)
			err := custom.Validate()
			if roles := badRoles(err); !slices.Equal(roles, []string{test.want}) {
				t.Fatalf("Validate() = %v, want an error naming %q", err, test.want)
			}
		})
	}
}

func TestValidateAcceptsShortAndUppercaseHex(t *testing.T) {
	custom := CatppuccinMocha()
	custom.Header, custom.Footer = "#fff", "#ABCDEF"
	if err := custom.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestValidateReportsEveryBadColor(t *testing.T) {
	custom := CatppuccinMocha()
	custom.Header, custom.Footer = "x", "y"
	err := custom.Validate()
	if roles := badRoles(err); !slices.Equal(roles, []string{"Header", "Footer"}) {
		t.Fatalf("Validate() = %v, want both roles named", err)
	}
}

// badRoles are the roles of every ColorError Validate joined into err, in
// order.
func badRoles(err error) []string {
	var joined interface{ Unwrap() []error }
	if !errors.As(err, &joined) {
		return nil
	}
	var roles []string
	for _, each := range joined.Unwrap() {
		var colorErr *ColorError
		if errors.As(each, &colorErr) {
			roles = append(roles, colorErr.Role)
		}
	}
	return roles
}
