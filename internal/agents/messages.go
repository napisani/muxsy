package agents

import (
	"bytes"
	"encoding/json"
	"strings"
	"time"
)

// Message is a chat message made of content blocks, as Claude's and Pi's
// session files keep them.
type Message struct {
	Role    string          `json:"role"`
	Content json.RawMessage `json:"content"`
}

// toolResult marks a block that answers a tool call, which Claude keeps under
// the person's role.
const toolResult = "tool_result"

// Record is what the message adds to the conversation; false for one that is
// neither a prompt nor the agent's.
func (m Message) Record(at time.Time) (Record, bool) {
	var blocks []struct {
		Type      string          `json:"type"`
		Text      string          `json:"text"`
		Name      string          `json:"name"`
		Input     json.RawMessage `json:"input"`
		Arguments json.RawMessage `json:"arguments"`
	}
	var text string
	if bytes.HasPrefix(m.Content, []byte(`"`)) {
		_ = json.Unmarshal(m.Content, &text)
	} else if json.Unmarshal(m.Content, &blocks) != nil {
		return Record{}, false
	}
	record := Record{At: at}
	switch m.Role {
	case "user":
		said := []string{text}
		for _, block := range blocks {
			switch block.Type {
			case toolResult:
				return record, true
			case "text":
				said = append(said, block.Text)
			case "image":
				said = append(said, "[image]")
			}
		}
		record.IsPrompt, record.Prompt = true, strings.TrimSpace(strings.Join(said, "\n\n"))
		return record, record.Prompt != ""
	case "assistant":
		if text != "" {
			record.Steps = append(record.Steps, Said(text))
		}
		for _, block := range blocks {
			switch block.Type {
			case "text":
				record.Steps = append(record.Steps, Said(block.Text))
			case "tool_use":
				record.Steps = append(record.Steps, ToolStep(block.Name, block.Input))
			case "toolCall":
				record.Steps = append(record.Steps, ToolStep(block.Name, block.Arguments))
			}
		}
		return record, true
	}
	return Record{}, false
}
