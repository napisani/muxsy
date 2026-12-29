// Package opencode is the fake OpenCode 2.x terminal client used in end-to-end tests.
package opencode

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/napisani/muxsy/e2e/agents"
)

type Agent struct{}

func (Agent) Program() agents.Program {
	return agents.Program{Name: "opencode", Draw: draw, Report: report, Record: record,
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
		if reply, err := os.ReadFile(history(s)); err == nil {
			hook(s, "reply", string(reply), false)
		}
	}
}

// history stands in for OpenCode's own database, which no report names.
func history(s *agents.Session) string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "share", "opencode", s.ID)
}

func record(s *agents.Session, role, text string) {
	if role != "assistant" {
		return
	}
	path := history(s)
	_ = os.MkdirAll(filepath.Dir(path), 0o700)
	_ = os.WriteFile(path, []byte(text), 0o600)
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
