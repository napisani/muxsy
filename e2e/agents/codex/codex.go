// Package codex is Codex as the end-to-end tests know it: a fake of its
// screen as Codex 0.164.0 draws it (see internal/agents/codex/testdata), the
// hooks its hooks.json configures, and its session file. The real one costs
// inference, so tests run it only in the conformance suite.
package codex

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/napisani/muxsy/e2e/agents"
)

// Agent is Codex.
type Agent struct{}

func (Agent) Program() agents.Program {
	return agents.Program{Name: "codex", Draw: draw, Report: report, Record: record, Interrupted: interrupted, Command: command, Resume: resume, QuitText: "/quit"}
}

// command answers `codex debug models` with a catalog of the real one's
// shape: one listed model, one hidden.
func command(args []string) (string, bool) {
	if len(args) != 2 || args[0] != "debug" || args[1] != "models" {
		return "", false
	}
	return `{"models":[{"slug":"gpt-e2e","visibility":"list","supported_reasoning_levels":[{"effort":"low"},{"effort":"high"},{"effort":"ultra"}]},` +
		`{"slug":"gpt-hidden","visibility":"hide","supported_reasoning_levels":[{"effort":"low"}]}]}` + "\n", true
}

func resume(args []string) (string, string) {
	if len(args) >= 2 && args[0] == "resume" {
		files, _ := filepath.Glob(filepath.Join(home(), "sessions", "*", "*", "*", "rollout-*-"+args[1]+".jsonl"))
		if len(files) == 1 {
			return args[1], files[0]
		}
	}
	return "", ""
}

func (Agent) Recordings() string { return filepath.Join("internal", "agents", "codex", "testdata") }

func (Agent) AdapterPath(home string) string { return filepath.Join(home, ".codex", "hooks.json") }

// MCPServer reads the -c overrides of mcp_servers.muxsy, whose values are
// TOML, written as JSON.
func (Agent) MCPServer(args []string) (agents.MCPServer, bool) {
	const prefix = "mcp_servers.muxsy."
	server := agents.MCPServer{Env: map[string]string{}}
	var program string
	var rest []string
	for index := 0; index+1 < len(args); index++ {
		if args[index] != "-c" || !strings.HasPrefix(args[index+1], prefix) {
			continue
		}
		key, value, _ := strings.Cut(strings.TrimPrefix(args[index+1], prefix), "=")
		switch {
		case key == "command":
			_ = json.Unmarshal([]byte(value), &program)
		case key == "args":
			_ = json.Unmarshal([]byte(value), &rest)
		case strings.HasPrefix(key, "env."):
			var text string
			_ = json.Unmarshal([]byte(value), &text)
			server.Env[strings.TrimPrefix(key, "env.")] = text
		}
	}
	if program == "" {
		return agents.MCPServer{}, false
	}
	server.Command = append([]string{program}, rest...)
	return server, true
}

// ReportsFailure: a failed turn runs Stop, as a turn that ended does.
func (Agent) ReportsFailure() bool { return false }

func (Agent) Resources() agents.ResourceSamples { return agents.ResourceSamples{} }

func (Agent) Fidelity() []agents.Step {
	return []agents.Step{
		{Wait: 3500 * time.Millisecond},
		{Text: "write it [ask]"},
		{Keys: []string{"Enter"}, State: "approval"},
		{Keys: []string{"Escape"}, State: "denied"},
	}
}

// AskingCommand keeps Codex in a read-only sandbox, asking before anything
// else.
func (Agent) AskingCommand() []string {
	return []string{"codex", "--sandbox", "read-only", "--ask-for-approval", "on-request"}
}

// Trust answers Codex's question about a new directory with its first
// choice, which trusts it. Hooks awaiting review are the user's to trust:
// trusting them writes their config.toml, and until then none of them runs.
func (Agent) Trust(screen string) ([]string, error) {
	switch {
	case strings.Contains(screen, "Hooks need review"), strings.Contains(screen, "need review before they can run"):
		return nil, errors.New("Codex has hooks awaiting review, so muxsy's may not run: open codex, run /hooks and trust them")
	case strings.Contains(screen, "Do you trust the contents of this directory"):
		return []string{"Enter"}, nil
	}
	return nil, nil
}

// started names the session file, as Codex does, by when the session began.
var started = time.Now()

func draw(s *agents.Session) ([]string, int, int) {
	draft, log, state, _ := s.Snapshot()
	header := []string{"╭───────────────────────────────╮", "│ >_ OpenAI Codex (fake)        │", "│    " + s.Dir, "╰───────────────────────────────╯", ""}
	var conversation []string
	for _, line := range log {
		switch line.Kind {
		case agents.Prompt:
			conversation = append(conversation, "› "+line.Text, "")
		case agents.Reply:
			conversation = append(conversation, "• "+line.Text, "")
		case agents.Note:
			conversation = append(conversation, "■ "+line.Text, "")
		case agents.Done:
			conversation = append(conversation, "  Worked for "+strings.Replace(line.Text, " · done ", " • ", 1), "")
		}
	}
	dialog, frame := s.Asked()
	switch state {
	case agents.Working:
		// The bullet shimmers while it works.
		conversation = append(conversation, shimmer[frame%len(shimmer)]+" Working (1s • esc to interrupt)")
	case agents.Asking:
		bottom := []string{"  Would you like to run the following command?", "", "  $ printf hello > probe.txt", "", "› 1. Yes, proceed (y)", "  2. Yes, and don't ask again for this command (p)", "  3. No, and tell Codex what to do differently (esc)", "", "  Press enter to confirm or esc to cancel"}
		return s.Layout(header, conversation, bottom), 0, s.Rows - 5
	case agents.Questioning, agents.Choosing:
		asked, footer := []string{"  Question 1/1", "  " + dialog.Question, ""}, "  enter to submit answer · esc to cancel"
		if state == agents.Choosing {
			// A dialog as Codex draws one that nothing reports, as a plugin's
			// or the question about trusting a folder.
			asked, footer = []string{"  " + dialog.Question, ""}, "  Press enter to confirm or esc to cancel"
		}
		options := agents.Options(dialog, "›")
		bottom := append(append(asked, options...), "", footer)
		return s.Layout(header, conversation, bottom), 0, s.Rows - 2 - len(options) + dialog.Cursor
	}
	composer := "› " + draft
	if draft == "" {
		// The placeholder is drawn faint, which muxsy tells from a draft.
		composer = "› \x1b[2mAsk Codex to do anything\x1b[0m"
	}
	bottom := []string{"", composer, "", "  gpt-fake · " + s.Dir}
	return s.Layout(header, conversation, bottom), 2 + len([]rune(draft)), s.Rows - 3
}

