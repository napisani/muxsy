// Package pi is Pi as the end-to-end tests know it: a fake of its screen
// as Pi 1.4.0 draws it (see internal/agents/pi/testdata), its session file,
// and its extensions, which it runs in Node as Pi does, so the muxsy
// extension under test is the one installed. The real one costs inference,
// so tests run it only in the conformance suite.
package pi

import (
	"bufio"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/e2e/agents"
)

//go:embed host.mjs
var host []byte

// Agent is Pi.
type Agent struct{}

func (Agent) Program() agents.Program {
	return agents.Program{Name: "pi", Draw: draw, Report: report, Record: record, Interrupted: func(*agents.Session) {}, Command: command, Resume: resume, QuitCtrlD: 1}
}

// command answers `pi --list-models` with a table of the real one's shape.
func command(args []string) (string, bool) {
	if len(args) != 1 || args[0] != "--list-models" {
		return "", false
	}
	return "provider       model          context  max-out  thinking  images\n" +
		"anthropic      claude-e2e     1M       128K     yes       yes\n" +
		"openrouter     vendor/small   128K     8K       no        no\n", true
}

func resume(args []string) (string, string) {
	if at := slices.Index(args, "--session"); at >= 0 && at+1 < len(args) {
		file := args[at+1]
		if _, id, ok := strings.Cut(strings.TrimSuffix(filepath.Base(file), ".jsonl"), "_"); ok {
			return id, file
		}
	}
	return "", ""
}

func (Agent) Recordings() string { return filepath.Join("internal", "agents", "pi", "testdata") }

func (Agent) AdapterPath(home string) string {
	return filepath.Join(home, ".pi", "agent", "extensions", "muxsy-agent-state.ts")
}

// MCPServer: Pi takes no MCP server from its arguments; dotfiles registers
// muxsy's.
func (Agent) MCPServer([]string) (agents.MCPServer, bool) { return agents.MCPServer{}, false }

// ReportsFailure: a failed turn ends with stop reason error.
func (Agent) ReportsFailure() bool { return true }

func (Agent) Resources() agents.ResourceSamples {
	return agents.ResourceSamples{
		Context:    &api.ContextEstimate{Used: 1024, Window: 8192},
		Usage:      &api.TokenUsage{Input: 100, Output: 20, CacheRead: 10},
		DurationMS: new(int64(123)),
	}
}

func (Agent) Fidelity() []agents.Step {
	return []agents.Step{{Wait: 3500 * time.Millisecond, State: "replied"}}
}

// Records is Pi's session directory, named for dir.
func (Agent) Records(home, dir string) string {
	return filepath.Join(home, ".pi", "agent", "sessions", project(dir))
}

// project is Pi's name for the directory a session ran in.
func project(dir string) string {
	return "--" + strings.ReplaceAll(strings.TrimPrefix(dir, "/"), "/", "-") + "--"
}

// started names the session file, as Pi does, by when the session began.
var started = time.Now()

func draw(s *agents.Session) ([]string, int, int) {
	draft, log, state, _ := s.Snapshot()
	header := []string{" pi (fake)", " " + s.Dir, ""}
	var conversation []string
	for _, line := range log {
		switch line.Kind {
		case agents.Prompt, agents.Reply, agents.Note:
			conversation = append(conversation, " "+line.Text, "")
		}
	}
	dialog, frame := s.Asked()
	switch state {
	case agents.Working:
		conversation = append(conversation, " "+spinner[frame%len(spinner)]+" Working")
	case agents.Asking:
		conversation = append(conversation, " ? Which file should I use? (enter to answer)")
	case agents.Questioning, agents.Choosing:
		// Pi draws an extension's dialog where its editor was.
		asked := append([]string{" " + dialog.Question}, agents.Options(dialog, " →")...)
		bottom := append(asked, "", s.Dir, "0.0%/1.0M (auto)")
		return s.Layout(header, conversation, bottom), 1, s.Rows - len(bottom) + 1 + dialog.Cursor
	}
	rule := strings.Repeat("─", s.Cols)
	bottom := []string{rule, draft, rule[:len(rule)-len(" INSERT")*3] + " INSERT", s.Dir, "0.0%/1.0M (auto)"}
	return s.Layout(header, conversation, bottom), len([]rune(draft)), s.Rows - 4
}

// spinner is the frames Pi turns while it works.
var spinner = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// extension is Pi's extensions running in Node, which take events in turn.
var extension struct {
	once   sync.Once
	stdin  io.Writer
	answer *bufio.Reader
}

