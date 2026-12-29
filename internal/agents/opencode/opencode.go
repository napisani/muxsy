// Package opencode adapts the OpenCode 2.x terminal client.
package opencode

import (
	_ "embed"
	"encoding/json"
	"regexp"
	"slices"
	"strings"

	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/mux"
)

const Kind agents.Kind = "opencode"

type Program struct{}

//go:embed tui.js
var plugin []byte

func (Program) Adapter() []byte { return plugin }

// Standalone keeps local MCP servers inside the pane that owns them.
func (Program) Command() []string { return []string{"opencode", "--standalone"} }

func (Program) Resume(command []string, c agents.Conversation) ([]string, bool) {
	if !sessionID.MatchString(c.ID) {
		return nil, false
	}
	return append(slices.Clone(command), "--session", c.ID), true
}

// ResumesByID says that OpenCode keeps sessions in its own database.
func (Program) ResumesByID() {}

func (Program) QuitKeys() []string { return []string{"C-d"} }

func (Program) Features() agents.Features {
	return agents.Features{Model: true, Effort: true, Failure: true}
}

const turnFailed = "opencode_turn_failed"

type report struct {
	Type    string        `json:"type"`
	Session string        `json:"session"`
	Dir     string        `json:"dir"`
	Reply   string        `json:"reply"`
	Busy    bool          `json:"busy"`
	Model   string        `json:"model"`
	Effort  agents.Effort `json:"effort"`
}

func (Program) FromHook(stdin []byte) (agents.Event, bool) {
	var r report
	if json.Unmarshal(stdin, &r) != nil || !sessionID.MatchString(r.Session) {
		return agents.Event{}, false
	}
	e := agents.Event{Event: r.Type, Session: r.Session, Dir: r.Dir,
		Selection: agents.Tuning{Model: r.Model, Effort: r.Effort}}
	switch r.Type {
	case "ready":
		if r.Busy {
			e.Detail = "busy"
		}
	case "succeeded", "reply":
		e.Reply = r.Reply
	case "failed":
		e.Resources.Failure = turnFailed
	case "detached", "started", "approval", "question", "answered", "interrupted":
	default:
		return agents.Event{}, false
	}
	return e, true
}

func (Program) Report(a *agents.Agent, e agents.Event) {
	switch e.Event {
	case "ready":
		if a.State == "" || a.State == agents.Unknown || a.State == agents.Exited {
			if e.Detail == "busy" {
				a.Start("")
			} else {
				a.Ready()
			}
		}
	case "detached":
		a.Reply, a.SavedReply = "", ""
		a.Set(agents.Exited, "")
	case "started":
		a.SavedReply = ""
		if a.State != agents.Working {
			a.Start("")
		}
	case "approval":
		a.Set(agents.AwaitingApproval, "")
	case "question":
		a.Set(agents.AwaitingInput, "")
	case "answered":
		a.Set(agents.Working, "")
	case "succeeded":
		a.SavedReply = e.Reply
		a.End("", agents.OK)
	case "failed":
		a.Resources.Failure = e.Resources.Failure
		a.End("", agents.Errored)
	case "interrupted":
		a.End("", agents.Aborted)
	case "reply":
		a.Reply, a.SavedReply = e.Reply, e.Reply
	}
}

var dialog = regexp.MustCompile(`(?m)^\s*(?:(?:Search commands|Connect an integration)\s+esc\s*$|Permission required\b|Do you trust this folder\?)`)
var busy = regexp.MustCompile(`\sesc (?:again to interrupt|interrupt)(?:\s|$)`)
var sessionID = regexp.MustCompile(`^ses_[\w-]+$`)
var target = regexp.MustCompile(`^\s*muxsy:(new|ses_[\w-]+)(?:\s|$)`)

func (Program) ReportsDialogs() {}

func (Program) Composer(view mux.View) agents.Composer {
	if dialog.MatchString(view.Screen) {
		return agents.Composer{Dialog: true}
	}
	rows, typed := strings.Split(view.Screen, "\n"), strings.Split(view.Typed, "\n")
	if view.Y < 1 || view.Y >= len(rows)-2 || len(rows) != len(typed) {
		return agents.Composer{}
	}
	for bottom := view.Y + 2; bottom+1 < len(rows); bottom++ {
		left := strings.IndexRune(rows[bottom], '╹')
		if left < 0 || !strings.HasPrefix(rows[bottom][left:], "╹▀▀") {
			continue
		}
		footer := rows[bottom+1]
		match := target.FindStringSubmatch(footer)
		if len(match) != 2 {
			return agents.Composer{}
		}
		composer := railComposer(rows, typed, left, bottom, view)
		if composer.Found {
			composer.Scoped, composer.Busy = true, busy.MatchString(footer)
			if match[1] != "new" {
				composer.Session = match[1]
			}
		}
		return composer
	}
	return agents.Composer{}
}

func railComposer(rows, typed []string, left, bottom int, view mux.View) agents.Composer {
	top := bottom - 1
	for top >= 0 && rail(rows[top], left) {
		top--
	}
	top++
	if top >= view.Y || view.X < left+3 || strings.TrimSpace(rows[top][left:]) != "┃" {
		return agents.Composer{}
	}
	// Before the model catalog loads, Enter can open the integration picker.
	model := rows[bottom-1]
	if !strings.Contains(model, " · ") || strings.Contains(model, "No provider selected") ||
		strings.Contains(model, "(unavailable)") {
		return agents.Composer{}
	}
	for _, row := range typed[top+1 : bottom-1] {
		if strings.TrimSpace(strings.TrimPrefix(strings.TrimLeft(row, " "), "┃")) != "" {
			return agents.Composer{Found: true, Draft: true}
		}
	}
	return agents.Composer{Found: true}
}

func rail(row string, left int) bool {
	return left < len(row) && strings.HasPrefix(row[left:], "┃") && strings.TrimSpace(row[:left]) == ""
}

func (Program) LastReply(string) (string, error) { return "", agents.ErrNoTranscript }

var (
	_ agents.Program        = Program{}
	_ agents.Hooks          = Program{}
	_ agents.Launcher       = Program{}
	_ agents.Resumer        = Program{}
	_ agents.IDResumer      = Program{}
	_ agents.Quitter        = Program{}
	_ agents.DialogReporter = Program{}
)
