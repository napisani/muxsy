// Package claude is Claude Code as the end-to-end tests know it: a fake of
// its screen as Claude Code 2.1.308 draws it with vim mode on (see
// internal/agents/claude/testdata), the hooks its settings file configures,
// and its session file. The real one costs inference, so tests run it only
// in the conformance suite.
package claude

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/napisani/muxsy/e2e/agents"
)

// Agent is Claude Code.
type Agent struct{}

func (Agent) Program() agents.Program {
	return agents.Program{Name: "claude", Draw: draw, Report: report, Record: record, Interrupted: interrupted, Resume: resume, QuitCtrlD: 2}
}

func resume(args []string) (string, string) {
	if at := slices.Index(args, "--resume"); at >= 0 && at+1 < len(args) && !slices.Contains(args, "--fork-session") {
		return args[at+1], ""
	}
	return "", ""
}

func (Agent) Recordings() string { return filepath.Join("internal", "agents", "claude", "testdata") }

func (Agent) AdapterPath(home string) string { return filepath.Join(home, ".claude", "settings.json") }

// DelayedStartPrompt captures the next start hook in record. Its prompt
// sends the report when release appears and keeps the turn busy until finish.
func (a Agent) DelayedStartPrompt(home, record, release, finish string) (string, error) {
	settings := fmt.Sprintf(`{"hooks":{
		"SessionStart":[{"hooks":[{"type":"command","command":"muxsy internal agent-event claude"}]}],
		"UserPromptSubmit":[{"hooks":[{"type":"command","command":%q}]}],
		"Stop":[{"hooks":[{"type":"command","command":"muxsy internal agent-event claude"}]}]
	}}`, fmt.Sprintf("cat > %q", record))
	if err := os.WriteFile(a.AdapterPath(home), []byte(settings), 0o600); err != nil {
		return "", err
	}
	// The delayed hook must still come from a process in the agent's pane.
	return fmt.Sprintf("first [shell until test -f %q; do sleep 0.02; done; "+
		"muxsy internal agent-event claude < %q; until test -f %q; do sleep 0.02; done]", release, record, finish), nil
}

// MCPServer reads --mcp-config, the JSON naming each server.
func (Agent) MCPServer(args []string) (agents.MCPServer, bool) {
	for index := 0; index+1 < len(args); index++ {
		if args[index] != "--mcp-config" {
			continue
		}
		var config struct {
			Servers map[string]struct {
				Command string            `json:"command"`
				Args    []string          `json:"args"`
				Env     map[string]string `json:"env"`
			} `json:"mcpServers"`
		}
		if json.Unmarshal([]byte(args[index+1]), &config) != nil {
			return agents.MCPServer{}, false
		}
		server, ok := config.Servers["muxsy"]
		return agents.MCPServer{Command: append([]string{server.Command}, server.Args...), Env: server.Env}, ok
	}
	return agents.MCPServer{}, false
}

// ReportsFailure: a failed turn runs StopFailure, not Stop.
func (Agent) ReportsFailure() bool { return true }

func (Agent) Resources() agents.ResourceSamples {
	return agents.ResourceSamples{Failure: "rate_limit"}
}

func (Agent) Fidelity() []agents.Step {
	return []agents.Step{
		{Wait: 3500 * time.Millisecond, State: "replied"},
		{Text: "write it [ask]"},
		{Keys: []string{"Enter"}, State: "approval"},
		{Keys: []string{"Escape"}, State: "denied"},
	}
}

// AskingCommand keeps Claude in its default permission mode, which asks
// before a write.
func (Agent) AskingCommand() []string { return []string{"claude", "--permission-mode", "default"} }

// Trust answers Claude's question about a new folder: its first choice
// leaves, so it moves to the second.
func (Agent) Trust(screen string) ([]string, error) {
	if strings.Contains(screen, "Yes, I trust this folder") {
		return []string{"Down", "Enter"}, nil
	}
	return nil, nil
}

