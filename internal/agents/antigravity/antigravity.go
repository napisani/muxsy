// Package antigravity adapts Google's Antigravity CLI (agy).
package antigravity

import (
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/sys/unix"

	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/mux"
)

const Kind agents.Kind = "antigravity"

type Program struct{}

//go:embed hooks.json
var hooks []byte

func (Program) Adapter() []byte   { return hooks }
func (Program) Command() []string { return []string{"agy"} }

func (Program) Resume(command []string, c agents.Conversation) ([]string, bool) {
	if c.ID == "" {
		return nil, false
	}
	return append(slices.Clone(command), "--conversation", c.ID), true
}

func (Program) Features() agents.Features { return agents.Features{Model: true, Failure: true} }

func (Program) Efforts() []agents.Effort {
	return []agents.Effort{"none", "low", "medium", "high", "xhigh", "max"}
}

func (Program) TuneArgs(tuning agents.Tuning) []string {
	var args []string
	if tuning.Model != "" {
		args = append(args, "--model", tuning.Model)
	}
	if tuning.Effort != "" {
		args = append(args, "--effort", string(tuning.Effort))
	}
	return args
}

type hook struct {
	Name       string `json:"hookEventName"`
	Session    string `json:"conversationId"`
	Dir        string `json:"cwd"`
	Transcript string `json:"transcriptPath"`
	Model      string `json:"modelName"`
	Reason     string `json:"terminationReason"`
}

const turnFailed = "antigravity_turn_failed"

func (Program) FromHook(stdin []byte) (agents.Event, bool) {
	var h hook
	if json.Unmarshal(stdin, &h) != nil || h.Session == "" {
		return agents.Event{}, false
	}
	e := agents.Event{Event: h.Name, Session: h.Session, Dir: h.Dir}
	if home, err := os.UserHomeDir(); err == nil && validSession.MatchString(h.Session) &&
		h.Transcript == filepath.Join(brain(home), transcriptName(h.Session)) {
		e.Transcript = h.Transcript
	}
	switch h.Name {
	case "SessionStart", "PreInvocation":
	case "Stop":
		e.Detail = h.Reason
		switch h.Reason {
		case "ERROR", "MAX_INVOCATIONS", "MAX_FORCED_INVOCATIONS", "MAX_TOKEN_BUDGET_EXCEEDED":
			e.Resources.Failure = turnFailed
		}
	default:
		return agents.Event{}, false
	}
	e.Selection.Model = h.Model
	return e, true
}

func (Program) Report(a *agents.Agent, e agents.Event) {
	switch e.Event {
	case "SessionStart":
		if a.State == "" || a.State == agents.Unknown || a.State == agents.Exited {
			a.Ready()
		}
	case "PreInvocation":
		// Antigravity invokes the model again after every round of tools.
		if a.State != agents.Working {
			a.Start("")
		}
	case "Stop":
		outcome := agents.OK
		if e.Detail == "USER_CANCELED" {
			outcome = agents.Aborted
		} else if e.Resources.Failure != "" {
			a.Resources.Failure = e.Resources.Failure
			outcome = agents.Errored
		}
		a.End("", outcome)
	}
}

var dialog = regexp.MustCompile(`(?i)^(?:Select login method:|↑/↓ (?:navigate|select)\b|.*\?\s*\[y/n\]\s*)`)

func composerFooter(row string) (idle, busy bool) {
	row = strings.TrimSpace(row)
	return strings.HasPrefix(row, "? for shortcuts"), strings.HasPrefix(row, "esc to cancel")
}

func (Program) Composer(view mux.View) agents.Composer {
	rows, typed := strings.Split(view.Screen, "\n"), strings.Split(view.Typed, "\n")
	composer := readComposer(view, rows, typed)
	if composer.Found {
		return composer
	}
	for i := max(0, view.Y-4); i < min(len(rows), view.Y+5); i++ {
		if dialog.MatchString(strings.TrimSpace(rows[i])) {
			return agents.Composer{Dialog: true}
		}
	}
	return composer
}

func readComposer(view mux.View, rows, typed []string) agents.Composer {
	if view.Y < 1 || view.Y >= len(rows)-2 || len(rows) != len(typed) {
		return agents.Composer{}
	}
	for top := view.Y; top >= 1; top-- {
		if !strings.HasPrefix(rows[top], ">") || !rule(rows[top-1]) {
			continue
		}
		for end := view.Y + 1; end+1 < len(rows); end++ {
			if !rule(rows[end]) {
				continue
			}
			idle, busy := composerFooter(rows[end+1])
			if (!idle && !busy) || (top == view.Y && view.X < 1) {
				return agents.Composer{}
			}
			draft := strings.TrimSpace(strings.TrimPrefix(typed[top], ">")) != ""
			for _, row := range typed[top+1 : end] {
				draft = draft || strings.TrimSpace(row) != ""
			}
			return agents.Composer{Found: true, Draft: draft, Busy: busy}
		}
	}
	return agents.Composer{}
}

func rule(row string) bool {
	return strings.HasPrefix(strings.TrimSpace(row), "────")
}

var validSession = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)

func brain(home string) string {
	return filepath.Join(home, ".gemini", "antigravity-cli", "brain")
}

func transcriptName(session string) string {
	return filepath.Join(session, ".system_generated", "logs", "transcript.jsonl")
}

const maxTranscript = 64 << 20

// openTranscript opens the transcript a hook named, which must be one
// Antigravity keeps: a hook's payload is not trusted to name any file.
func openTranscript(path string) (*os.File, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, agents.ErrNoTranscript
	}
	dir := brain(home)
	rel, err := filepath.Rel(dir, path)
	session, _, _ := strings.Cut(rel, string(filepath.Separator))
	if err != nil || !validSession.MatchString(session) || rel != transcriptName(session) {
		return nil, agents.ErrNoTranscript
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, agents.ErrNoTranscript
	}
	defer root.Close()
	file, err := root.OpenFile(rel, os.O_RDONLY|unix.O_NONBLOCK|unix.O_NOFOLLOW, 0)
	if err != nil {
		return nil, agents.ErrNoTranscript
	}
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		_ = file.Close()
		return nil, agents.ErrNoTranscript
	}
	return file, nil
}

func (Program) LastReply(path string) (string, error) {
	file, err := openTranscript(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	return readReply(file)
}

func readReply(input io.Reader) (string, error) {
	var reply string
	bounded := &io.LimitedReader{R: input, N: maxTranscript + 1}
	err := agents.ScanTranscript(bounded, func(data []byte) {
		var step struct {
			Type    string            `json:"type"`
			Content string            `json:"content"`
			Tools   []json.RawMessage `json:"tool_calls"`
		}
		if json.Unmarshal(data, &step) != nil {
			return
		}
		switch {
		case step.Type == "USER_INPUT", step.Type == "PLANNER_RESPONSE" && len(step.Tools) != 0:
			reply = ""
		case step.Type == "PLANNER_RESPONSE" && strings.TrimSpace(step.Content) != "":
			reply = strings.TrimSpace(step.Content)
		}
	})
	if bounded.N == 0 {
		return "", errors.New("Antigravity transcript exceeds the read limit")
	}
	return reply, err
}

var (
	_ agents.Program  = Program{}
	_ agents.Hooks    = Program{}
	_ agents.Launcher = Program{}
	_ agents.Resumer  = Program{}
	_ agents.Tuner    = Program{}
)
