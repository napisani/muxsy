package pi

import (
	"context"
	"encoding/json"
	"time"

	"github.com/napisani/muxsy/internal/agents"
)

func (Program) Turns(ctx context.Context, from agents.HistorySource, before string, limit int) ([]agents.Turn, error) {
	return agents.FileTurns(ctx, from.Transcript, before, limit, readRecord)
}

// readRecord reads a session file entry, each of which names the one before
// it on its branch.
func readRecord(data []byte) (agents.Record, bool) {
	var entry struct {
		Type    string    `json:"type"`
		ID      string    `json:"id"`
		Parent  string    `json:"parentId"`
		At      time.Time `json:"timestamp"`
		Message struct {
			agents.Message
			StopReason string `json:"stopReason"`
			Answers    string `json:"toolCallId"`
		} `json:"message"`
	}
	// The header's id is the session's.
	if json.Unmarshal(data, &entry) != nil || entry.Type == "session" {
		return agents.Record{}, false
	}
	place := agents.Record{ID: entry.ID, Parent: entry.Parent, At: entry.At}
	switch {
	case entry.Type != "message":
		return place, false
	case entry.Message.Role == "toolResult":
		place.Results = map[string]string{entry.Message.Answers: entry.Message.ResultOf()}
		return place, true
	}
	record, ok := entry.Message.Record(entry.At)
	record.ID, record.Parent = place.ID, place.Parent
	switch entry.Message.StopReason {
	case "stop":
		record.Outcome = agents.OK
	case "aborted":
		record.Outcome = agents.Aborted
	case "error":
		record.Outcome = agents.Errored
	}
	return record, ok
}

var _ agents.Historian = Program{}