// Records is Claude's project directory, named for dir.
func (Agent) Records(home, dir string) string {
	return filepath.Join(home, ".claude", "projects", project(dir))
}

// project is Claude's name for the directory a session ran in.
func project(dir string) string { return strings.NewReplacer("/", "-", ".", "-").Replace(dir) }

func draw(s *agents.Session) ([]string, int, int) {
	draft, log, state, exiting := s.Snapshot()
	header := []string{" ▐▛███▛█   Claude Code (fake)", "▝▜██████▀  e2e", " ▝▝   ▝▝   " + s.Dir, ""}
	var conversation []string
	for _, line := range log {
		switch line.Kind {
		case agents.Prompt:
			conversation = append(conversation, "❯ "+line.Text, "")
		case agents.Reply:
			conversation = append(conversation, "⏺ "+line.Text, "")
		case agents.Note:
			conversation = append(conversation, "  ⎿  "+line.Text)
		case agents.Done:
			conversation = append(conversation, "✻ Worked for "+line.Text, "")
		}
	}
	rule := strings.Repeat("─", s.Cols)
	dialog, frame := s.Asked()
	switch state {
	case agents.Working:
		// With vim mode in insert, the footer shows no busy hint; the glyph
		// turns while it works.
		conversation = append(conversation, spinner[frame%len(spinner)]+" Sprouting…")
	case agents.Questioning, agents.Choosing:
		asked := []string{rule, " ☐ File", "", " " + dialog.Question, ""}
		footer := " Enter to select · ↑/↓ to navigate · Esc to cancel"
		if state == agents.Choosing {
			// A dialog as Claude draws one that nothing reports, as a
			// plugin's or the question about trusting a folder.
			asked, footer = []string{rule, " " + dialog.Question, ""}, " Enter to confirm · Esc to cancel"
		}
		asked = append(append(asked, agents.Options(dialog, " ❯")...), "", footer)
		rows := s.Layout(header, append(conversation, asked...), nil)
		for index := len(rows) - 1; index >= 0; index-- {
			if strings.HasPrefix(rows[index], " ❯ ") {
				return rows, 1, index
			}
		}
		return rows, 0, 0
	case agents.Asking:
		// The dialog follows the conversation, as Claude draws it.
		dashes := strings.Repeat("╌", s.Cols)
		dialog := []string{"⏺ Write(probe.txt)", "", rule, " Create file", " probe.txt", dashes, "  1 hello", dashes, " Do you want to create probe.txt?", " ❯ 1. Yes", "   2. Yes, and switch to accept edits", "   3. No", "", " Esc to cancel · Tab to amend"}
		rows := s.Layout(header, append(conversation, dialog...), nil)
		for index := len(rows) - 1; index >= 0; index-- {
			if strings.HasPrefix(rows[index], " ❯ 1.") {
				return rows, 1, index
			}
		}
		return rows, 0, 0
	}
	footer := "  -- INSERT -- ⏸ manual mode on"
	if exiting {
		footer = "  Press Ctrl-C again to exit"
	}
	bottom := []string{rule, "❯ " + draft, rule, footer}
	return s.Layout(header, conversation, bottom), 2 + len([]rune(draft)), s.Rows - 3
}

// spinner is the glyph Claude turns while it works.
var spinner = []string{"·", "✢", "✳", "✶", "✻", "✽"}

// interrupted puts the prompt back in the composer, as Claude does with a
// turn interrupted before any output, and reports nothing.
func interrupted(s *agents.Session) {
	_, log, _, _ := s.Snapshot()
	if last := len(log) - 1; last >= 0 && log[last].Kind == agents.Prompt {
		s.Restore(log[last].Text)
	}
}

