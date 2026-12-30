// Package devin is Devin's CLI as the end-to-end tests know it, in both its
// modes: a fake of its screen as Devin 3000.18.2 draws it (see
// internal/agents/devin/testdata), the hooks its config.json configures, and
// its transcript; and a fake of `devin --cloud`, which draws the same screen
// and reports nothing. The real one costs inference, so tests run it only in
// the conformance suite.
package devin

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/napisani/muxsy/e2e/agents"
)

// Agent is Devin running here.
type Agent struct{}

func (Agent) Program() agents.Program {
	return agents.Program{Name: "devin", Draw: draw, Report: report, Record: record, Interrupted: interrupted, Command: command, Resume: resume, QuitCtrlD: 1}
}

func (Agent) Recordings() string { return filepath.Join("internal", "agents", "devin", "testdata") }

// AdapterPath is Devin's user config, where XDG_CONFIG_HOME puts it.
func (Agent) AdapterPath(home string) string {
	return filepath.Join(home, ".config", "devin", "config.json")
}

// MCPServer: Devin takes no MCP server for one run.
func (Agent) MCPServer([]string) (agents.MCPServer, bool) { return agents.MCPServer{}, false }

// ReportsFailure: Devin's hooks have no event for a failed turn.
func (Agent) ReportsFailure() bool { return false }

func (Agent) Resources() agents.ResourceSamples { return agents.ResourceSamples{} }

func (Agent) Fidelity() []agents.Step {
	return []agents.Step{
		{Wait: 3500 * time.Millisecond, State: "replied"},
		{Text: "write it [ask]"},
		{Keys: []string{"Enter"}, State: "approval"},
		{Keys: []string{"Escape"}, State: "denied"},
	}
}

// AskingCommand starts Devin in its normal permission mode, which asks
// before a write.
func (Agent) AskingCommand() []string { return []string{"devin", "--permission-mode", "normal"} }

// Trust answers Devin's question about a new directory with its first
// choice, which trusts it.
func (Agent) Trust(screen string) ([]string, error) {
	if strings.Contains(screen, "Do you trust the authors of this directory?") {
		return []string{"Enter"}, nil
	}
	return nil, nil
}

// command answers `devin models list --format json` with a list of the real
// one's shape.
func command(args []string) (string, bool) {
	if !slices.Equal(args, []string{"models", "list", "--format", "json"}) {
		return "", false
	}
	return `{"families":[{"family_uid":"swe-e2e","slug":"swe-e2e","variants":[{"model_uid":"swe-e2e-low"},{"model_uid":"swe-e2e-high"}]}]}` + "\n", true
}

func resume(args []string) (string, string) {
	if at := slices.Index(args, "-r"); at >= 0 && at+1 < len(args) {
		return args[at+1], transcript(args[at+1])
	}
	return "", ""
}

// hook is what Devin passes a command hook on stdin, as far as muxsy reads
// it: no directory and no session file.
type hook struct {
	Event       string            `json:"hook_event_name"`
	Source      string            `json:"source,omitempty"`
	Prompt      string            `json:"prompt,omitempty"`
	ToolName    string            `json:"tool_name,omitempty"`
	ToolInput   map[string]string `json:"tool_input,omitempty"`
	LastMessage string            `json:"last_assistant_message,omitempty"`
	StopActive  *bool             `json:"stop_hook_active,omitempty"`
	Reason      string            `json:"reason,omitempty"`
	SessionID   string            `json:"session_id"`
	PromptID    string            `json:"prompt_id,omitempty"`
}

// exec is the tool Devin runs commands with, and asks approval for.
const exec = "exec"

