// Package devin is Devin's CLI as muxsy knows it, in its two modes: Program
// runs the agent here (`devin`), with hooks, a composer and a transcript;
// Cloud drives a Devin Cloud session (`devin --cloud`), whose hooks run on
// the session's own machine, so muxsy reads it from the screen alone. Both
// draw the same terminal UI.
package devin

import (
	_ "embed"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/mux"
)

// Kind is the name Devin's hooks report under.
const Kind agents.Kind = "devin"

// Program is Devin running here.
type Program struct{}

//go:embed hooks.json
var hooks []byte

// Command starts Devin. It is no Quitter: its hooks run in a child of the
// process its pane runs, which restart requires the agent to be.
func (Program) Command() []string { return []string{"devin"} }

// Resume reopens the conversation by its session id, which Devin finds from
// any directory.
func (Program) Resume(command []string, c agents.Conversation) ([]string, bool) {
	if c.ID == "" {
		return nil, false
	}
	return append(slices.Clone(command), "-r", c.ID), true
}

// Adapter is the settings holding Devin's hooks, under "hooks" as its
// config.json keeps them.
func (Program) Adapter() []byte { return hooks }

// RanHook: Devin also runs the hooks in Claude Code's settings, by default,
// and sets DEVIN_PROJECT_DIR for every hook it runs.
func (Program) RanHook(getenv func(string) string) bool {
	return getenv("DEVIN_PROJECT_DIR") != ""
}

// hook is what Devin passes a command hook on stdin. It names no
// directory and no session file.
type hook struct {
	Event    string `json:"hook_event_name"`
	Session  string `json:"session_id"`
	PromptID string `json:"prompt_id"`
	Tool     string `json:"tool_name"`
	Source   string `json:"source"`
	// LastMessage is the turn's answer, on Stop.
	LastMessage string `json:"last_assistant_message"`
}

// FromHook reads a hook: prompt_id names the turn, and the session source is
// the detail. The session file is found from the session id.
func (Program) FromHook(stdin []byte) (agents.Event, bool) {
	var payload hook
	if json.Unmarshal(stdin, &payload) != nil || payload.Event == "" {
		return agents.Event{}, false
	}
	event := agents.Event{
		Session: payload.Session, Event: payload.Event, Turn: payload.PromptID, Tool: payload.Tool,
		Detail: payload.Source, Transcript: transcript(os.Getenv, payload.Session),
	}
	if payload.Event == "Stop" {
		event.Reply = payload.LastMessage
	}
	return event, true
}

// transcript is where Devin keeps a session's transcript: under its data
// directory, which XDG_DATA_HOME moves, named for the session id.
func transcript(getenv func(string) string, session string) string {
	if session == "" || session != filepath.Base(session) || strings.HasPrefix(session, ".") {
		return ""
	}
	data := getenv("XDG_DATA_HOME")
	if data == "" {
		home := getenv("HOME")
		if home == "" {
			return ""
		}
		data = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(data, "devin", "cli", "transcripts", session+".json")
}

// question is the tool Devin asks the user a question with; no permission
// hook announces it.
const question = "ask_user_question"

func (Program) Report(a *agents.Agent, event agents.Event) {
	switch event.Event {
	case "SessionStart":
		a.Ready()
	case "UserPromptSubmit":
		a.Start(event.Turn)
	case "PreToolUse":
		a.Tool = event.Tool
		if event.Tool == question {
			a.Set(agents.AwaitingInput, "")
			return
		}
		a.Set(agents.Working, "")
	case "PostToolUse":
		a.Tool = event.Tool
		a.Set(agents.Working, "")
	case "PermissionRequest":
		a.Tool = event.Tool
		a.Waiting(question)
	case "Stop":
		// A message sent to guide a running turn reports a submit of its
		// own, and the turn's one Stop ends both.
		a.End("", agents.OK)
	case "SessionEnd":
		a.Set(agents.Exited, "")
	}
}

func (Program) Composer(view mux.View) agents.Composer { return composer(view) }

// transcriptFile is the part of Devin's transcript, an ATIF document written
// whole, that holds the conversation.
type transcriptFile struct {
	Steps []struct {
		ID      int       `json:"step_id"`
		At      time.Time `json:"timestamp"`
		Source  string    `json:"source"`
		Message string    `json:"message"`
		Tools   []struct {
			Name      string          `json:"function_name"`
			Arguments json.RawMessage `json:"arguments"`
		} `json:"tool_calls"`
	} `json:"steps"`
}

// maxTranscript bounds a transcript, which is read whole.
const maxTranscript = 256 << 20

func readTranscript(path string) (transcriptFile, error) {
	var steps transcriptFile
	file, size, err := agents.OpenRecord(path)
	if err != nil {
		return steps, err
	}
	defer file.Close()
	if size > maxTranscript {
		return steps, errors.New("Devin's transcript exceeds the read limit")
	}
	return steps, json.NewDecoder(file).Decode(&steps)
}

// LastReply is what the agent said last, after the last prompt: the turn's
// answer, which follows its tool calls.
func (Program) LastReply(path string) (string, error) {
	file, err := readTranscript(path)
	if err != nil {
		return "", err
	}
	reply := ""
	for _, step := range file.Steps {
		switch {
		case step.Source == "user":
			reply = ""
		case step.Source == "agent" && strings.TrimSpace(step.Message) != "":
			reply = strings.TrimSpace(step.Message)
		}
	}
	return reply, nil
}

// Canceled is the notice Devin shows when a turn ends because the user
// denied an action or interrupted it; no hook reports either.
const Canceled = "✱ Canceled. What should Devin do?"

// ReadScreen counts the cancel notices; Devin draws its busy hint as
// "(esc twice to interrupt)".
func (Program) ReadScreen(text string) agents.Screen {
	return agents.Screen{Notices: strings.Count(text, Canceled), Busy: busy(text)}
}

// ApplyScreen settles an agent as aborted when its screen shows one more
// cancel notice than when its turn began: the notice stays on screen after
// a later prompt, so only a new one counts.
func (Program) ApplyScreen(a *agents.Agent, screen agents.Screen, now time.Time) bool {
	if a.State != agents.Working && a.State != agents.AwaitingApproval && a.State != agents.AwaitingInput {
		a.Interrupts = screen.Notices
		return false
	}
	// Notices scrolling off the screen lower the count a new one must pass.
	a.Interrupts = min(a.Interrupts, screen.Notices)
	if screen.Notices <= a.Interrupts {
		return false
	}
	a.Interrupts = screen.Notices
	a.End("", agents.Aborted)
	a.Source, a.Since = agents.ScreenSource, now
	return true
}

// dialog matches the key hints under every question Devin asks: trusting a
// directory, approving an action, answering a question.
var dialog = regexp.MustCompile(`(?m)^ ?↑↓ select · `)

// composer reads Devin's composer, which opens with ❭ between two rules.
func composer(view mux.View) agents.Composer {
	return agents.PromptComposer(view, "❭", dialog)
}

// busyHint is the end of the row Devin draws while a turn runs, below its
// spinner: "Thinking · 3s (esc twice to interrupt)".
var busyHint = regexp.MustCompile(`(?m)\(esc (?:twice|again) to interrupt\)\s*$`)

func busy(text string) bool { return busyHint.MatchString(text) }

var (
	_ agents.Program       = Program{}
	_ agents.Hooks         = Program{}
	_ agents.HookImporter  = Program{}
	_ agents.ScreenWatcher = Program{}
	_ agents.Launcher      = Program{}
	_ agents.Resumer       = Program{}
)
