// Package codex is Codex as muxsy knows it: its hooks, its prompt and its
// session file.
package codex

import (
	_ "embed"
	"encoding/json"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/mux"
)

// Kind is the name Codex's hooks report under.
const Kind agents.Kind = "codex"

// Program is Codex.
type Program struct{}

//go:embed hooks.json
var hooks []byte

func (Program) Features() agents.Features {
	return agents.Features{Model: true, ConversationTuning: true}
}

func (Program) Command() []string { return []string{"codex"} }

func (Program) QuitKeys() []string { return []string{"/", "q", "u", "i", "t", "Enter"} }

// Resume is the resume subcommand on the session id; its own options take
// the tuning and MCP overrides that follow.
func (Program) Resume(command []string, c agents.Conversation) ([]string, bool) {
	if c.ID == "" {
		return nil, false
	}
	return append(slices.Clone(command), "resume", c.ID), true
}

// Fork starts a copy of the conversation with its fork subcommand. Codex
// keeps its sessions in one place, so dir needs nothing.
func (Program) Fork(command []string, c agents.Conversation, _ string) ([]string, error) {
	if c.ID == "" {
		return nil, agents.ErrNoConversation
	}
	return append(slices.Clone(command), "fork", c.ID), nil
}

// MCPArgs overrides config.toml for this run only. A JSON string or list of
// strings is also a TOML one. Codex starts MCP servers with a minimal
// environment, so env is all the server's own.
func (Program) MCPArgs(command []string, env map[string]string) []string {
	program, _ := json.Marshal(command[0])
	args, _ := json.Marshal(command[1:])
	overrides := []string{"-c", "mcp_servers.muxsy.command=" + string(program), "-c", "mcp_servers.muxsy.args=" + string(args)}
	for _, name := range slices.Sorted(maps.Keys(env)) {
		value, _ := json.Marshal(env[name])
		overrides = append(overrides, "-c", "mcp_servers.muxsy.env."+name+"="+string(value))
	}
	return overrides
}

// Adapter is Codex's hooks.json.
func (Program) Adapter() []byte { return hooks }

// hook is what Codex passes a command hook on stdin.
type hook struct {
	Event          string          `json:"hook_event_name"`
	Session        string          `json:"session_id"`
	TurnID         string          `json:"turn_id"`
	Tool           string          `json:"tool_name"`
	Source         string          `json:"source"`
	AgentID        string          `json:"agent_id"`
	Model          json.RawMessage `json:"model"`
	TranscriptPath string          `json:"transcript_path"`
	Cwd            string          `json:"cwd"`
	// LastMessage is the turn's answer, on Stop: Codex writes it to its
	// session file only after the hook runs.
	LastMessage string `json:"last_assistant_message"`
}

// FromHook reads a hook: turn_id names the turn, and the session source is
// the detail.
func (Program) FromHook(stdin []byte) (agents.Event, bool) {
	var payload hook
	if json.Unmarshal(stdin, &payload) != nil || payload.Event == "" {
		return agents.Event{}, false
	}
	event := agents.Event{
		Session: payload.Session, Event: payload.Event, Turn: payload.TurnID, Tool: payload.Tool,
		Selection: agents.Tuning{Model: agents.HookModel(payload.Model)},
		Detail:    payload.Source, Subagent: payload.AgentID, Transcript: payload.TranscriptPath, Dir: payload.Cwd,
	}
	// A subagent's stop carries the subagent's answer, not the turn's.
	if payload.Event == "Stop" {
		event.Reply = payload.LastMessage
	}
	return event, true
}

// question is the tool Codex asks the user a question with; no permission
// hook announces it.
const question = "request_user_input"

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
		// Codex runs one top-level turn at a time, so its Stop ends every
		// open turn, one whose own Stop was lost included.
		a.End("", agents.OK)
	case "SubagentStop":
		a.End(event.Turn, agents.OK)
	case "Interrupt":
		a.End("", agents.Aborted)
	case "SessionEnd":
		a.Set(agents.Exited, "")
	}
}

// dialog matches the screens that ask the user something, drawn at the left
// edge, where quoted output is not.
// A footer of key hints may lead with others, as the hook review's
// "t trust all · enter review · esc close" does.
var dialog = regexp.MustCompile(`(?m)^(?:› +\d+\.|\s*(?:[^·\n]{1,30} · )*enter [a-z]+(?: [a-z]+)* · esc [a-z]|\s*Press enter to (?:confirm|continue)\b|.*enter to submit answer\b)`)

func (Program) Composer(view mux.View) agents.Composer {
	return agents.PromptComposer(view, "›", dialog)
}

// event is a session file line; Codex ends each turn with an event holding
// its answer.
type event struct {
	Type    string `json:"type"`
	Payload struct {
		Type    string `json:"type"`
		Message string `json:"last_agent_message"`
	} `json:"payload"`
}

func (Program) LastReply(path string) (string, error) {
	var reply string
	err := agents.ReadTranscript(path, func(data []byte) {
		var line event
		if json.Unmarshal(data, &line) == nil && line.Type == "event_msg" && line.Payload.Type == "task_complete" {
			reply = strings.TrimSpace(line.Payload.Message)
		}
	})
	return reply, err
}
