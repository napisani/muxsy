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
		ID        string          `json:"id"`
		Answers   string          `json:"tool_use_id"`
		Content   json.RawMessage `json:"content"`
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
				if record.Results == nil {
					record.Results = make(map[string]string)
				}
				record.Results[block.Answers] = resultText(block.Content)
			case "text":
				said = append(said, block.Text)
			case "image":
				said = append(said, "[image]")
			}
		}
		if record.Results != nil {
			return record, true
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
				step := ToolStep(block.Name, block.Input)
				step.Call = block.ID
				record.Steps = append(record.Steps, step)
			case "toolCall":
				step := ToolStep(block.Name, block.Arguments)
				step.Call = block.ID
				record.Steps = append(record.Steps, step)
			}
		}
		return record, true
	}
	return Record{}, false
}

// ResultOf is what a message that answers a tool call says, as a step keeps it.
func (m Message) ResultOf() string { return resultText(m.Content) }

// resultText is a tool's answer: text, or blocks whose text is joined.
func resultText(content json.RawMessage) string {
	var text string
	if json.Unmarshal(content, &text) == nil {
		return CutOutput(text, stepOutput)
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(content, &blocks) != nil {
		return ""
	}
	parts := make([]string, 0, len(blocks))
	for _, block := range blocks {
		switch {
		case block.Type == "image":
			parts = append(parts, "[image]")
		case block.Text != "":
			parts = append(parts, block.Text)
		}
	}
	return CutOutput(strings.Join(parts, "\n"), stepOutput)
}
