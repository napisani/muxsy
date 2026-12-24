package devin

import (
	"slices"
	"strings"
	"time"

	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/mux"
)

// CloudKind is Devin driving a Devin Cloud session.
const CloudKind agents.Kind = "devin-cloud"

// Cloud is Devin driving a Devin Cloud session. The session's hooks run on
// its own machine and the CLI keeps no transcript here, so it reports
// nothing: muxsy follows only one it starts, from its screen, and cannot
// resume it, since the CLI names the session only as it exits.
type Cloud struct{}

func (Cloud) Command() []string { return []string{"devin", "--cloud"} }

func (Cloud) ScreenOnly() {}

// Adapter is Devin's: one config serves both modes, though a cloud
// session's hooks never reach this host.
func (Cloud) Adapter() []byte { return hooks }

func (Cloud) Report(*agents.Agent, agents.Event) {}

func (Cloud) Composer(view mux.View) agents.Composer { return composer(view) }

// LastReply: there is no session file; the answer is read from the screen.
func (Cloud) LastReply(string) (string, error) { return "", agents.ErrNoTranscript }

// What Devin draws under a cloud turn once it ends: waiting for the next
// message, or stopped by the user and waiting for direction.
const (
	awaiting = " ⏺ Devin is awaiting instructions"
	stopped  = " ⏺ Action required"
)

// ReadScreen reads the conversation above the composer: the latest prompt,
// drawn on rows opening with ┃, and below it the answer and, once the turn
// is over, the status line. A stopped turn counts as one notice.
func (Cloud) ReadScreen(text string) agents.Screen {
	rows := strings.Split(strings.TrimRight(text, "\n"), "\n")
	screen := agents.Screen{Busy: busy(text)}
	top := slices.IndexFunc(rows, func(row string) bool { return strings.HasPrefix(row, "❭") })
	if top < 1 || !strings.HasPrefix(rows[top-1], "─") {
		return screen
	}
	first, last := -1, -1
	for index := top - 2; index >= 0; index-- {
		if strings.HasPrefix(rows[index], "┃ ") {
			if last < 0 {
				last = index
			}
			first = index
		} else if last >= 0 {
			break
		}
	}
	output := rows[:top-1]
	if last >= 0 {
		screen.Turn = strings.Join(trimRight(rows[first:last+1]), "\n")
		output = rows[last+1 : top-1]
	}
	// The status line is drawn last, under the turn's answer.
	var answer []string
	status := ""
	for _, row := range output {
		trimmed := strings.TrimSpace(row)
		switch {
		case trimmed == "":
			continue
		case strings.HasPrefix(row, awaiting), strings.HasPrefix(row, stopped):
			status = row
			continue
		case strings.HasPrefix(row, " ✓ "), strings.HasPrefix(row, " ✗ "), strings.HasPrefix(row, " ⏺ "):
			// What Devin did, not what it said.
		default:
			answer = append(answer, trimmed)
		}
		status = ""
	}
	if status != "" && !screen.Busy {
		screen.Ended = true
		screen.Reply = strings.Join(answer, "\n")
		if strings.HasPrefix(status, stopped) {
			screen.Notices = 1
		}
	}
	return screen
}

// ApplyScreen follows a cloud agent's turns from its screen: one begins when
// it shows busy, and ends when the status line is drawn under it. A new
// latest prompt already ended is a turn begun and ended between two reads.
// The latest prompt seen is kept in the agent's Prompt.
func (Cloud) ApplyScreen(a *agents.Agent, screen agents.Screen, now time.Time) bool {
	running := a.State == agents.Working || a.State == agents.Blocked
	switch {
	case a.Restored:
		// Read back after a restart, which keeps no prompt: what the screen
		// shows is no news, but it confirms the agent.
		a.Prompt, a.Restored = screen.Turn, false
		return true
	case screen.Busy:
		a.Prompt = screen.Turn
		if running {
			return false
		}
		a.Start("")
		a.Reply = ""
	case !screen.Ended:
		return false
	case running, screen.Turn != "" && screen.Turn != a.Prompt:
		if !running {
			a.Start("")
		}
		outcome := agents.OK
		if screen.Notices > 0 {
			outcome = agents.Aborted
		}
		a.Prompt, a.Reply = screen.Turn, screen.Reply
		a.End("", outcome)
	default:
		return false
	}
	a.Source, a.Since = agents.ScreenSource, now
	return true
}

var (
	_ agents.Program       = Cloud{}
	_ agents.ScreenWatcher = Cloud{}
	_ agents.Launcher      = Cloud{}
	_ agents.ScreenOnly    = Cloud{}
)

func trimRight(rows []string) []string {
	trimmed := make([]string, len(rows))
	for index, row := range rows {
		trimmed[index] = strings.TrimRight(row, " ")
	}
	return trimmed
}
