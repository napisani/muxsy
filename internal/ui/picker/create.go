package picker

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/ui/picker/core"
	"github.com/napisani/muxsy/internal/ui/present"
)

// openCreateForm opens the core's form on the selected row's host and its
// project's repo, and starts loading what each host offers.
func (m Model) openCreateForm() (Model, tea.Cmd) {
	if len(m.core.Removing()) > 0 {
		m.say("Wait for removals to finish before creating a session", footerWarning)
		return m, nil
	}
	selected, project := api.LocalHost, ""
	if row, ok := m.selectedRow(); ok {
		selected, project = row.Host, row.Metadata.Project
	}
	m.say("", footerNormal)
	tasks := m.core.OpenCreateForm(selected, project)
	loads := make([]tea.Cmd, 0, len(tasks))
	for _, task := range tasks {
		loads = append(loads, run(task))
	}
	return m, tea.Batch(loads...)
}

// updateCreateForm hands a key to the core's form.
func (m Model) updateCreateForm(msg tea.KeyPressMsg) (Model, tea.Cmd) {
	if m.core.Busy() {
		return m, nil
	}
	action, bound := m.keymap.Lookup(core.ModeCreateForm, msg.String())
	text := ""
	if !bound {
		action, text = "", msg.Key().Text
	}
	m.say("", footerNormal)
	task, request, err := m.core.FormInput(action, text)
	switch {
	case err != nil:
		m.say(sentence(err.Error()), footerError)
	case task != nil:
		m.say(creating(request), footerProgress)
	}
	return m, tea.Batch(run(task), run(m.core.FormModels()))
}

func (m Model) updateCreateNotice(msg tea.KeyPressMsg) (Model, tea.Cmd) {
	if m.core.Busy() {
		return m, nil
	}
	switch msg.String() {
	case "enter":
		m.say("Switching…", footerProgress)
		return m, run(m.core.Switch(core.Entry{Session: m.createNotice.Session}))
	case "esc", "ctrl+c":
		return m, tea.Quit
	}
	return m, nil
}

func (m Model) createNoticeView(width int) tea.View {
	styles := m.activeStyles()
	name := present.Printable(m.createNotice.Session.Name)
	lines := []string{styles.Header.Render(fitCell("muxsy · Created "+name, width)), ""}
	for _, warning := range m.createNotice.Warnings {
		lines = append(lines, wrapText(present.Printable(warning), width, styles.Heading.Render)...)
	}
	lines = append(lines, "", m.statusLine(width), fitCell("⏎ switch  /  esc close", width))
	view := tea.NewView(strings.Join(lines, "\n"))
	view.AltScreen = true
	return view
}

// creating is the footer while a create runs.
func creating(request core.CreateRequest) string {
	if request.Worktree {
		return fmt.Sprintf("Opening worktree %s on %s…", api.WorktreeName(request.Name), request.Host)
	}
	return fmt.Sprintf("Creating %s on %s…", request.Name, request.Host)
}

func sentence(text string) string {
	first, size := utf8.DecodeRuneInString(text)
	return string(unicode.ToUpper(first)) + text[size:]
}

var fieldLabels = map[core.Field]string{
	core.FieldHost: "Host", core.FieldRepo: "Repo", core.FieldStart: "Start from", core.FieldSource: "Source", core.FieldWorktree: "Open as",
	core.FieldName: "Name", core.FieldPrompt: "Prompt", core.FieldAgent: "Agent",
	core.FieldModel: "Model", core.FieldEffort: "Effort",
}

func (m Model) createFormLines(width int) []string {
	styles := m.activeStyles()
	form, _ := m.core.CreateForm()
	lines := []string{styles.Header.Render(fitCell("muxsy · New session", width)), ""}
	for _, field := range form.Fields() {
		if field == core.FieldPrompt {
			lines = append(lines, m.promptField(form, width)...)
			continue
		}
		lines = append(lines, m.fieldLine(form, field, width))
	}
	summary, err := createSummary(form)
	if err != nil {
		summary = "Needs: " + err.Error()
	}
	return append(lines, "", styles.Heading.Render(fitCell("  "+present.Printable(summary), width)), "")
}

// promptField is the prompt field: the same prompt as a reply is, wrapped
// over as many rows as it needs.
func (m Model) promptField(form core.CreateForm, width int) []string {
	styles := m.activeStyles()
	focused := form.Focus() == core.FieldPrompt
	marker, label := "  ", fmt.Sprintf("%-10s", fieldLabels[core.FieldPrompt])
	maxRows := 3
	if focused {
		marker, label = "› ", styles.Selected.Render(label)
		maxRows = max(3, min(8, m.height-14))
	}
	rows := m.promptRows(marker+label+"  ", form.Text(core.FieldPrompt), width, maxRows, focused)
	if form.Text(core.FieldPrompt) == "" {
		rows[0] += styles.Stale.Render("optional: what an agent should do; empty makes a plain session")
	}
	return append(rows, m.skillRows(width)...)
}

