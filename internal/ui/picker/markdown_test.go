package picker

import (
	"regexp"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/ui/picker/core"
	"github.com/napisani/muxsy/internal/ui/picker/theme"
)

const sampleMarkdown = "# Preview heading\n\n" +
	"Body text with `inlineCode` and a [guide](https://example.com).\n\n" +
	"> Quoted text\n\n- List item\n\n---\n\n" +
	"```go\n// An example\nvar count = 42\nvar label = \"dragon\"\n```"

func TestDragonMarkdownMatchesPisPalette(t *testing.T) {
	t.Parallel()
	lines := renderMarkdown(sampleMarkdown, 74, theme.KanagawaDragon().Styles())
	for _, test := range []struct{ text, color string }{
		{text: "Preview heading", color: "#ff9e3b"},
		{text: "Body text", color: "#dcd7ba"},
		{text: "inlineCode", color: "#a3d4d5"},
		{text: "guide", color: "#a3d4d5"},
		{text: "https://example.com", color: "#a6a69c"},
		{text: "│", color: "#7fb4ca"},
		{text: "Quoted text", color: "#a6a69c"},
		{text: "•", color: "#ff5d62"},
		{text: "List item", color: "#dcd7ba"},
		{text: "─", color: "#a6a69c"},
		{text: "// An example", color: "#a6a69c"},
		{text: "var", color: "#c4a7e7"},
		{text: "42", color: "#ffa066"},
		{text: `"dragon"`, color: "#98bb6c"},
	} {
		t.Run(test.text, func(t *testing.T) {
			prefix := strings.TrimSuffix(hexSequence(t, test.color, "38").String(), "[;m]")
			word := strings.Fields(test.text)[0]
			colored := regexp.MustCompile(prefix + `(?:;\d+)*m *` + regexp.QuoteMeta(word))
			for _, line := range lines {
				if colored.MatchString(line) {
					return
				}
			}
			t.Fatalf("%q not rendered in %s", test.text, test.color)
		})
	}
	for _, line := range lines {
		if strings.Contains(line, "\x1b[48;") || ansi.StringWidth(line) > 74 {
			t.Fatalf("reply should use the terminal background and stay within the box: %q", line)
		}
	}
}

func TestReplyUsesTheNewThemeWhenPickerReconnects(t *testing.T) {
	row, agent := withAgent(Row{Host: api.LocalHost, ID: "$1", Name: "web"}, "%1", api.AgentSettled, api.OutcomeOK)
	fake := &fakeActions{
		Remembered: map[string]string{core.SettingPreview: "on", core.SettingPreviewText: "agent"},
		Replies:    map[string]string{agent.ID: "# Preview heading"},
	}
	model := newModelWithAgents([]Row{row}, []api.Agent{agent}, fake).withTheme("catppuccin-mocha")
	model.width, model.height = 100, 40
	model = settle(t, model, model.loadPreview())
	mocha := hexSequence(t, "#89b4fa", "38")
	dragon := hexSequence(t, "#ff9e3b", "38")
	if !mocha.MatchString(strings.Join(model.previewLines(core.Entry{Session: row}, model.previewWidth()), "\n")) {
		t.Fatal("the original reply did not use Mocha")
	}
	inFlight := model.markdown.render("# Another heading", model.previewWidth(), model.activeStyles())
	model, cmd := model.update(core.SnapshotChanged{
		Current:     api.SessionList{All: []api.Session{row}, Agents: []api.Agent{agent}},
		Preferences: map[string]string{core.SettingPreview: "on", core.SettingPreviewText: "agent"},
	})
	model = settle(t, model, cmd)
	model, cmd = model.update(inFlight())
	model = settle(t, model, cmd)
	if _, cached := model.markdown.rendered["# Another heading"]; cached {
		t.Fatal("a render from the old theme polluted the new cache")
	}
	if output := model.View().Content; !dragon.MatchString(output) || mocha.MatchString(output) {
		t.Fatalf("reconnected picker did not redraw with Dragon: %q", output)
	}
}
