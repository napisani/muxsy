package picker

import (
	"context"
	"encoding/json"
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
	m.openingDiff = true
	m.say("Opening changes…", footerProgress)
	resolve, argv := m.diffTarget, m.diffCommand
	return m, func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		target, err := resolve(ctx, api.SessionDiffParams{Session: id, Pane: pane, Agent: agent})
		return diffResolved{target: target, argv: argv, err: err}
	}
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
