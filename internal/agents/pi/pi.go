// Package pi is Pi as muxsy knows it: its extension, its editor and its
// session file.
package pi

import (
	"cmp"
	_ "embed"
	"regexp"
	"slices"

	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/mux"
)

// Kind is the name Pi's extension reports under.
const Kind agents.Kind = "pi"

// Program is Pi.
type Program struct{}

//go:embed bundled/muxsy-agent-state.js
var extension []byte

func (Program) Features() agents.Features {
	return agents.Features{Model: true, Context: true, Usage: true, Duration: true, Compaction: true, Effort: true, ConversationTuning: true}
}

func (Program) Command() []string { return []string{"pi"} }

func (Program) QuitKeys() []string { return []string{"C-d"} }

// Resume starts Pi on its session file, else its session id, which --session
// takes as well.
func (Program) Resume(command []string, c agents.Conversation) ([]string, bool) {
	session := c.Transcript
	if session == "" {
		session = c.ID
	}
	if session == "" {
		return nil, false
	}
	return append(slices.Clone(command), "--session", session), true
}

// Fork starts a new session from a copy of the session file, else of the
// session by its id. Pi opens a session file from any directory.
func (Program) Fork(command []string, c agents.Conversation, _ string) ([]string, error) {
	session := cmp.Or(c.Transcript, c.ID)
	if session == "" {
		return nil, agents.ErrNoConversation
	}
	return append(slices.Clone(command), "--fork", session), nil
}

// Adapter is the extension that reports Pi's turns.
func (Program) Adapter() []byte { return extension }

func (Program) Report(a *agents.Agent, event agents.Event) {
	switch event.Event {
	case "session_start":
		// Pi numbers turns from one again each time it loads the extension.
		a.Ended = nil
		a.Ready()
	case "agent_start":
		// A later report of this turn may have stood in for it already.
		if !slices.Contains(a.Ended, event.Turn) {
			a.Start(event.Turn)
		}
	case "tool_execution_start":
		startUnseen(a, event.Turn)
		a.Tool = event.Tool
		if a.State != agents.AwaitingInput {
			a.Set(agents.Working, "")
		}
	case "ui_prompt_start":
		a.Set(agents.AwaitingInput, "")
	case "ui_prompt_end":
		a.Resume()
	case "agent_settled":
		startUnseen(a, event.Turn)
		a.End("", agents.Outcome(event.Detail))
	case "session_shutdown":
		a.Set(agents.Exited, "")
	}
}

// startUnseen begins turn when its agent_start was lost: a send held behind
// an unconfirmed one waits for a turn counted as begun. Turn 0 is no turn.
func startUnseen(a *agents.Agent, turn string) {
	if turn != "" && turn != "0" && !slices.Contains(a.Turns, turn) && !slices.Contains(a.Ended, turn) {
		a.Start(turn)
	}
}

func (Program) ReportsDialogs() {}

// Extension menus may replace the editor without emitting ui_prompt_start.
var menu = regexp.MustCompile(`(?m)^ *→ +[0-9]+\. `)

func (Program) Composer(view mux.View) agents.Composer {
	editor := agents.RuledComposer(view, nil)
	if !editor.Found {
		editor.Dialog = menu.MatchString(view.Screen)
	}
	return editor
}

func (Program) LastReply(path string) (string, error) {
	return agents.MessageReply(path, func(lineType string) bool { return lineType == "message" })
}
