package agents

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/napisani/muxsy/internal/command"
)

// Turn is a prompt and what came of it, in words any agent has.
type Turn struct {
	// ID is the prompt's in the agent's own record.
	ID     string
	Prompt string
	// Steps are the tools called and what was said between them, in order.
	Steps []Step
	// Answer is what was said after the last tool.
	Answer string
	// Outcome is how the turn ended, when the record says.
	Outcome      Outcome
	Began, Ended time.Time
	// Cursor is where the turns before this one are read from, or empty for
	// the first.
	Cursor string
}

// Step is a tool called, with what it was called on, or something said when
// Tool is empty.
type Step struct {
	Tool, Text string
	// Aside is something said on the way that the program marks as no answer.
	Aside bool
}

// Historian reads the conversation an agent keeps itself.
type Historian interface {
	// Turns are the latest limit turns, or those before a Turn's Cursor,
	// oldest first.
	Turns(ctx context.Context, from HistorySource, before string, limit int) ([]Turn, error)
}

// HistorySource is where a conversation is kept. A program whose own command
// hands it out runs Command, the one that starts it, through Run.
type HistorySource struct {
	Conversation
	Run     command.Runner
	Command []string
}

// ErrBadCursor is a cursor no Turn of the conversation has.
var ErrBadCursor = errors.New("that is no place in this conversation")

// Record is what one entry of an agent's record adds to the conversation.
type Record struct {
	// ID and Parent place it in a record kept as a tree, where a prompt taken
	// back leaves a branch behind. Both are empty in one kept as a line.
	ID, Parent string
	// TurnID names the turn a prompt starts, where ID does not.
	TurnID string
	At     time.Time
	// IsPrompt starts a turn with Prompt; otherwise Steps follow what the
	// turn has.
	IsPrompt bool
	Prompt   string
	Steps    []Step
	Outcome  Outcome
	cursor   string
}

// ReadRecord reads one line of a session file; false for one that is no part
// of the conversation or that it does not know. In a tree, such a line still
// has its ID and Parent, since the branch goes through it.
type ReadRecord func(line []byte) (Record, bool)

// TurnsOf assembles records, oldest first. What comes before the first prompt
// belongs to a turn not in them, and is left out.
func TurnsOf(records []Record) []Turn {
	var turns []Turn
	for _, record := range records {
		if record.IsPrompt {
			turns = append(turns, Turn{ID: cmp.Or(record.TurnID, record.ID), Prompt: strings.TrimSpace(record.Prompt), Began: record.At, Ended: record.At, Cursor: record.cursor})
			continue
		}
		if len(turns) == 0 {
			continue
		}
		turn := &turns[len(turns)-1]
		turn.Steps = append(turn.Steps, record.Steps...)
		if record.At.After(turn.Ended) {
			turn.Ended = record.At
		}
		if record.Outcome != "" {
			turn.Outcome = record.Outcome
		}
	}
	for index := range turns {
		turns[index].Answer, turns[index].Steps = answerOf(turns[index].Steps)
	}
	return turns
}

// answerOf splits off what was said after the last tool.
func answerOf(steps []Step) (string, []Step) {
	from := len(steps)
	for from > 0 && steps[from-1].Tool == "" && !steps[from-1].Aside {
		from--
	}
	said := make([]string, 0, len(steps)-from)
	for _, step := range steps[from:] {
		if text := strings.TrimSpace(step.Text); text != "" {
			said = append(said, text)
		}
	}
	return strings.Join(said, "\n\n"), steps[:from]
}

// TurnsBefore pages turns already read whole, whose cursors are their places.
func TurnsBefore(turns []Turn, before string, limit int) ([]Turn, error) {
	end := len(turns)
	if before != "" {
		at, err := strconv.Atoi(before)
		if err != nil || at < 0 || at > end {
			return nil, ErrBadCursor
		}
		end = at
	}
	page := slices.Clone(turns[max(0, end-limit):end])
	for index := range page {
		if place := end - len(page) + index; place > 0 {
			page[index].Cursor = strconv.Itoa(place)
		}
	}
	return page, nil
}

// maxHistoryScan bounds how much of a session file one page reads, which one
// turn full of pictures can approach.
const maxHistoryScan = 256 << 20

