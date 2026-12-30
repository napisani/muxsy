package devin

import (
	"context"
	"strconv"

	"github.com/napisani/muxsy/internal/agents"
)

// Turns reads the whole transcript, a single JSON document Devin writes anew.
func (Program) Turns(_ context.Context, from agents.HistorySource, before string, limit int) ([]agents.Turn, error) {
	file, err := readTranscript(from.Transcript)
	if err != nil {
		return nil, err
	}
	var records []agents.Record
	for _, step := range file.Steps {
		record := agents.Record{At: step.At}
		switch step.Source {
		case "user":
			record.IsPrompt, record.Prompt, record.TurnID = true, step.Message, strconv.Itoa(step.ID)
		case "agent":
			if step.Message != "" {
				record.Steps = append(record.Steps, agents.Said(step.Message))
			}
			for _, call := range step.Tools {
				record.Steps = append(record.Steps, agents.ToolStep(call.Name, call.Arguments))
			}
		default:
			continue
		}
		records = append(records, record)
	}
	return agents.TurnsBefore(agents.TurnsOf(records), before, limit)
}

var _ agents.Historian = Program{}
