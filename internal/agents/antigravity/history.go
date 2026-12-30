package antigravity

import (
	"context"
	"encoding/json"
	"time"

	"github.com/napisani/muxsy/internal/agents"
)

func (Program) Turns(ctx context.Context, from agents.HistorySource, before string, limit int) ([]agents.Turn, error) {
	file, err := openTranscript(from.Transcript)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	return agents.ReadTurns(ctx, file, info.Size(), before, limit, readRecord)
}

func readRecord(data []byte) (agents.Record, bool) {
	var step struct {
		Type    string    `json:"type"`
		At      time.Time `json:"created_at"`
		Content string    `json:"content"`
		Tools   []struct {
			Name string          `json:"name"`
			Args json.RawMessage `json:"args"`
		} `json:"tool_calls"`
	}
	if json.Unmarshal(data, &step) != nil {
		return agents.Record{}, false
	}
	record := agents.Record{At: step.At}
	switch step.Type {
	case "USER_INPUT":
		record.IsPrompt, record.Prompt = true, step.Content
	case "PLANNER_RESPONSE":
		if step.Content != "" {
			record.Steps = append(record.Steps, agents.Said(step.Content))
		}
		for _, call := range step.Tools {
			record.Steps = append(record.Steps, agents.ToolStep(call.Name, call.Args))
		}
	default:
		return record, false
	}
	return record, true
}

var _ agents.Historian = Program{}