func report(s *agents.Session, event agents.Event) {
	home, _ := os.UserHomeDir()
	config := os.Getenv("XDG_CONFIG_HOME")
	if config == "" {
		config = filepath.Join(home, ".config")
	}
	// Devin names the project for every hook it runs, and runs Claude Code's
	// hooks as well as its own.
	_ = os.Setenv("DEVIN_PROJECT_DIR", s.Dir)
	run := func(name, subject string, payload hook) {
		payload.Event, payload.SessionID = name, s.ID
		agents.RunHooks(filepath.Join(config, "devin", "config.json"), name, subject, payload)
		agents.RunHooks(filepath.Join(home, ".claude", "settings.json"), name, subject, payload)
	}
	command := map[string]string{"command": "printf hello > probe.txt"}
	stopped := false
	switch event.Name {
	case agents.EventStart:
		source := "startup"
		if s.ResumeFile != "" {
			source = "resume"
		}
		run("SessionStart", source, hook{Source: source})
	case agents.EventSubmit:
		run("UserPromptSubmit", "", hook{PromptID: event.Turn, Prompt: event.Prompt, Source: "user"})
	case agents.EventTool:
		run("PreToolUse", exec, hook{PromptID: event.Turn, ToolName: exec, ToolInput: command})
	case agents.EventAsk:
		run("PermissionRequest", exec, hook{PromptID: event.Turn, ToolName: exec, ToolInput: command})
	case agents.EventApproved:
		run("PostToolUse", exec, hook{PromptID: event.Turn, ToolName: exec, ToolInput: command})
	case agents.EventQuestion:
		run("PreToolUse", question, hook{PromptID: event.Turn, ToolName: question})
	case agents.EventAnswered:
		run("PostToolUse", question, hook{PromptID: event.Turn, ToolName: question})
	case agents.EventReply:
		run("Stop", "", hook{PromptID: event.Turn, LastMessage: event.Reply, StopActive: &stopped})
	case agents.EventFail:
		run("Stop", "", hook{PromptID: event.Turn, StopActive: &stopped})
	case agents.EventExit:
		run("SessionEnd", "", hook{PromptID: s.TurnID(), Reason: "prompt_input_exit"})
	}
	// A denial and an interrupt reach no hook: Devin reports neither.
}

// question is the tool Devin asks the user a question with.
const question = "ask_user_question"

// transcript is where Devin keeps a session's transcript: under its data
// directory, named for the session.
func transcript(id string) string {
	data := os.Getenv("XDG_DATA_HOME")
	if data == "" {
		home, _ := os.UserHomeDir()
		data = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(data, "devin", "cli", "transcripts", id+".json")
}

// step is one step of Devin's transcript, an ATIF document it writes whole.
type step struct {
	ID      int        `json:"step_id"`
	At      time.Time  `json:"timestamp"`
	Source  string     `json:"source"`
	Message string     `json:"message"`
	Tools   []toolCall `json:"tool_calls,omitempty"`
}

type toolCall struct {
	Name      string            `json:"function_name"`
	Arguments map[string]string `json:"arguments"`
}

func record(s *agents.Session, role, text string) {
	path := transcript(s.ID)
	var file struct {
		Schema  string `json:"schema_version"`
		Session string `json:"session_id"`
		Steps   []step `json:"steps"`
	}
	if data, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(data, &file)
	}
	next := step{ID: len(file.Steps) + 1, At: time.Now().UTC(), Source: "agent", Message: text}
	switch role {
	case "user":
		next.Source = "user"
	case "tool":
		next.Message, next.Tools = "", []toolCall{{Name: "exec", Arguments: map[string]string{"command": text}}}
	}
	file.Schema, file.Session = "ATIF-v1.7", s.ID
	file.Steps = append(file.Steps, next)
	data, _ := json.Marshal(file)
	_ = os.MkdirAll(filepath.Dir(path), 0o700)
	_ = os.WriteFile(path, data, 0o600)
}

// canceled is the notice Devin shows when the user denies an action or
// interrupts a turn.
const canceled = "Canceled. What should Devin do?"

// failed is a note of an error; Devin answers any other, a denial or an
// interrupt, with its cancel notice.
func failed(line agents.Line) bool { return strings.HasPrefix(line.Text, "API Error") }

func interrupted(s *agents.Session) {
	s.Append(agents.Line{Kind: agents.Note, Text: canceled})
}

func draw(s *agents.Session) ([]string, int, int) {
	return screen(s, false)
}

// grey is how Devin draws its composer's placeholder.
func grey(text string) string { return "\x1b[38;2;128;128;128m" + text + "\x1b[39m" }

// logo is the header Devin draws above the conversation.
var logo = []string{"⠀⣴⣾⣶⡄⠀⠀⠀⠀", "⠀⠛⠿⠟⠻⣶⣾⣶⡄  Devin CLI (fake)", "⠀⣤⣶⣦⣴⠿⢿⠿⠃  e2e", ""}

// spinner is the glyph Devin turns while it works.
var spinner = []string{"⣄⠀", "⠀⣠", "⢀⡄", "⠘⠁"}

