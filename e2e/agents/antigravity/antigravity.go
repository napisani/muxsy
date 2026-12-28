// Package antigravity is the fake agy used by the muxsy end-to-end tests.
package antigravity

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/napisani/muxsy/e2e/agents"
	antigravityapi "github.com/napisani/muxsy/internal/agents/antigravity"
)

type Agent struct{}

func (Agent) Program() agents.Program {
	return agents.Program{Name: "antigravity", Draw: draw, Report: report, Record: record,
		Interrupted: func(*agents.Session) {}, Resume: resume}
}

func (Agent) AdapterPath(home string) string {
	return filepath.Join(home, ".gemini", "config", "hooks.json")
}

func (Agent) Recordings() string {
	return filepath.Join("internal", "agents", "antigravity", "testdata")
}
func (Agent) MCPServer([]string) (agents.MCPServer, bool) { return agents.MCPServer{}, false }
func (Agent) ReportsFailure() bool                        { return true }
func (Agent) Resources() agents.ResourceSamples {
	return agents.ResourceSamples{Failure: "antigravity_turn_failed"}
}
func (Agent) Fidelity() []agents.Step {
	return []agents.Step{{Wait: 3500 * time.Millisecond, State: "replied"}}
}

func resume(args []string) (string, string) {
	if at := slices.Index(args, "--conversation"); at >= 0 && at+1 < len(args) {
		return args[at+1], transcript(args[at+1])
	}
	return "", ""
}

func transcript(id string) string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".gemini", "antigravity-cli", "brain", id, ".system_generated", "logs", "transcript.jsonl")
}

func record(s *agents.Session, role, text string) {
	kind := "USER_INPUT"
	if role == "assistant" {
		kind = "PLANNER_RESPONSE"
	}
	path := transcript(s.ID)
	if os.MkdirAll(filepath.Dir(path), 0o700) != nil {
		return
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	defer file.Close()
	_ = json.NewEncoder(file).Encode(map[string]string{"type": kind, "content": text})
}

func report(s *agents.Session, event agents.Event) {
	var name, reason string
	switch event.Name {
	case agents.EventStart:
		name = "SessionStart"
	case agents.EventSubmit, agents.EventApproved, agents.EventAnswered:
		name = "PreInvocation"
	case agents.EventReply:
		name, reason = "Stop", "NO_TOOL_CALL"
	case agents.EventInterrupt, agents.EventDenied:
		name, reason = "Stop", "USER_CANCELED"
	case agents.EventFail:
		name, reason = "Stop", "ERROR"
	default:
		return
	}
	home, _ := os.UserHomeDir()
	data, err := os.ReadFile(Agent{}.AdapterPath(home))
	if err != nil {
		return
	}
	config, err := antigravityapi.HookCommands(data)
	if err != nil {
		return
	}
	payload := map[string]string{"hookEventName": name, "conversationId": s.ID,
		"cwd": s.Dir, "modelName": "agy-test-model", "transcriptPath": transcript(s.ID)}
	if event.Prompt != "" {
		payload["lastUserInput"] = event.Prompt
	}
	if reason != "" {
		payload["terminationReason"] = reason
	}
	for _, command := range config[name] {
		agents.RunHook(command, payload)
	}
}

func draw(s *agents.Session) ([]string, int, int) {
	draft, log, state, _ := s.Snapshot()
	choice, frame := s.Asked()
	header := []string{" Antigravity CLI", ""}
	conversation := make([]string, 0, len(log))
	for _, line := range log {
		switch line.Kind {
		case agents.Prompt:
			conversation = append(conversation, "> "+line.Text)
		case agents.Reply, agents.Note:
			conversation = append(conversation, "  "+line.Text)
		}
	}
	if state == agents.Asking {
		bottom := []string{"Allow writing probe.txt? [y/n]"}
		return s.Layout(header, conversation, bottom), 0, s.Rows - 1
	}
	if state == agents.Questioning || state == agents.Choosing {
		bottom := append([]string{choice.Question}, agents.Options(choice, ">")...)
		bottom = append(bottom, "↑/↓ Navigate · enter Select")
		return s.Layout(header, conversation, bottom), 0, s.Rows - len(bottom) + 1 + choice.Cursor
	}
	footer := "? for shortcuts                          agy-test-model"
	if state == agents.Working {
		footer = "esc to cancel                           agy-test-model"
		spinner := []string{"⠋", "⠙", "⠹", "⠸"}
		conversation = append(conversation, spinner[frame%len(spinner)]+" Working...")
	}
	rule := strings.Repeat("─", s.Cols)
	bottom := []string{rule, "> " + draft, rule, footer}
	return s.Layout(header, conversation, bottom), 2 + len([]rune(draft)), s.Rows - 3
}

var _ agents.Agent = Agent{}
