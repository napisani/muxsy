// Package claude is Claude Code as muxsy knows it: its hooks, its prompt,
// its session file and the screen rules for what its hooks leave out.
package claude

import (
	"cmp"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/mux"
)

// Kind is the name Claude Code's hooks report under.
const Kind agents.Kind = "claude"

// Program is Claude Code.
type Program struct{}

//go:embed hooks.json
var hooks []byte

func (Program) Features() agents.Features {
	return agents.Features{Model: true, Compaction: true, Failure: true, Effort: true, ConversationTuning: true}
}

func (Program) Command() []string { return []string{"claude"} }

func (Program) QuitKeys() []string { return []string{"C-d", "C-d"} }

// Resume continues the conversation by its session id.
func (Program) Resume(command []string, c agents.Conversation) ([]string, bool) {
	if c.ID == "" {
		return nil, false
	}
	return append(slices.Clone(command), "--resume", c.ID), true
}

// Fork starts a copy of the conversation in dir under a new session id.
// Claude Code finds a session only in the project of the directory it runs
// in (anthropics/claude-code#5768), so the session file is copied there first.
func (Program) Fork(command []string, c agents.Conversation, dir string) ([]string, error) {
	if c.ID == "" {
		return nil, agents.ErrNoConversation
	}
	if c.Transcript != "" {
		if err := copyIntoProject(c.Transcript, dir); err != nil {
			return nil, fmt.Errorf("copy the conversation to %s: %w", dir, err)
		}
	}
	return append(slices.Clone(command), "--resume", c.ID, "--fork-session"), nil
}

// notProjectName is what Claude Code replaces with "-" to name a directory's
// project.
var notProjectName = regexp.MustCompile(`[^A-Za-z0-9]`)

// copyIntoProject copies the session file transcript into the project of
// dir, beside the project it is in, replacing an earlier copy, which a fork
// after it ran on misses the turns since. The copy is renamed into place
// whole, so a failed one leaves no partial file for the next fork to start
// from.
func copyIntoProject(transcript, dir string) error {
	projects := filepath.Dir(filepath.Dir(transcript))
	target := filepath.Join(projects, notProjectName.ReplaceAllString(dir, "-"), filepath.Base(transcript))
	if target == transcript {
		return nil
	}
	source, err := os.Open(transcript)
	if err != nil {
		return err
	}
	defer source.Close()
	// A reported path that is a device, not a session file, would copy forever.
	if info, err := source.Stat(); err != nil || !info.Mode().IsRegular() {
		return cmp.Or(err, fmt.Errorf("%s is not a session file", transcript))
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return err
	}
	copied, err := os.CreateTemp(filepath.Dir(target), ".fork-*.jsonl")
	if err != nil {
		return err
	}
	defer os.Remove(copied.Name())
	if _, err := io.Copy(copied, source); err != nil {
		_ = copied.Close()
		return err
	}
	if err := copied.Close(); err != nil {
		return err
	}
	return os.Rename(copied.Name(), target)
}

// MCPArgs adds the server to the user's own MCP servers, for this run only.
func (Program) MCPArgs(command []string, env map[string]string) []string {
	server := map[string]any{"command": command[0], "args": command[1:], "env": env}
	config, _ := json.Marshal(map[string]any{"mcpServers": map[string]any{"muxsy": server}})
	return []string{"--mcp-config", string(config)}
}

// Adapter is the settings holding Claude Code's hooks.
func (Program) Adapter() []byte { return hooks }

// hook is what Claude Code passes a command hook on stdin.
type hook struct {
	Event            string          `json:"hook_event_name"`
	Failure          json.RawMessage `json:"error"`
	Session          string          `json:"session_id"`
	PromptID         string          `json:"prompt_id"`
	Tool             string          `json:"tool_name"`
	NotificationType string          `json:"notification_type"`
	Source           string          `json:"source"`
	AgentID          string          `json:"agent_id"`
	Model            json.RawMessage `json:"model"`
	ToModel          json.RawMessage `json:"to_model"`
	Effort           json.RawMessage `json:"effort"`
	TranscriptPath   string          `json:"transcript_path"`
	Cwd              string          `json:"cwd"`
	Prompt           string          `json:"prompt"`
	// LastMessage is the turn's answer, on Stop: the agent may write it to
	// its session file only after the hook runs.
	LastMessage string `json:"last_assistant_message"`
}

