package picker

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/ui/picker/core"
	"github.com/napisani/muxsy/internal/ui/present"
)

// recoveryOption recovers a failed pane, or, with resume set, starts that
// stopped agent again.
type recoveryOption struct {
	label  string
	params api.RecoverParams
	resume string
}

type recoveryMenu struct {
	tuning  api.AgentTuning
	field   core.ForkField
	name    string
	choices []recoveryOption
	index   int
}

func failureLabel(pane api.Pane) string {
	if pane.Failure.Startup {
		return pane.Failure.Kind + " exited before reporting ready"
	}
	return pane.Failure.Kind + " exited"
}

// openRecovery offers what can bring the entry's session back to work: each
// failed pane's recoveries, then each stopped agent of the session.
func (m *Model) openRecovery(entry core.Entry, stopped []api.StoppedAgent) {
	session := entry.Session
	menu := recoveryMenu{name: session.Name}
	last := len(session.Windows) == 1 && len(session.Windows[0].Panes) == 1
	for _, pane := range core.FailedPanes(entry) {
		f := pane.Failure
		add := func(label, action string, resend bool) {
			params := api.RecoverParams{
				Host: session.Host, Session: session.ShortID, Pane: pane.ID, Run: f.Run,
				Action: action, Resend: resend, Last: action == "dismiss" && last,
			}
			menu.choices = append(menu.choices, recoveryOption{label: pane.ID + " · " + f.Kind + " · " + label, params: params})
		}
		if f.Retry {
			add("Retry launch without sending", "retry", false)
			if f.Resend {
				add("Retry and send unsent prompt", "retry", true)
			}
		}
		add("Open shell", "shell", false)
		if last {
			add("Dismiss and remove session", "dismiss", false)
		} else {
			add("Dismiss this pane", "dismiss", false)
		}
	}
	for _, agent := range stopped {
		address := agent.ID
		if session.Ref().Remote() {
			address = session.Host + "/" + agent.ID
		}
		label := "resume " + agent.Kind + " " + agent.ID
		if seen := agent.Seen; !seen.IsZero() {
			label += " · stopped " + seen.Local().Format("Jan 2 15:04")
		}
		menu.choices = append(menu.choices, recoveryOption{label: label, resume: address})
	}
	if len(menu.choices) == 0 {
		m.say("No failed pane or stopped agent in "+session.Name, footerNormal)
		return
	}
	m.recovery = &menu
	m.say("", footerNormal)
}

func (m Model) recoveryView(width int) tea.View {
	menu := m.recovery
	styles := m.activeStyles()
	lines := []string{styles.Header.Render(fitCell("Recover · "+menu.name, width))}
	if menu.input() != nil {
		lines = append(lines, fitCell(menu.choices[menu.index].label, width))
		lines = append(lines, tuningLines(menu.tuning, menu.field, width)...)
		return m.screen(lines, core.ModeResumeForm, width)
	}
	height := max(1, m.height-4)
	start := max(0, menu.index-height+1)
	for i := start; i < min(len(menu.choices), start+height); i++ {
		line := fitCell("  "+menu.choices[i].label, width)
		if i == menu.index {
			line = selectedLine(line, styles)
		}
		lines = append(lines, line)
	}
	if menu.choices[menu.index].resume != "" {
		lines = append(lines, "Tab: choose model and effort")
	}
	return m.screen(lines, core.ModeRecovery, width)
}

func (menu *recoveryMenu) input() *string {
	switch menu.field {
	case core.ForkModel:
		return &menu.tuning.Model
	case core.ForkEffort:
		return &menu.tuning.Effort
	}
	return nil
}

func (m Model) updateRecovery(msg tea.KeyPressMsg) (Model, tea.Cmd) {
	menu := *m.recovery
	mode := core.ModeRecovery
	input := menu.input()
	if input != nil {
		mode = core.ModeResumeForm
	}
	action, _ := m.keymap.Lookup(mode, msg.String())
	switch action {
	case core.ChooserCancel, core.FormCancel:
		m.recovery = nil
		return m, nil
	case core.FormNext, core.FormPrev:
		if menu.choices[menu.index].resume != "" {
			if menu.field == core.ForkModel {
				menu.field = core.ForkEffort
			} else {
				menu.field = core.ForkModel
			}
		}
	case core.FormBackspace:
		if input != nil {
			runes := []rune(*input)
			*input = string(runes[:max(0, len(runes)-1)])
		}
	case "":
		if input != nil {
			*input += present.Line(msg.Text)
		}
	case core.ChooserPrev:
		menu.index = max(0, menu.index-1)
	case core.ChooserNext:
		menu.index = min(len(menu.choices)-1, menu.index+1)
	case core.SessionRecover, core.FormSubmit:
		m.recovery = nil
		if chosen := menu.choices[menu.index]; chosen.resume != "" {
			m.say("Resuming the agent…", footerProgress)
			return m, run(m.core.Resume(chosen.resume, menu.name, menu.tuning))
		}
		m.say("Recovering pane…", footerProgress)
		return m, run(m.core.Recover(menu.choices[menu.index].params))
	}
	m.recovery = &menu
	return m, nil
}

func (m *Model) recoveryResult(msg core.RecoveryFinished) {
	switch {
	case msg.Err != nil:
		m.say(failure("recover the pane", msg.Err), footerError)
	case len(msg.Result.Warnings) > 0:
		m.say(strings.Join(msg.Result.Warnings, "; "), footerWarning)
	case msg.Action == "dismiss":
		m.say("Failed pane dismissed", footerSuccess)
	case msg.Action == "shell":
		m.say("Shell opened", footerSuccess)
	case msg.Result.Send != "":
		m.say("Agent launched · prompt queued", footerSuccess)
	default:
		m.say("Agent launched without sending", footerSuccess)
	}
}