// screen draws Devin's screen, in its cloud mode or not: the same composer
// and dialogs, but a cloud session's status line under its latest turn in
// place of the directory.
func screen(s *agents.Session, cloud bool) ([]string, int, int) {
	draft, log, state, _ := s.Snapshot()
	var conversation []string
	for _, line := range log {
		switch line.Kind {
		case agents.Prompt:
			// Devin stamps the time a prompt was sent at its row's end; muxsy
			// reads the row whole, and a stamp drawn afresh would move it.
			conversation = append(conversation, "")
			for _, row := range strings.Split(line.Text, "\n") {
				conversation = append(conversation, "┃ "+row)
			}
			conversation = append(conversation, "")
		case agents.Reply:
			conversation = append(conversation, " "+line.Text, "")
		case agents.Note:
			switch {
			case failed(line):
				conversation = append(conversation, " ✗ "+line.Text, "")
			case !cloud:
				conversation = append(conversation, " ✱ "+canceled, "")
			}
		}
	}
	dialog, frame := s.Asked()
	switch state {
	case agents.Working:
		elapsed := strconv.Itoa(frame/3) + "s"
		conversation = append(conversation, spinner[frame%len(spinner)]+" Thinking · "+elapsed+" (esc twice to interrupt)")
	case agents.Asking:
		asked := []string{" ⏺ Running command", " └ $ printf hello > probe.txt", "", "┃ Allow  Write(probe.txt)", "  Accept edits mode", "  Bypass mode", "  Deny", "", "↑↓ select · e edit · ↵ confirm · esc cancel"}
		return s.Layout(logo, conversation, asked), 2, s.Rows - len(asked) + 3
	case agents.Questioning, agents.Choosing:
		asked := []string{"  File › " + dialog.Question, ""}
		footer := "↑↓ select · ↵ confirm · ? help me out · esc cancel"
		if state == agents.Choosing {
			// A dialog nothing reports, drawn as Devin draws its question
			// about trusting a directory.
			asked, footer = []string{" ✱ " + dialog.Question, ""}, " ↑↓ select · ↵ confirm · esc cancel"
		}
		first := len(asked)
		asked = append(append(asked, agents.Options(dialog, "┃")...), "", footer)
		return s.Layout(logo, conversation, asked), 2, s.Rows - len(asked) + first + dialog.Cursor
	}
	if state == agents.Idle {
		said := slices.DeleteFunc(slices.Clone(log), func(line agents.Line) bool { return line.Kind == agents.Done })
		switch {
		case !cloud:
			conversation = append(conversation, " ⏺ "+s.Dir)
		case len(said) > 0 && said[len(said)-1].Kind == agents.Note && !failed(said[len(said)-1]):
			conversation = append(conversation, " ⏺ Action required: Provide instructions")
		case len(said) > 0:
			conversation = append(conversation, " ⏺ Devin is awaiting instructions")
		}
	}
	composer := "❭ " + draft
	switch {
	case draft != "":
	case state == agents.Working:
		composer = "❭ " + grey("Guide Devin while it works")
	default:
		composer = "❭ " + grey("Ask Devin to build features, fix bugs, or work on your code")
	}
	rule := strings.Repeat("─", s.Cols)
	footer := "SWE-fake"
	if cloud {
		footer = "Cloud · Ultra"
	}
	bottom := []string{rule, composer, rule, footer}
	return s.Layout(logo, conversation, bottom), 2 + len([]rune(draft)), s.Rows - 3
}

// Cloud is Devin driving a Devin Cloud session: the same screen, but its
// hooks run on the session's machine, so it reports nothing here and keeps
// no transcript.
type Cloud struct{}

func (Cloud) Program() agents.Program {
	return agents.Program{
		Name: "devin-cloud", Draw: drawCloud, Report: func(*agents.Session, agents.Event) {}, Record: func(*agents.Session, string, string) {},
		Interrupted: interrupted, QuitCtrlD: 1, Think: 700 * time.Millisecond,
	}
}

func drawCloud(s *agents.Session) ([]string, int, int) { return screen(s, true) }

func (Cloud) Recordings() string {
	return filepath.Join("internal", "agents", "devin", "testdata", "cloud")
}

// AdapterPath is Devin's config, which serves both modes.
func (Cloud) AdapterPath(home string) string { return Agent{}.AdapterPath(home) }

func (Cloud) MCPServer([]string) (agents.MCPServer, bool) { return agents.MCPServer{}, false }

func (Cloud) ReportsFailure() bool { return false }

func (Cloud) Resources() agents.ResourceSamples { return agents.ResourceSamples{} }

func (Cloud) Fidelity() []agents.Step {
	return []agents.Step{
		{Wait: 3500 * time.Millisecond, State: "replied"},
		{Text: "go on [slow 10s]"},
		{Keys: []string{"Enter"}, Wait: time.Second},
		{Keys: []string{"Escape"}, State: "interrupted"},
	}
}

var (
	_ agents.Agent    = Agent{}
	_ agents.Approver = Agent{}
	_ agents.Truster  = Agent{}
	_ agents.Agent    = Cloud{}
)
