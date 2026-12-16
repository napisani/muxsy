package picker

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/ui/picker/core"
)

func validDiffCommand(argv []string) bool {
	if len(argv) == 0 || strings.TrimSpace(argv[0]) == "" {
		return false
	}
	// A relative path containing a slash could run code from the reviewed repo.
	if strings.ContainsRune(argv[0], '/') && !filepath.IsAbs(argv[0]) {
		return false
	}
	for _, arg := range argv {
		if strings.ContainsRune(arg, '\x00') {
			return false
		}
	}
	return true
}

func diffCommandOf(settings map[string]string) []string {
	var argv []string
	if err := json.Unmarshal([]byte(settings[diffCommandPreference]), &argv); err != nil || !validDiffCommand(argv) {
		return nil
	}
	return argv
}

func paneForDiff(entry core.Entry) string {
	if entry.Pane != "" {
		return entry.Pane
	}
	if entry.Window != nil {
		return activeDiffPane(*entry.Window)
	}
	for _, window := range entry.Session.Windows {
		if window.Active {
			return activeDiffPane(window)
		}
	}
	return ""
}

func activeDiffPane(window api.Window) string {
	for _, pane := range window.Panes {
		if pane.Active && !pane.Dead {
			return pane.ID
		}
	}
	return ""
}

type diffResolved struct {
	target api.SessionDiffContext
	argv   []string
	err    error
}

type diffClosed struct{ err error }

var comparisons = [...]struct{ id, label string }{
	{api.CompareWorktree, "Worktree       Local edits since the current revision"},
	{api.ComparePublished, "Published PR   Pushed changes only"},
	{api.CompareLocal, "PR + local     Pushed changes and local work"},
}

type comparisonChoice struct {
	params api.SessionDiffParams
	name   string
	index  int
}

func (m Model) comparisonView(width int) tea.View {
	styles := m.activeStyles()
	lines := []string{styles.Header.Render(fitCell("Compare · "+m.diffChoice.name, width))}
	for i, option := range comparisons {
		line := fitCell("  "+option.label, width)
		if i == m.diffChoice.index {
			line = selectedLine(line, styles)
		}
		lines = append(lines, line)
	}
	return m.screen(lines, core.ModeComparison, width)
}

func (m Model) updateComparison(msg tea.KeyPressMsg) (Model, tea.Cmd) {
	choice := *m.diffChoice
	action, _ := m.keymap.Lookup(core.ModeComparison, msg.String())
	switch action {
	case core.ChooserCancel:
		m.diffChoice = nil
		return m, nil
	case core.ChooserPrev:
		choice.index = max(0, choice.index-1)
	case core.ChooserNext:
		choice.index = min(len(comparisons)-1, choice.index+1)
	case core.SessionChanges:
		m.diffChoice = nil
		choice.params.Comparison = comparisons[choice.index].id
		return m.resolveChanges(choice.params)
	}
	m.diffChoice = &choice
	return m, nil
}

func (m Model) openChanges(agent string) (Model, tea.Cmd) {
	entry, ok := m.selectedEntry()
	if !ok || m.openingDiff {
		return m, nil
	}
	if m.execDiff == nil || m.diffTarget == nil || len(m.diffCommand) == 0 {
		m.say("Set ui_config.picker.diff_command in init.lua to open changes", footerWarning)
		return m, nil
	}
	if entry.Session.Host != api.LocalHost {
		m.say("Open the picker on the owning host to review its checkout", footerWarning)
		return m, nil
	}
	pane := paneForDiff(entry)
	if pane == "" {
		m.say("No live pane is selected", footerWarning)
		return m, nil
	}
	id := entry.Session.ShortID
	if id == "" {
		id = entry.Session.ID
	}
	params := api.SessionDiffParams{Session: id, Pane: pane, Agent: agent}
	if !m.comparisons {
		return m.resolveChanges(params)
	}
	m.diffChoice = &comparisonChoice{params: params, name: entry.Session.Name}
	m.say("", footerNormal)
	return m, nil
}

func (m Model) resolveChanges(params api.SessionDiffParams) (Model, tea.Cmd) {
	m.openingDiff = true
	m.say("Opening changes…", footerProgress)
	resolve, argv := m.diffTarget, m.diffCommand
	return m, func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 16*time.Second)
		defer cancel()
		target, err := resolve(ctx, params)
		if err == nil && params.Comparison != "" && !matchesComparison(params.Comparison, target) {
			err = errors.New("the daemon did not resolve both sides of the requested comparison")
		}
		return diffResolved{target: target, argv: argv, err: err}
	}
}

func matchesComparison(selection string, target api.SessionDiffContext) bool {
	if target.Comparison != selection || target.Before == "" {
		return false
	}
	if selection == api.ComparePublished {
		return !target.Live && target.After != ""
	}
	return target.Live && target.After == ""
}

func (m Model) launchDiff(msg diffResolved) (Model, tea.Cmd) {
	m.openingDiff = false
	if msg.err != nil {
		m.say(failure("open changes", msg.err), footerError)
		return m, nil
	}
	if !filepath.IsAbs(msg.target.Root) {
		m.say("The pane has no resolved checkout directory", footerError)
		return m, nil
	}
	if m.core.Blocked(core.SessionChanges) {
		return m, nil
	}
	m.openingDiff = true
	m.say("", footerNormal)
	return m, m.execDiff(msg.argv, msg.target, func(err error) tea.Msg { return diffClosed{err: err} })
}
