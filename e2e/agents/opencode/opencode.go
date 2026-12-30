// Package opencode is the fake OpenCode 2.x terminal client used in end-to-end tests.
package opencode

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/napisani/muxsy/e2e/agents"
)

type Agent struct{}

func (Agent) Program() agents.Program {
	return agents.Program{Name: "opencode", Draw: draw, Report: report, Record: record, Command: command,
		Interrupted: func(*agents.Session) {}, Resume: resume, QuitCtrlD: 1}
}

func (Agent) AdapterPath(home string) string {
	return filepath.Join(home, ".config", "opencode", "plugins", "muxsy", "tui.js")
}

func (Agent) Recordings() string                          { return filepath.Join("internal", "agents", "opencode", "testdata") }
func (Agent) MCPServer([]string) (agents.MCPServer, bool) { return agents.MCPServer{}, false }
func (Agent) ReportsFailure() bool                        { return true }
func (Agent) Resources() agents.ResourceSamples {
	return agents.ResourceSamples{Failure: "opencode_turn_failed"}
}
func (Agent) Fidelity() []agents.Step {
	return []agents.Step{{Wait: 3500 * time.Millisecond, State: "replied"}}
}

func resume(args []string) (string, string) {
	if at := slices.Index(args, "--session"); at >= 0 && at+1 < len(args) {
		return strings.TrimPrefix(args[at+1], "ses_"), "resumed"
	}
	return "", ""
}

func report(s *agents.Session, event agents.Event) {
	var name string
	switch event.Name {
	case agents.EventStart:
		if s.ResumeFile == "" {
			return
		}
		name = "ready"
	case agents.EventSubmit:
		name = "started"
	case agents.EventReply:
		name = "succeeded"
	case agents.EventFail:
		name = "failed"
	case agents.EventDenied, agents.EventInterrupt:
		name = "interrupted"
	case agents.EventAsk:
		name = "approval"
	case agents.EventApproved, agents.EventAnswered:
		name = "answered"
	case agents.EventQuestion:
		name = "question"
	default:
		return
	}
	home, _ := os.UserHomeDir()
	if _, err := os.Stat(Agent{}.AdapterPath(home)); err != nil {
		return
	}
	if event.Name == agents.EventSubmit && s.ResumeFile == "" && s.Turns == 1 {
		hook(s, "ready", "", true)
	}
	hook(s, name, event.Reply, false)
	// The plugin reads a reopened conversation's last reply from its history.
	if event.Name == agents.EventStart {
		for _, m := range messages("ses_" + s.ID) {
			if m.Type == "assistant" {
				text, _ := m.Content[0]["text"].(string)
				hook(s, "reply", text, false)
				break
			}
		}
	}
}

// history stands in for OpenCode's own database, which no report names.
func history(id string) string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "share", "opencode", id)
}

// message is one of a session's, as OpenCode's API gives it.
type message struct {
	ID      string           `json:"id"`
	Type    string           `json:"type"`
	Time    map[string]int64 `json:"time"`
	Text    string           `json:"text,omitempty"`
	Outcome string           `json:"outcome,omitempty"`
	Content []map[string]any `json:"content,omitempty"`
}

func record(s *agents.Session, role, text string) {
	write := func(m message) {
		agents.AppendRecord(history("ses_"+s.ID), func(place int) []byte {
			m.ID, m.Time = fmt.Sprintf("msg_%d", place), map[string]int64{"created": time.Now().UnixMilli()}
			return agents.RecordLine(m)
		})
	}
	switch role {
	case "user":
		write(message{Type: "user", Text: text})
	case "assistant":
		write(message{Type: "assistant", Content: []map[string]any{{"type": "text", "text": text}}})
		write(message{Type: "idle", Outcome: "succeeded"})
	case "tool":
		write(message{Type: "assistant", Content: []map[string]any{
			{"type": "tool", "name": "shell", "state": map[string]any{"input": map[string]string{"command": text}}},
		}})
	}
}

// messages are the session's, newest first.
func messages(id string) []message {
	data, _ := os.ReadFile(history(id))
	var kept []message
	for line := range strings.Lines(string(data)) {
		var m message
		if json.Unmarshal([]byte(line), &m) == nil {
			kept = append(kept, m)
		}
	}
	slices.Reverse(kept)
	return kept
}

// command answers `opencode api GET /api/session/ID/message`, whose every
// message fits one page here.
func command(args []string) (string, bool) {
	at := slices.Index(args, "api")
	if at < 0 || len(args) != at+3 {
		return "", false
	}
	asked, err := url.Parse(args[at+2])
	if err != nil {
		return "", true
	}
	id := strings.TrimSuffix(strings.TrimPrefix(asked.Path, "/api/session/"), "/message")
	answer, _ := json.Marshal(map[string]any{"data": messages(id), "cursor": map[string]string{}})
	return string(answer) + "\n", true
}

func hook(s *agents.Session, name, reply string, busy bool) {
	agents.RunHook("muxsy internal agent-event opencode", struct {
		Type    string `json:"type"`
		Session string `json:"session"`
		Dir     string `json:"dir"`
		Model   string `json:"model"`
		Reply   string `json:"reply,omitempty"`
		Busy    bool   `json:"busy,omitempty"`
	}{Type: name, Session: "ses_" + s.ID, Dir: s.Dir, Model: "test/test-model", Reply: reply, Busy: busy})
}

func draw(s *agents.Session) ([]string, int, int) {
	draft, log, state, _ := s.Snapshot()
	choice, _ := s.Asked()
	header := []string{"   OpenCode", ""}
	conversation := make([]string, 0, len(log))
	for _, line := range log {
		switch line.Kind {
		case agents.Prompt:
			conversation = append(conversation, "  ┃", "  ┃  "+line.Text, "  ┃", "")
		case agents.Reply, agents.Note:
			conversation = append(conversation, "     "+line.Text, "")
		}
	}
	if state == agents.Asking {
		bottom := []string{"  Permission required", "  Allow writing probe.txt?", "  Allow once · Reject"}
		return s.Layout(header, conversation, bottom), 2, s.Rows - 2
	}
	if state == agents.Questioning || state == agents.Choosing {
		bottom := append([]string{"  " + choice.Question}, agents.Options(choice, "  ┃")...)
		return s.Layout(header, conversation, bottom), 2, s.Rows - len(bottom) + 1 + choice.Cursor
	}
	footer := "  " + s.Dir + "     ctrl+p commands"
	if state == agents.Working {
		_, frame := s.Asked()
		footer = "   " + strings.Repeat("■", 1+frame%6) + " esc interrupt     ctrl+p commands"
	}
	target := "new"
	if len(log) != 0 || s.ResumeFile != "" {
		target = "ses_" + s.ID
	}
	footer = "  muxsy:" + target + footer
	if strings.Contains(draft, "\n") || len(draft) > s.Cols-6 {
		draft = "[Pasted text]"
	}
	text := draft
	if state == agents.Idle && len(log) == 0 && draft == "" {
		text = "\x1b[90mAsk anything…\x1b[0m"
	}
	bottom := []string{"  ┃", "  ┃  " + text, "  ┃", "  ┃  Build · Test Model Test", "  ╹" + strings.Repeat("▀", max(2, s.Cols-3)), footer}
	return s.Layout(header, conversation, bottom), 5 + len([]rune(draft)), s.Rows - 5
}

var _ agents.Agent = Agent{}
