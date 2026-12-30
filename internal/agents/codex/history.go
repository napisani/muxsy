package codex

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/napisani/muxsy/internal/agents"
)

func (Program) Turns(ctx context.Context, from agents.HistorySource, before string, limit int) ([]agents.Turn, error) {
	return agents.FileTurns(ctx, from.Transcript, before, limit, readRecord)
}

// item is one finished part of a turn. Codex also records what it sent the
// model, with instructions a person never wrote; items are only what happened.
type item struct {
	Type    string `json:"type"`
	ID      string `json:"id"`
	Content []struct {
		Text string `json:"text"`
	} `json:"content"`
	Command   []string                   `json:"command"`
	Tool      string                     `json:"tool"`
	Arguments json.RawMessage            `json:"arguments"`
	Changes   map[string]json.RawMessage `json:"changes"`
	Query     string                     `json:"query"`
	Phase     string                     `json:"phase"`
}

func (i item) text() string {
	parts := make([]string, 0, len(i.Content))
	for _, part := range i.Content {
		if part.Text != "" {
			parts = append(parts, part.Text)
		}
	}
	return strings.Join(parts, "\n\n")
}

func readRecord(data []byte) (agents.Record, bool) {
	var line struct {
		Type    string    `json:"type"`
		At      time.Time `json:"timestamp"`
		Payload struct {
			Type string `json:"type"`
			Item item   `json:"item"`
		} `json:"payload"`
	}
	if json.Unmarshal(data, &line) != nil || line.Type != "event_msg" {
		return agents.Record{}, false
	}
	record := agents.Record{At: line.At}
	switch line.Payload.Type {
	case "task_complete":
		record.Outcome = agents.OK
		return record, true
	case "turn_aborted":
		record.Outcome = agents.Aborted
		return record, true
	case "item_completed":
	default:
		return record, false
	}
	done := line.Payload.Item
	switch done.Type {
	case "UserMessage":
		// Codex's items form no tree, so the ID only names the turn.
		record.IsPrompt, record.Prompt, record.TurnID = true, done.text(), done.ID
	case "AgentMessage":
		said := agents.Said(done.text())
		said.Aside = done.Phase == "commentary"
		record.Steps = []agents.Step{said}
	case "CommandExecution":
		record.Steps = []agents.Step{shellStep(done.Command)}
		record.Steps[0].Call = done.ID
	case "McpToolCall":
		record.Steps = []agents.Step{agents.ToolStep(done.Tool, done.Arguments)}
		record.Steps[0].Call = done.ID
	case "FileChange":
		record.Steps = []agents.Step{{Tool: "edit", Text: agents.StepText(strings.Join(slices.Sorted(maps.Keys(done.Changes)), ", "))}}
	case "WebSearch":
		record.Steps = []agents.Step{{Tool: "web search", Text: agents.StepText(done.Query)}}
	default:
		return record, false
	}
	return record, true
}

// shellStep is a command run, with the whole script as its input.
func shellStep(argv []string) agents.Step {
	script := shellCommand(argv)
	step := agents.Step{Tool: "shell", Text: agents.StepText(script)}
	if input, err := json.Marshal(map[string]string{"command": agents.CutOutput(script, 4<<10)}); err == nil {
		step.Input = input
	}
	return step
}

// shellCommand is the script Codex hands a shell, as in bash -lc SCRIPT, or
// the command as it is.
func shellCommand(argv []string) string {
	if len(argv) == 3 && strings.HasPrefix(argv[1], "-") {
		return argv[2]
	}
	return strings.Join(argv, " ")
}

var _ agents.Historian = Program{}