// fieldLine is one field: its label, then its value, or every choice while
// it is focused. Choices, notes and text pass through Printable: another
// host names its repos and agents, and its errors.
func (m Model) fieldLine(form core.CreateForm, field core.Field, width int) string {
	styles := m.activeStyles()
	focused := field == form.Focus()
	marker, label := "  ", fmt.Sprintf("%-10s", fieldLabels[field])
	if focused {
		marker, label = "› ", styles.Selected.Render(label)
	}
	prefix := marker + label + "  "
	if field == core.FieldModel {
		return m.modelLine(form, prefix, focused, width)
	}
	if !core.IsChoice(field) {
		value := present.Printable(form.Text(field))
		hint := ""
		switch {
		case value == "" && field == core.FieldSource:
			hint = form.SourceHint()
		case value == "" && field == core.FieldName && form.InWorktree():
			hint = "branch name, e.g. feat/my-change"
		case value == "" && field == core.FieldName && form.NameDefault() != "":
			hint = "blank: " + present.Printable(form.NameDefault())
		case value == "" && field == core.FieldName:
			hint = "the new session's name"
		}
		if focused {
			value += "▌"
		}
		return prefix + styles.Filter.Render(fitCell(value, max(1, width-lipgloss.Width(prefix)))) + styles.Stale.Render(hint)
	}
	options, chosen := form.Choices(field)
	options = slices.Clone(options)
	for index, option := range options {
		options[index] = present.Printable(option)
	}
	note := present.Printable(choiceNote(form, field))
	if len(options) == 0 {
		return prefix + styles.Stale.Render(note)
	}
	if !focused {
		return prefix + options[max(0, chosen)] + styles.Stale.Render(note)
	}
	pills := make([]string, len(options))
	for index, option := range options {
		if index == chosen {
			pills[index] = styles.Selected.Render(" " + option + " ")
		} else {
			pills[index] = styles.Heading.Render(" " + option + " ")
		}
	}
	return prefix + strings.Join(pills, " ") + styles.Stale.Render(note)
}

// choiceNote says why a host's repos or agents are not all there.
func choiceNote(form core.CreateForm, field core.Field) string {
	host := form.Host()
	switch {
	case field != core.FieldRepo && field != core.FieldAgent:
		return ""
	case field == core.FieldRepo && !host.ReposLoaded, field == core.FieldAgent && !host.AgentsLoaded:
		return "  loading…"
	case field == core.FieldRepo && host.ReposProblem != "":
		return "  cannot list repos: " + host.ReposProblem
	case field == core.FieldAgent && host.AgentProblem != "":
		return "  cannot list agents: " + host.AgentProblem
	case field == core.FieldAgent && len(host.Agents.Installed) == 0:
		return "  no agent installed on " + host.Host
	}
	return ""
}

// modelLine is the model field: what is typed or chosen, then the agent's
// models it matches, as many as fit, the chosen one marked.
func (m Model) modelLine(form core.CreateForm, prefix string, focused bool, width int) string {
	styles := m.activeStyles()
	value := present.Printable(form.Text(core.FieldModel))
	hint := ""
	if value == "" {
		model, _ := form.DefaultTuning()
		hint = "default, the agent's own"
		if model != "" {
			hint = "default, " + present.Printable(model)
		}
		hint += "; type to filter, ←/→ to choose"
	}
	if focused {
		value += "▌"
	}
	line := prefix + styles.Filter.Render(value) + " " + styles.Stale.Render(hint)
	models := form.Models()
	switch {
	case !models.Loaded:
		return line + styles.Stale.Render("  listing models…")
	case models.Problem != "":
		return line + styles.Stale.Render("  cannot list models: "+present.Printable(models.Problem))
	}
	suggestions, pick := form.Suggestions()
	used := lipgloss.Width(line)
	for index, suggestion := range suggestions {
		pill := " " + present.Printable(suggestion) + " "
		if used+lipgloss.Width(pill)+12 > width {
			line += styles.Stale.Render(fmt.Sprintf(" +%d more", len(suggestions)-index))
			break
		}
		if index == pick {
			pill = styles.Selected.Render(pill)
		} else {
			pill = styles.Heading.Render(pill)
		}
		line += " " + pill
		used += lipgloss.Width(pill) + 1
	}
	return line
}

// createSummary says in words what Enter makes, or what the form still needs.
func createSummary(form core.CreateForm) (string, error) {
	request, err := form.Request()
	if err != nil {
		return "", err
	}
	where := "in the home directory"
	switch {
	case request.Worktree:
		where = "in a worktree"
	case request.Source != nil:
		where = "in a matching checkout or a new worktree"
	case request.Dir != "~":
		where = "in " + request.Dir
	}
	what := "a plain session"
	switch {
	case request.Prompt != "":
		what = "a session running " + request.Kind
		if request.Model != "" {
			what += " on " + request.Model
		}
		if request.Effort != "" {
			what += " at " + request.Effort + " effort"
		}
		what += " with the prompt"
	case request.Worktree:
		what = "a session laid out as the repo says"
	}
	name := request.Name
	switch {
	case request.Worktree:
		name = api.WorktreeName(request.Name)
	case request.Unique:
		name += " (or " + name + "-2…)"
	}
	return fmt.Sprintf("Creates %s %s, on %s, named %s", what, where, request.Host, name), nil
}