// FromHook reads a hook: prompt_id names the turn, and the notification
// type or session source is the detail.
func (Program) FromHook(stdin []byte) (agents.Event, bool) {
	var payload hook
	if json.Unmarshal(stdin, &payload) != nil || payload.Event == "" {
		return agents.Event{}, false
	}
	event := agents.Event{
		Session: payload.Session, Event: payload.Event, Turn: payload.PromptID, Tool: payload.Tool,
		Detail: payload.NotificationType + payload.Source, Subagent: payload.AgentID, Transcript: payload.TranscriptPath,
		Prompt: firstLine(payload.Prompt), Dir: payload.Cwd,
	}
	if payload.Event == "PostCompact" {
		event.Event = agents.ResourceEvent
		event.Resources.Compacted = true
		return event, true
	}
	if payload.Event == "StopFailure" {
		var code string
		if json.Unmarshal(payload.Failure, &code) == nil {
			event.Resources.Failure = failureCode(code)
		}
	}
	if payload.Event == "PostModelSwitch" {
		event.Event = agents.SelectionEvent
		event.Selection.Model = agents.HookModel(payload.ToModel)
	} else {
		event.Selection.Model = agents.HookModel(payload.Model)
	}
	var effort struct {
		Level agents.Effort `json:"level"`
	}
	if len(payload.Effort) > 0 && json.Unmarshal(payload.Effort, &effort) == nil {
		event.Selection.Effort = effort.Level
	}
	// A subagent's stop carries the subagent's answer, not the turn's.
	if payload.Event == "Stop" {
		event.Reply = payload.LastMessage
	}
	return event, true
}

func failureCode(code string) string {
	switch code {
	case "rate_limit", "authentication_failed", "oauth_org_not_allowed", "account_on_hold", "billing_error", "invalid_request", "model_not_found", "server_error", "max_output_tokens", "cloud_credential_error":
		return code
	}
	return ""
}

// firstLine is the start of a prompt, all a screen is matched against; a
// report must stay small whatever was pasted.
func firstLine(prompt string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(prompt), "\n")
	if runes := []rune(line); len(runes) > maxPromptReported {
		line = string(runes[:maxPromptReported])
	}
	return line
}

// maxPromptReported is wider than any composer row.
const maxPromptReported = 1024

// question is the tool Claude asks the user a question with; it goes
// through the same permission hooks as an action.
const question = "AskUserQuestion"

func (Program) Report(a *agents.Agent, event agents.Event) {
	switch event.Event {
	case "SessionStart":
		// A compaction also starts a session, in the middle of a turn.
		switch event.Detail {
		case "startup", "resume", "clear":
			a.Ready()
		}
	case "UserPromptSubmit":
		// A prompt queued while busy reports the running turn's id here and a
		// new one on its Stop, so each submit opens a turn of its own.
		a.Turns = append(a.Turns, event.Turn)
		a.Prompt = event.Prompt
		a.Starts++
		a.Set(agents.Working, "")
	case "PreToolUse", "PostToolUse", "PostToolUseFailure":
		a.Tool = event.Tool
		a.Set(agents.Working, "")
	case "PermissionRequest":
		a.Tool = event.Tool
		a.Waiting(question)
	case "Notification":
		switch event.Detail {
		case "permission_prompt":
			a.Waiting(question)
		case "elicitation_dialog":
			a.Set(agents.AwaitingInput, "")
		}
	case "Stop":
		end(a, event.Turn, agents.OK)
	case "StopFailure":
		end(a, event.Turn, agents.Errored)
		if a.Outcome == agents.Errored && event.Subagent == "" {
			a.Resources.Failure = failureCode(event.Resources.Failure)
		}
	case "SubagentStart":
		if event.Subagent != "" && !slices.Contains(a.Subagents, event.Subagent) {
			a.Subagents = append(a.Subagents, event.Subagent)
		}
		a.Set(agents.Working, "")
	case "SubagentStop":
		a.Subagents = slices.DeleteFunc(a.Subagents, func(open string) bool { return open == event.Subagent })
		if a.State == agents.Working {
			a.SettleIfIdle(agents.OK)
		}
	case "SessionEnd":
		a.Set(agents.Exited, "")
	}
}

// end closes the turn with this id, or else the oldest: Claude's ids do not
// pair submits with stops.
func end(a *agents.Agent, turn string, outcome agents.Outcome) {
	if index := slices.Index(a.Turns, turn); index >= 0 {
		a.Turns = slices.Delete(a.Turns, index, index+1)
	} else if len(a.Turns) > 0 {
		a.Finished(a.Turns[0])
		a.Turns = a.Turns[1:]
	}
	a.Finished(turn)
	a.SettleIfIdle(outcome)
}

// dialog matches the screens that ask the user something, drawn at the left
// edge, where quoted output is not.
var dialog = regexp.MustCompile(`(?m)^ ?(?:Enter to confirm|(?:.* · )?Enter to select\b|❯ +\d+\.)`)

