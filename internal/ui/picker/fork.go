package picker

import (
	"fmt"

	tea "charm.land/bubbletea/v2"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/ui/picker/core"
	"github.com/napisani/muxsy/internal/ui/present"
)

// openFork opens the fork form on the selected row's agent, or says why it
// has none to fork.
func (m Model) openFork() (Model, tea.Cmd) {
	entry, ok := m.selectedEntry()
	if !ok {
		return m, nil
	}
	if policy := m.core.CapabilitiesOf(entry.Session.Host); policy != nil && !policy.AgentLaunch {
		m.say("Agent launch is disabled on this host", footerWarning)
		return m, nil
	}
	if err := m.core.OpenFork(entry); err != nil {
		m.say("Cannot fork: "+err.Error(), footerWarning)
		return m, nil
	}
	m.say("", footerNormal)
	return m, nil
}

// updateForkForm hands a key to the core's fork form.
func (m Model) updateForkForm(msg tea.KeyPressMsg) (Model, tea.Cmd) {
	if m.core.Busy() {
		return m, nil
	}
	action, bound := m.keymap.Lookup(core.ModeForkForm, msg.String())
	text := ""
	if !bound {
		action, text = "", msg.Key().Text
	}
	m.say("", footerNormal)
	form, _ := m.core.Forking()
	task, err := m.core.ForkInput(action, text)
	switch {
	case err != nil:
		m.say(sentence(err.Error()), footerError)
	case task != nil:
		m.say("Forking "+agentName(form)+"…", footerProgress)
	}
	return m, run(task)
}

// agentName is how the form names the agent it forks.
func agentName(form core.ForkForm) string {
	return present.Printable(present.Qualified(present.AgentHost(form.Agent), form.Agent.ID) + " (" + form.Agent.Kind + ")")
}

func (m Model) forkFormLines(width int) []string {
	styles := m.activeStyles()
	form, _ := m.core.Forking()
	lines := []string{styles.Header.Render(fitCell("muxsy · Fork "+agentName(form)+" in "+present.Printable(form.Session), width)), ""}
	label := func(field core.ForkField, text string) string {
		if field == form.Focus() {
			return "› " + styles.Selected.Render(fmt.Sprintf("%-9s", text)) + "  "
		}
		return "  " + fmt.Sprintf("%-9s", text) + "  "
	}

	prefix := label(core.ForkName, "Name")
	name := present.Printable(form.Name())
	hint := ""
	if name == "" {
		hint = "empty: named after its session"
	}
	if form.Focus() == core.ForkName {
		name += "▌"
	}
	lines = append(lines, prefix+styles.Filter.Render(name)+styles.Stale.Render(hint))

	prefix = label(core.ForkWhere, "Where")
	options := []string{"new worktree", "here"}
	chosen := 0
	if form.Here {
		chosen = 1
	}
	where := ""
	for index, option := range options {
		pill := " " + option + " "
		switch {
		case index == chosen && form.Focus() == core.ForkWhere:
			pill = styles.Selected.Render(pill)
		case index == chosen:
			pill = styles.Heading.Render(pill)
		default:
			pill = styles.Stale.Render(pill)
		}
		where += pill + " "
	}
	lines = append(lines, prefix+where)

	rows := m.promptRows(label(core.ForkPrompt, "Prompt"), form.Prompt(), width, 3, form.Focus() == core.ForkPrompt)
	if form.Prompt() == "" {
		rows[0] += styles.Stale.Render("optional: the copy's first message")
	}
	lines = append(lines, rows...)
	lines = append(lines, m.skillRows(width)...)
	lines = append(lines, tuningLines(form.AgentTuning, form.Focus(), width)...)
	return append(lines, "", styles.Heading.Render(fitCell("  "+forkSummary(form), width)), "")
}

func tuningLines(tuning api.AgentTuning, focus core.ForkField, width int) []string {
	line := func(field core.ForkField, name, value string) string {
		prefix := "  "
		if focus == field {
			prefix = "› "
			value += "▌"
		}
		return fitCell(prefix+fmt.Sprintf("%-9s  %s", name, present.Line(value)), width)
	}
	return []string{line(core.ForkModel, "Model", tuning.Model), line(core.ForkEffort, "Effort", tuning.Effort)}
}

// forkSummary says in words what Enter starts.
func forkSummary(form core.ForkForm) string {
	what := "Copies " + present.Printable(form.Agent.ID) + "'s conversation to a new " + present.Printable(form.Agent.Kind)
	where := "in a new worktree"
	if form.Here {
		where = "in a new session in its directory"
	}
	if name := present.Printable(form.Name()); name != "" {
		where += " called " + name
	}
	if !form.Here {
		where += ", branched from its line"
	}
	return what + " " + where
}
