// Package present is how every muxsy client shows the daemon's facts: an
// agent's state as an icon, a session's name across hosts, the session that
// shows an agent's pane, the order of recent sessions, and text made safe for
// a terminal.
package present

import (
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/napisani/muxsy/api"
)

// Icon is how an agent's state is shown.
func Icon(agent api.Agent) string {
	if agent.Restored {
		return "❔"
	}
	switch agent.State {
	case api.AgentWorking:
		return "🤖"
	case api.AgentAwaitingApproval:
		return "✋"
	case api.AgentAwaitingInput:
		return "💬"
	case api.AgentBlocked:
		return "⏸"
	case api.AgentUnknown:
		return "❔"
	case api.AgentSettled:
		switch agent.Outcome {
		case api.OutcomeOK:
			return "✅"
		case api.OutcomeAborted:
			return "⏹"
		case api.OutcomeErrored:
			return "❌"
		}
	}
	return ""
}

// StateText is an agent's state in words, as Icon shows it.
func StateText(agent api.Agent) string {
	if agent.Restored {
		return "not reported since the daemon restarted"
	}
	switch agent.State {
	case api.AgentWorking:
		return "working"
	case api.AgentAwaitingApproval:
		return "waiting for approval"
	case api.AgentAwaitingInput:
		return "asking a question"
	case api.AgentBlocked:
		return "waiting on something on its screen"
	case api.AgentUnknown:
		return "state not known yet"
	case api.AgentExited:
		return "exited"
	case api.AgentSettled:
		switch agent.Outcome {
		case api.OutcomeAborted:
			return "stopped"
		case api.OutcomeErrored:
			return "failed"
		}
		return "finished"
	}
	return Printable(string(agent.State))
}

// Status is the icons of the agents in session's panes, each distinct icon
// once in pane order: several agents in one state show as one.
func Status(session api.Session, agents []api.Agent) string {
	var icons []string
	for _, agent := range AgentsIn(session.Host, session.Windows, agents) {
		if icon := Icon(agent); icon != "" && !slices.Contains(icons, icon) {
			icons = append(icons, icon)
		}
	}
	return strings.Join(icons, " ")
}

// Qualified is how a person names something of host's: bare on this host,
// host/name on another.
func Qualified(host, name string) string {
	if host == "" || host == api.LocalHost {
		return name
	}
	return host + "/" + name
}

// ByRecency orders sessions most recently attached first, those never
// attached last.
func ByRecency(sessions []api.Session) {
	sort.SliceStable(sessions, func(i, j int) bool {
		left, leftOK := attached(sessions[i].LastAttached)
		right, rightOK := attached(sessions[j].LastAttached)
		if leftOK != rightOK {
			return leftOK
		}
		return left > right
	})
}

func attached(value string) (int64, bool) {
	if value == "" {
		return 0, false
	}
	timestamp, err := strconv.ParseInt(value, 10, 64)
	return timestamp, err == nil
}

// Printable is text without the control characters that would move the
// cursor or open an escape sequence, the C1 range included; newlines and
// tabs are the text's own shape.
func Printable(text string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		if r < 0x20 || (r >= 0x7f && r <= 0x9f) {
			return -1
		}
		return r
	}, text)
}

// Line is text from a daemon, a peer or a command's output made one
// printable line, so it can neither move the cursor nor forge another line.
func Line(text string) string {
	return strings.Join(strings.Fields(Printable(text)), " ")
}

// Colors is a screen a multiplexer captured made safe to draw: of its escape
// sequences only SGR, which sets colors and styles, is kept, and of its
// control characters only newlines, so it cannot move the cursor, retitle
// the terminal or hide a link. Tabs become spaces.
func Colors(screen string) string {
	var out strings.Builder
	for index := 0; index < len(screen); {
		r, size := utf8.DecodeRuneInString(screen[index:])
		switch {
		case r == '\x1b':
			end, keep := escapeEnd(screen, index)
			if keep {
				out.WriteString(screen[index:end])
			}
			index = end
			continue
		case r == '\n':
			out.WriteByte('\n')
		case r == '\t':
			out.WriteByte(' ')
		case r < 0x20 || (r >= 0x7f && r <= 0x9f) || (r == utf8.RuneError && size == 1):
		default:
			out.WriteString(screen[index : index+size])
		}
		index += size
	}
	return out.String()
}

// escapeEnd is where the escape sequence at start ends, and whether it is
// SGR. A string sequence (OSC, DCS, APC, PM, SOS) runs to its terminator, or
// the end of text when it has none.
func escapeEnd(text string, start int) (end int, sgr bool) {
	if start+1 >= len(text) {
		return len(text), false
	}
	switch text[start+1] {
	case '[':
		index := start + 2
		for index < len(text) && text[index] >= 0x20 && text[index] <= 0x3f {
			index++
		}
		if index == len(text) || text[index] < 0x40 || text[index] > 0x7e {
			return index, false
		}
		params := text[start+2 : index]
		return index + 1, text[index] == 'm' && strings.Trim(params, "0123456789;:") == ""
	case ']', 'P', '_', '^', 'X':
		for index := start + 2; index < len(text); index++ {
			if text[index] == 0x07 {
				return index + 1, false
			}
			if text[index] == 0x1b && index+1 < len(text) && text[index+1] == '\\' {
				return index + 2, false
			}
		}
		return len(text), false
	}
	return start + 2, false
}