// shimmer is the bullet Codex redraws while it works.
var shimmer = []string{"•", "◦"}

func interrupted(s *agents.Session) {
	s.Append(agents.Line{Kind: agents.Note, Text: "Conversation interrupted - tell the model what to do differently."})
}

// hook is what Codex passes a command hook on stdin, as far as muxsy reads
// it.
type hook struct {
	Event          string `json:"hook_event_name"`
	SessionID      string `json:"session_id"`
	TranscriptPath string `json:"transcript_path"`
	Cwd            string `json:"cwd"`
	Model          string `json:"model"`
	PermissionMode string `json:"permission_mode"`
	Source         string `json:"source,omitempty"`
	TurnID         string `json:"turn_id,omitempty"`
	Prompt         string `json:"prompt,omitempty"`
	ToolName       string `json:"tool_name,omitempty"`
	LastMessage    string `json:"last_assistant_message,omitempty"`
}

func report(s *agents.Session, event agents.Event) {
	hooks := filepath.Join(home(), "hooks.json")
	run := func(name, subject string, payload hook) {
		payload.Event, payload.SessionID, payload.TranscriptPath, payload.Cwd = name, s.ID, transcript(s), s.Dir
		payload.Model, payload.PermissionMode = "gpt-fake", "default"
		agents.RunHooks(hooks, name, subject, payload)
	}
	switch event.Name {
	case agents.EventStart:
		run("SessionStart", "startup", hook{Source: "startup"})
	case agents.EventSubmit:
		run("UserPromptSubmit", "", hook{TurnID: event.Turn, Prompt: event.Prompt})
	case agents.EventTool:
		run("PreToolUse", "Bash", hook{TurnID: event.Turn, ToolName: "Bash"})
	case agents.EventAsk:
		run("PermissionRequest", "Bash", hook{TurnID: event.Turn, ToolName: "Bash"})
	case agents.EventApproved:
		run("PostToolUse", "Bash", hook{TurnID: event.Turn, ToolName: "Bash"})
	case agents.EventQuestion:
		// Codex asks through a tool no permission hook announces.
		run("PreToolUse", "request_user_input", hook{TurnID: event.Turn, ToolName: "request_user_input"})
	case agents.EventAnswered:
		run("PostToolUse", "request_user_input", hook{TurnID: event.Turn, ToolName: "request_user_input"})
	case agents.EventReply:
		run("Stop", "", hook{TurnID: event.Turn, LastMessage: event.Reply})
	case agents.EventFail:
		run("Stop", "", hook{TurnID: event.Turn})
	case agents.EventDenied, agents.EventInterrupt:
		// Codex reports a denied command as an interrupt.
		run("Interrupt", "", hook{TurnID: event.Turn})
	}
	// Codex reports no end of its session: muxsy sees its process go.
}

// home is $CODEX_HOME, else ~/.codex.
func home() string {
	if dir := os.Getenv("CODEX_HOME"); dir != "" {
		return dir
	}
	dir, _ := os.UserHomeDir()
	return filepath.Join(dir, ".codex")
}

// transcript is the session file, where Codex keeps it: by date, named for
// when the session began and its id.
func transcript(s *agents.Session) string {
	if s.ResumeFile != "" {
		return s.ResumeFile
	}
	return filepath.Join(home(), "sessions", started.Format("2006/01/02"), "rollout-"+started.Format("2006-01-02T15-04-05")+"-"+s.ID+".jsonl")
}

func record(s *agents.Session, role, text string) {
	item := map[string]any{"type": "UserMessage", "id": s.TurnID(), "content": []map[string]string{{"type": "text", "text": text}}}
	switch role {
	case "assistant":
		item = map[string]any{"type": "AgentMessage", "phase": "final_answer", "content": []map[string]string{{"type": "Text", "text": text}}}
	case "tool":
		item = map[string]any{"type": "CommandExecution", "command": []string{"/bin/sh", "-lc", text}, "status": "completed"}
	}
	payloads := []map[string]any{{"type": "item_completed", "item": item}}
	if role == "assistant" {
		payloads = append(payloads, map[string]any{"type": "task_complete", "last_agent_message": text})
	}
	for _, payload := range payloads {
		agents.AppendRecord(transcript(s), func(int) []byte {
			return agents.RecordLine(map[string]any{"timestamp": time.Now().UTC().Format(time.RFC3339Nano), "type": "event_msg", "payload": payload})
		})
	}
}