// hook is what Claude Code passes a command hook on stdin, as far as muxsy
// reads it.
type hook struct {
	Event            string            `json:"hook_event_name"`
	SessionID        string            `json:"session_id"`
	TranscriptPath   string            `json:"transcript_path"`
	Cwd              string            `json:"cwd"`
	PermissionMode   string            `json:"permission_mode"`
	Source           string            `json:"source,omitempty"`
	Model            string            `json:"model,omitempty"`
	Effort           map[string]string `json:"effort,omitempty"`
	PromptID         string            `json:"prompt_id,omitempty"`
	Prompt           string            `json:"prompt,omitempty"`
	ToolName         string            `json:"tool_name,omitempty"`
	NotificationType string            `json:"notification_type,omitempty"`
	LastMessage      string            `json:"last_assistant_message,omitempty"`
	Error            string            `json:"error,omitempty"`
	Reason           string            `json:"reason,omitempty"`
}

func report(s *agents.Session, event agents.Event) {
	home, _ := os.UserHomeDir()
	settings := filepath.Join(home, ".claude", "settings.json")
	run := func(name, subject string, payload hook) {
		payload.Event, payload.SessionID, payload.TranscriptPath, payload.Cwd = name, s.ID, transcript(s), s.Dir
		payload.PermissionMode = "default"
		switch name {
		case "PreToolUse", "PermissionRequest", "Stop":
			payload.Effort = map[string]string{"level": "medium"}
		}
		agents.RunHooks(settings, name, subject, payload)
	}
	switch event.Name {
	case agents.EventStart:
		run("SessionStart", "startup", hook{Source: "startup", Model: "claude-fake"})
	case agents.EventSubmit:
		run("UserPromptSubmit", "", hook{PromptID: event.Turn, Prompt: event.Prompt})
	case agents.EventTool:
		run("PreToolUse", event.Tool, hook{PromptID: event.Turn, ToolName: event.Tool})
	case agents.EventAsk:
		run("PermissionRequest", event.Tool, hook{PromptID: event.Turn, ToolName: event.Tool})
		run("Notification", "permission_prompt", hook{PromptID: event.Turn, NotificationType: "permission_prompt"})
	case agents.EventApproved:
		run("PostToolUse", event.Tool, hook{PromptID: event.Turn, ToolName: event.Tool})
	case agents.EventQuestion:
		// Claude asks through a tool, which needs permission like any other.
		const question = "AskUserQuestion"
		run("PreToolUse", question, hook{PromptID: event.Turn, ToolName: question})
		run("PermissionRequest", question, hook{PromptID: event.Turn, ToolName: question})
	case agents.EventAnswered:
		run("PostToolUse", "AskUserQuestion", hook{PromptID: event.Turn, ToolName: "AskUserQuestion"})
	case agents.EventReply:
		run("Stop", "", hook{PromptID: event.Turn, LastMessage: event.Reply})
	case agents.EventFail:
		run("StopFailure", "", hook{PromptID: event.Turn, Error: "rate_limit"})
	case agents.EventExit:
		run("SessionEnd", "", hook{Reason: "prompt_input_exit"})
	}
	// A denial and an interrupt reach no hook: Claude reports neither.
}

// transcript is the session file, where Claude keeps it: under the
// project's directory, named for the session.
func transcript(s *agents.Session) string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".claude", "projects", project(s.Dir), s.ID+".jsonl")
}

func record(s *agents.Session, role, text string) {
	message := map[string]any{"role": role, "content": text}
	switch role {
	case "assistant":
		message = map[string]any{"role": role, "stop_reason": "end_turn", "content": []map[string]string{{"type": "text", "text": text}}}
	case "tool":
		role = "assistant"
		message = map[string]any{"role": role, "stop_reason": "tool_use", "content": []map[string]any{
			{"type": "tool_use", "id": "call", "name": "Bash", "input": map[string]string{"command": text}},
		}}
	}
	agents.AppendRecord(transcript(s), func(place int) []byte {
		return agents.RecordLine(map[string]any{
			"type": role, "sessionId": s.ID, "uuid": strconv.Itoa(place), "parentUuid": agents.Before(place),
			"timestamp": time.Now().UTC().Format(time.RFC3339Nano), "message": message,
		})
	})
}
