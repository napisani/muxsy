package present

import (
	"cmp"
	"fmt"
	"strings"
	"time"

	"github.com/napisani/muxsy/api"
)

// SenderName is who sent a prompt, or empty for one a person typed.
func SenderName(turn api.Turn) string {
	switch {
	case turn.From != "":
		return "Agent " + turn.From
	case turn.Automation != "":
		return "Automation " + turn.Automation
	}
	return turn.Via
}

// WorkDone is how long the agent worked on turn, and in how many steps.
func WorkDone(turn api.Turn, now time.Time) string {
	said, ended := "Worked", turn.Ended
	if turn.Running {
		said, ended = "Working", now
	}
	if spent := took(turn.Began, ended); spent != "" {
		said += " " + spent
	}
	if turn.StepCount > 0 {
		said += " · " + counted(turn.StepCount, "step")
	}
	return said
}

// took is the time between, in its largest unit or two.
func took(began, ended time.Time) string {
	spent := ended.Sub(began).Round(time.Second)
	switch {
	case began.IsZero() || ended.IsZero() || spent < time.Second:
		return ""
	case spent < time.Minute:
		return fmt.Sprintf("%ds", int(spent.Seconds()))
	case spent < time.Hour:
		return fmt.Sprintf("%dm", int(spent.Minutes()))
	}
	return fmt.Sprintf("%dh %dm", int(spent.Hours()), int(spent.Minutes())%60)
}

// Conversation is turns as one Markdown text: each prompt quoted, the work it
// took as a line, and the answer.
func Conversation(turns []api.Turn, now time.Time) string {
	var parts []string
	for _, turn := range turns {
		prompt := turn.Prompt
		if sender := SenderName(turn); sender != "" {
			prompt = "**" + sender + ":** " + prompt
		}
		parts = append(parts, "> "+strings.ReplaceAll(prompt, "\n", "\n> "))
		if turn.StepCount > 0 || turn.Running {
			parts = append(parts, "_"+WorkDone(turn, now)+"_")
		}
		ending := map[api.AgentOutcome]string{
			api.OutcomeAborted: "_Stopped before it finished._", api.OutcomeErrored: "_This turn failed._",
		}[turn.Outcome]
		if said := cmp.Or(turn.Answer, ending); said != "" {
			parts = append(parts, said)
		}
	}
	return strings.Join(parts, "\n\n")
}