// eventData is what Pi hands an extension's handler with an event, as far
// as muxsy's extension reads it.
type eventData struct {
	Messages []message `json:"messages,omitempty"`
	Aborted  bool      `json:"aborted,omitempty"`
	ToolName string    `json:"toolName,omitempty"`
}

type message struct {
	Role       string `json:"role"`
	StopReason string `json:"stopReason"`
}

// emit hands an event to Pi's extensions and waits until their handlers
// return; with no extension installed there is none to tell.
func emit(s *agents.Session, event string, data *eventData) {
	extension.once.Do(func() { start() })
	if extension.stdin == nil {
		return
	}
	line, _ := json.Marshal(struct {
		Event   string            `json:"event"`
		Data    *eventData        `json:"data"`
		Session map[string]string `json:"session"`
	}{event, data, map[string]string{"id": s.ID, "file": transcript(s)}})
	if _, err := extension.stdin.Write(append(line, '\n')); err == nil {
		_, _ = extension.answer.ReadString('\n')
	}
}

// start runs the extensions installed where Pi loads them from.
func start() {
	home, _ := os.UserHomeDir()
	installed, _ := filepath.Glob(filepath.Join(home, ".pi", "agent", "extensions", "*.ts"))
	if len(installed) == 0 {
		return
	}
	script := filepath.Join(home, ".cache", fmt.Sprintf("fake-pi-host-%d.mjs", os.Getpid()))
	if os.MkdirAll(filepath.Dir(script), 0o700) != nil || os.WriteFile(script, host, 0o600) != nil {
		return
	}
	// Node strips the extensions' types; its warning that it does would
	// reach the terminal.
	node := exec.Command("node", append([]string{"--no-warnings", script}, installed...)...)
	node.Env = append(os.Environ(), "FAKE_PI_PID="+strconv.Itoa(os.Getpid()))
	// An extension that breaks shows on the screen, where a test's log has it.
	node.Stderr = os.Stderr
	stdin, err := node.StdinPipe()
	if err != nil {
		return
	}
	stdout, err := node.StdoutPipe()
	if err != nil || node.Start() != nil {
		return
	}
	extension.stdin, extension.answer = stdin, bufio.NewReader(stdout)
}

func report(s *agents.Session, event agents.Event) {
	settled := func(aborted bool, stop string) {
		emit(s, "agent_end", &eventData{Messages: []message{{Role: "assistant", StopReason: stop}}})
		emit(s, "agent_settled", &eventData{Aborted: aborted})
	}
	switch event.Name {
	case agents.EventStart:
		emit(s, "session_start", nil)
	case agents.EventSubmit:
		emit(s, "agent_start", nil)
	case agents.EventTool:
		emit(s, "tool_execution_start", &eventData{ToolName: "write"})
	case agents.EventAsk, agents.EventQuestion:
		// Pi asks no approval; an extension may ask the user a question.
		emit(s, "ui_prompt_start", nil)
	case agents.EventApproved, agents.EventAnswered:
		emit(s, "ui_prompt_end", nil)
	case agents.EventDenied:
		emit(s, "ui_prompt_end", nil)
		settled(true, "aborted")
	case agents.EventReply:
		settled(false, "stop")
	case agents.EventFail:
		settled(false, "error")
	case agents.EventInterrupt:
		settled(true, "aborted")
	case agents.EventExit:
		emit(s, "session_shutdown", nil)
	}
}

// transcript is the session file, where Pi keeps it: under the directory's
// name, named for when the session began and its id.
func transcript(s *agents.Session) string {
	if s.ResumeFile != "" {
		return s.ResumeFile
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".pi", "agent", "sessions", project(s.Dir), started.UTC().Format("2006-01-02T15-04-05-000Z")+"_"+s.ID+".jsonl")
}

func record(s *agents.Session, role, text string) {
	message := map[string]any{"role": role, "content": []map[string]string{{"type": "text", "text": text}}}
	switch role {
	case "assistant":
		message["stopReason"] = "stop"
	case "tool":
		message = map[string]any{"role": "assistant", "stopReason": "toolUse", "content": []map[string]any{
			{"type": "toolCall", "id": "call", "name": "bash", "arguments": map[string]string{"command": text}},
		}}
	}
	agents.AppendRecord(transcript(s), func(place int) []byte {
		return agents.RecordLine(map[string]any{
			"type": "message", "id": strconv.Itoa(place), "parentId": agents.Before(place),
			"timestamp": time.Now().UTC().Format(time.RFC3339Nano), "message": message,
		})
	})
}