func (Program) Composer(view mux.View) agents.Composer {
	return agents.PromptComposer(view, "❯", dialog)
}

func (Program) LastReply(path string) (string, error) {
	return agents.MessageReply(path, func(lineType string) bool { return lineType == "assistant" || lineType == "user" })
}

// Claude's screen says what no hook reports: the notice it shows when a turn
// is interrupted, and the footer hint it shows while busy. Vim mode's insert
// footer replaces that hint, and a denied action or an interrupt before any
// output ends a turn with neither a notice nor a hook.
const (
	InterruptNotice = "Interrupted · What should Claude do instead?"
	BusyHint        = "esc to interrupt"
)

// done is the line Claude prints when a turn ends, however it ended: "✻
// Worked for 10s · done 12:03 PM".
var done = regexp.MustCompile(`^\S \S+ for .+ · done\b`)

// idleScreensToSettle is how many polls in a row must find a working Claude
// idle; one could fall between its prompt and its first output.
const idleScreensToSettle = 2

func (Program) ReadScreen(text string) agents.Screen {
	rows := strings.Split(text, "\n")
	screen := agents.Screen{Notices: strings.Count(text, InterruptNotice), Busy: strings.Contains(text, BusyHint)}
	if top := composerTop(rows); top >= 0 {
		screen.Ended = ended(rows[:top])
		screen.Composer = strings.TrimSpace(strings.TrimPrefix(rows[top+1], "❯"))
	}
	return screen
}

// composerTop is the row of the rule above the composer, or -1 when the
// screen shows none.
func composerTop(rows []string) int {
	for index := len(rows) - 1; index > 0; index-- {
		if strings.HasPrefix(rows[index], "❯") && isRule(rows[index-1]) {
			return index - 1
		}
	}
	return -1
}

// ended reports whether the conversation above the composer shows its last
// prompt followed by a done line. With no prompt in view it cannot tell: an
// old done line may belong to a turn before the one running.
func ended(rows []string) bool {
	finished := false
	for index := len(rows) - 1; index >= 0; index-- {
		switch {
		case done.MatchString(rows[index]):
			finished = true
		case strings.HasPrefix(rows[index], "❯ "):
			return finished
		}
	}
	return false
}

// restored reports whether the composer holds the prompt a's turn was
// submitted with, which Claude puts back when a turn is interrupted before
// any output. A long prompt wraps, so its first row is enough, but a short
// draft must match the whole first line: it may only begin the prompt.
func restored(a *agents.Agent, composer string) bool {
	prompt := a.Prompt
	if composer == "" || prompt == "" || !strings.HasPrefix(prompt, composer) {
		return false
	}
	return composer == prompt || len([]rune(composer)) >= minWrappedPrompt
}

// minWrappedPrompt is the shortest composer row taken for the start of a
// wrapped prompt; Claude's composer is far wider.
const minWrappedPrompt = 40

func isRule(row string) bool {
	return strings.Contains(row, "─") && strings.Trim(row, "─ ") == ""
}

// watches reports whether the agent's screen can tell what its hooks
// cannot, now.
func watches(a *agents.Agent) bool {
	return a.State == agents.Working || a.State == agents.AwaitingApproval || a.State == agents.AwaitingInput
}

// ApplyScreen settles a Claude agent as aborted when its screen shows one
// more interrupt notice than when its turn began (the notice stays on screen
// after a later prompt, so only a new one counts), or when an agent working,
// or awaiting an approval it was denied, with no subagent running, has shown
// its turn ended, or its prompt put back in the composer, for several polls:
// a stop the hooks report settles it first.
func (Program) ApplyScreen(a *agents.Agent, screen agents.Screen, now time.Time) bool {
	if !watches(a) {
		a.Interrupts, a.IdleScreens = screen.Notices, 0
		return false
	}
	// Notices scrolling off the screen lower the count a new one must pass.
	a.Interrupts = min(a.Interrupts, screen.Notices)
	switch {
	case screen.Notices > a.Interrupts:
	case (a.State == agents.Working || a.State == agents.AwaitingApproval) && len(a.Subagents) == 0 && !screen.Busy && (screen.Ended || restored(a, screen.Composer)):
		a.IdleScreens++
		if a.IdleScreens < idleScreensToSettle {
			return false
		}
	default:
		a.IdleScreens = 0
		return false
	}
	a.Interrupts, a.IdleScreens = screen.Notices, 0
	// The screen ends every open turn, so a wait on any of them is answered.
	for _, turn := range a.Turns {
		a.Finished(turn)
	}
	a.Turns, a.Subagents = nil, nil
	a.Set(agents.Settled, agents.Aborted)
	a.Source, a.Since = agents.ScreenSource, now
	return true
}
