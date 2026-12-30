package opencode

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/command"
)

// asked is how many messages one request asks for, maxAnswer how many bytes it
// may bring, and maxRequests how many requests one page of turns may take.
const (
	asked       = 100
	maxAnswer   = 64 << 20
	maxRequests = 10
)

// message is one of a session's as OpenCode's API gives it.
type message struct {
	ID   string `json:"id"`
	Type string `json:"type"`
	Time struct {
		Created   int64 `json:"created"`
		Completed int64 `json:"completed"`
	} `json:"time"`
	Text    string `json:"text"`
	Outcome string `json:"outcome"`
	Content []struct {
		Type  string `json:"type"`
		Text  string `json:"text"`
		Name  string `json:"name"`
		State struct {
			Input json.RawMessage `json:"input"`
		} `json:"state"`
	} `json:"content"`
}

func (m message) record() (agents.Record, bool) {
	at := m.Time.Completed
	if at == 0 {
		at = m.Time.Created
	}
	record := agents.Record{TurnID: m.ID, At: time.UnixMilli(at)}
	switch m.Type {
	case "user":
		record.IsPrompt, record.Prompt = true, m.Text
	case "assistant":
		for _, part := range m.Content {
			switch part.Type {
			case "text":
				record.Steps = append(record.Steps, agents.Said(part.Text))
			case "tool":
				record.Steps = append(record.Steps, agents.ToolStep(part.Name, part.State.Input))
			}
		}
	case "idle":
		switch m.Outcome {
		case "succeeded":
			record.Outcome = agents.OK
		case "interrupted":
			record.Outcome = agents.Aborted
		case "failed":
			record.Outcome = agents.Errored
		}
	default:
		return record, false
	}
	return record, true
}

// Turns asks OpenCode itself, whose server keeps every session. Its cursors
// stand between messages, so a turn's is one of them and how many messages of
// the answer to it are newer than the turn's prompt.
func (Program) Turns(ctx context.Context, from agents.HistorySource, before string, limit int) ([]agents.Turn, error) {
	if !sessionID.MatchString(from.ID) {
		return nil, agents.ErrNoTranscript
	}
	cursor, skip := "", 0
	if before != "" {
		skipped, rest, ok := strings.Cut(before, "|")
		count, err := strconv.Atoi(skipped)
		if !ok || err != nil || count < 0 || count > asked {
			return nil, agents.ErrBadCursor
		}
		cursor, skip = rest, count
	}
	var records []agents.Record
	// cursors are where the turn of each prompt in records began, newest first.
	var cursors []string
	for range maxRequests {
		page, next, err := messages(ctx, from, cursor)
		if err != nil {
			return nil, err
		}
		for index, m := range page {
			if index < skip {
				continue
			}
			record, ok := m.record()
			if !ok {
				continue
			}
			records = append(records, record)
			if record.IsPrompt {
				at := strconv.Itoa(index+1) + "|" + cursor
				if next == "" && index+1 == len(page) {
					at = ""
				}
				cursors = append(cursors, at)
			}
			if len(cursors) == limit {
				break
			}
		}
		if len(cursors) == limit || next == "" || len(page) == 0 {
			break
		}
		cursor, skip = next, 0
	}
	slices.Reverse(records)
	slices.Reverse(cursors)
	turns := agents.TurnsOf(records)
	for index := range turns {
		turns[index].Cursor = cursors[index]
	}
	return turns, nil
}

// messages are the session's next messages after cursor, newest first, and
// the cursor after them.
func messages(ctx context.Context, from agents.HistorySource, cursor string) ([]message, string, error) {
	query := url.Values{"limit": {strconv.Itoa(asked)}, "order": {"desc"}}
	if cursor != "" {
		query = url.Values{"limit": {strconv.Itoa(asked)}, "cursor": {cursor}}
	}
	// With the --standalone it is started with, this leaves no server behind.
	args := append(slices.Clone(from.Command[1:]), "api", "GET", "/api/session/"+from.ID+"/message?"+query.Encode())
	output, err := command.RunBounded(ctx, from.Run, maxAnswer, from.Command[0], args...)
	if err != nil {
		return nil, "", fmt.Errorf("ask OpenCode for the conversation: %w", err)
	}
	var page struct {
		Data   []message `json:"data"`
		Cursor struct {
			Next string `json:"next"`
		} `json:"cursor"`
	}
	if err := json.Unmarshal(output, &page); err != nil {
		return nil, "", fmt.Errorf("read OpenCode's answer: %w", err)
	}
	if len(page.Data) < asked {
		page.Cursor.Next = ""
	}
	return page.Data, page.Cursor.Next, nil
}

var _ agents.Historian = Program{}
