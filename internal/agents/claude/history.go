package claude

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/napisani/muxsy/internal/agents"
)

func (Program) Turns(ctx context.Context, from agents.HistorySource, before string, limit int) ([]agents.Turn, error) {
	return agents.FileTurns(ctx, from.Transcript, before, limit, readRecord)
}

// interruptRecord begins the message Claude records, as if a person had sent
// it, when they interrupt a turn.
const interruptRecord = "[Request interrupted by user"

// readRecord reads a session file line, each of which names the one before it
// on its branch. A subagent's lines are a conversation of their own.
func readRecord(data []byte) (agents.Record, bool) {
	var line struct {
		Type   string `json:"type"`
		ID     string `json:"uuid"`
		Parent string `json:"parentUuid"`
		// BeforeCompaction is the parent of a line that compacting made a root.
		BeforeCompaction string    `json:"logicalParentUuid"`
		At               time.Time `json:"timestamp"`
		Sidechain        bool      `json:"isSidechain"`
		Meta             bool      `json:"isMeta"`
		Summary          bool      `json:"isCompactSummary"`
		Failed           bool      `json:"isApiErrorMessage"`
		Message          struct {
			agents.Message
			StopReason string `json:"stop_reason"`
		} `json:"message"`
	}
	if json.Unmarshal(data, &line) != nil || line.Sidechain {
		return agents.Record{}, false
	}
	if line.Parent == "" {
		line.Parent = line.BeforeCompaction
	}
	place := agents.Record{ID: line.ID, Parent: line.Parent, At: line.At}
	if line.Meta || line.Summary || line.Type != "user" && line.Type != "assistant" {
		return place, false
	}
	record, ok := line.Message.Record(line.At)
	record.ID, record.Parent = place.ID, place.Parent
	for index := range record.Steps {
		// An MCP server's tool is mcp__server__tool.
		if parts := strings.Split(record.Steps[index].Tool, "__"); len(parts) > 2 {
			record.Steps[index].Tool = strings.Join(parts[2:], "__")
		}
	}
	switch {
	case strings.HasPrefix(record.Prompt, interruptRecord):
		place.Outcome = agents.Aborted
		return place, true
	case line.Failed:
		record.Outcome = agents.Errored
	case line.Message.StopReason == "end_turn":
		record.Outcome = agents.OK
	}
	return record, ok
}

var _ agents.Historian = Program{}