// FileTurns are the turns of a session file of one record a line. It reads
// from the end, since a long conversation's file is hundreds of megabytes,
// and follows each record to its parent when the file keeps a tree.
func FileTurns(ctx context.Context, path, before string, limit int, read ReadRecord) ([]Turn, error) {
	file, size, err := OpenRecord(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return ReadTurns(ctx, file, size, before, limit, read)
}

// ReadTurns is FileTurns over a file already opened, size bytes long.
func ReadTurns(ctx context.Context, file io.ReaderAt, size int64, before string, limit int, read ReadRecord) ([]Turn, error) {
	end, parent := size, ""
	if before != "" {
		offset, id, ok := strings.Cut(before, "|")
		at, err := strconv.ParseInt(offset, 10, 64)
		if !ok || err != nil || at < 0 || at > size {
			return nil, ErrBadCursor
		}
		end, parent = at, id
	}
	// next is the record the branch goes through; none yet until the latest.
	next, following := parent, parent != ""
	var records []Record
	prompts := 0
	err := linesBackward(ctx, file, end, max(0, end-maxHistoryScan), func(offset int64, line []byte) bool {
		record, ok := read(line)
		if record.ID != "" {
			if following && record.ID != next {
				return true
			}
			next, following = record.Parent, true
		}
		first := following && next == ""
		if ok {
			if record.IsPrompt {
				prompts++
				if record.ID == "" && record.TurnID == "" {
					record.TurnID = "at-" + strconv.FormatInt(offset, 10)
				}
				if !first {
					record.cursor = strconv.FormatInt(offset, 10) + "|" + next
				}
			}
			records = append(records, record)
		}
		return prompts < limit && !first
	})
	if err != nil {
		return nil, err
	}
	slices.Reverse(records)
	return TurnsOf(records), nil
}

// linesBackward calls line with each whole line of file between from and end,
// last first, with where it starts, until line returns false. A last line
// still being written, with no line break, is no whole line.
func linesBackward(ctx context.Context, file io.ReaderAt, end, from int64, line func(offset int64, line []byte) bool) error {
	// One line of pictures can be tens of megabytes, so the reads grow.
	chunk := int64(256 << 10)
	// held is what was read of the line that starts before at.
	var held []byte
	whole := false
	for at := end; at > from; {
		if err := ctx.Err(); err != nil {
			return err
		}
		size := min(chunk, at-from)
		data := make([]byte, size, size+int64(len(held)))
		if _, err := file.ReadAt(data, at-size); err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		at -= size
		if !whole {
			last := bytes.LastIndexByte(data, '\n')
			if last < 0 {
				chunk *= 2
				continue
			}
			data, whole = data[:last], true
		}
		data = append(data, held...)
		for {
			start := bytes.LastIndexByte(data, '\n')
			if start < 0 {
				break
			}
			if start+1 < len(data) && !line(at+int64(start)+1, data[start+1:]) {
				return nil
			}
			data = data[:start]
		}
		if held = data; int64(len(held)) >= chunk {
			chunk *= 2
		}
		if at == 0 && len(held) > 0 {
			line(0, held)
		}
	}
	return nil
}

// stepText is the longest a step's text is kept: a line to recognize it by.
const stepText = 300

// called are the arguments that say what a tool was used on, most telling
// first.
var called = []string{"command", "cmd", "file_path", "path", "pattern", "query", "url", "description", "title", "prompt", "task", "action", "code", "input"}

// ToolStep is a call of the tool name with args, a JSON object of its
// arguments or a string.
func ToolStep(name string, args json.RawMessage) Step {
	step := Step{Tool: name}
	var text string
	if json.Unmarshal(args, &text) == nil {
		step.Text = OneLine(text)
		return step
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(args, &fields) != nil {
		return step
	}
	for _, field := range called {
		if json.Unmarshal(fields[field], &text) == nil && strings.TrimSpace(text) != "" {
			step.Text = OneLine(text)
			return step
		}
	}
	return step
}

// OneLine is the first line of text that says something, cut to a step's
// length.
func OneLine(text string) string {
	first, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	runes := []rune(strings.TrimSpace(first))
	if len(runes) <= stepText {
		return string(runes)
	}
	return string(runes[:stepText]) + "…"
}

// Said is text the agent wrote, as a step.
func Said(text string) Step { return Step{Text: strings.TrimSpace(text)} }
