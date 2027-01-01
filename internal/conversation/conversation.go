// Package conversation reads an agent's conversation, a page of turns at a time,
// from the record its program keeps. It copies none of it.
package conversation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/delivery"
	"github.com/napisani/muxsy/internal/command"
)

const (
	pageTurns    = 10
	maxPageTurns = 50
	// maxTurnText bounds a prompt or an answer, and maxTurnSteps the steps of
	// one turn: the latest ones, which a person looks for. The latest of those
	// are whole until they come to maxStepsText, and the ones before them a
	// line each.
	maxTurnText  = 64 << 10
	maxTurnSteps = 200
	maxStepsText = 32 << 10
	// maxTurnDetail bounds the inputs and outputs of one turn's steps.
	maxTurnDetail = 64 << 10
)

// Sources are what a Reader reads and joins.
type Sources struct {
	// Program is the program an agent runs, by the agent's id.
	Program func(agent string) (agents.Program, bool)
	// Command starts a program, for one whose own command hands out its
	// conversations through Run; either may be nil.
	Command func(kind agents.Kind) ([]string, error)
	Run     command.Runner
	// Sent are the sends an agent has taken, latest first, which say who its
	// prompts came from.
	Sent func(agent string) []delivery.Send
	// Reply is an agent's latest reply, from its report or its record.
	Reply func(agent agents.Agent) (string, error)
}

// Reader reads conversations. Clients that ask together share one reading, and
// a record is read again only once it can say more.
type Reader struct {
	from  Sources
	now   func() time.Time
	cache cache
}

// NewReader reads conversations from sources.
func NewReader(from Sources) *Reader { return &Reader{from: from, now: time.Now} }

// Page is a page of agent's conversation: its latest turns, or those before
// at.Before. An error means there is no such page. A conversation that cannot
// be read is a page whose Problem says why.
func (r *Reader) Page(ctx context.Context, agent agents.Agent, at api.HistoryParams) (api.History, error) {
	if at.Limit == 0 {
		at.Limit = pageTurns
	}
	if at.Limit < 1 || at.Limit > maxPageTurns {
		return api.History{}, fmt.Errorf("limit is 1 to %d turns", maxPageTurns)
	}
	shown := api.History{Agent: agent.ID, Turns: []api.Turn{}}
	read, err := r.read(ctx, agent, at)
	switch {
	case errors.Is(err, agents.ErrBadCursor):
		return api.History{}, err
	case errors.Is(err, agents.ErrNoTranscript):
	case err != nil:
		shown.Problem = err.Error()
		return shown, nil
	}
	latest := at.Before == ""
	if len(read.turns) == 0 && latest {
		// An answer with no conversation around it is a record muxsy cannot
		// make out, as after an update that changed its format.
		if reply, err := r.from.Reply(agent); err == nil && reply != "" {
			shown.Problem = fmt.Sprintf("muxsy found no conversation in %s's own record", agent.Kind)
		}
		return shown, nil
	}
	sends := r.from.Sent(agent.ID)
	shown.Older = read.older
	for _, turn := range read.turns {
		shown.Turns = append(shown.Turns, turn.shown(sends, at.Detail))
	}
	if last := len(shown.Turns) - 1; last >= 0 && latest && shown.Turns[last].Outcome == "" {
		underWay(&shown.Turns[last], agent)
	}
	return shown, nil
}

// underWay completes the latest turn, whose record does not say it ended, with
// what the agent has reported.
func underWay(turn *api.Turn, agent agents.Agent) {
	turn.Running = agent.State == agents.Working || agent.State.Asking()
	if !turn.Running && turn.Answer == "" {
		// Its report can come before its record.
		turn.Answer, turn.Cut = agents.CutText(agent.Reply, maxTurnText)
	}
}

func (r *Reader) read(ctx context.Context, agent agents.Agent, at api.HistoryParams) (page, error) {
	program, ok := r.from.Program(agent.ID)
	if !ok {
		return page{}, fmt.Errorf("muxsy does not know %s's program %q", agent.ID, agent.Kind)
	}
	historian, ok := program.(agents.Historian)
	if !ok {
		return page{}, fmt.Errorf("%s keeps no conversation on this machine", agent.Kind)
	}
	from := agents.HistorySource{Conversation: agents.Conversation{ID: agent.Session, Transcript: agent.Transcript}, Run: r.from.Run}
	key := pageKey{agent.Transcript, at.Before, at.Limit}
	now := version{starts: agent.Starts, settles: agent.Settles}
	if agent.Transcript == "" {
		if r.from.Command == nil || r.from.Run == nil {
			return page{}, agents.ErrNoTranscript
		}
		var err error
		if from.Command, err = r.from.Command(agent.Kind); err != nil {
			return page{}, err
		}
		key.record = string(agent.Kind) + ":" + agent.Session
	} else if info, err := os.Stat(agent.Transcript); err == nil {
		now.size, now.modified = info.Size(), info.ModTime()
	}
	return r.cache.page(key, now, r.now, func() ([]agents.Turn, error) {
		return historian.Turns(ctx, from, at.Before, at.Limit)
	})
}

// turn is a turn as it is shown, but for who sent its prompt, which the sends
// know, and for whether its steps show their detail.
type turn struct {
	api.Turn
	prompt delivery.Prompt
}

type page struct {
	turns []turn
	older string
}

// keep cuts turns to what is shown, so that no page holds on to a pasted log or
// the text of a file read whole.
func keep(read []agents.Turn) page {
	kept := page{turns: make([]turn, 0, len(read))}
	if len(read) > 0 {
		kept.older = read[0].Cursor
	}
	for _, from := range read {
		one := turn{prompt: delivery.ReadPrompt(from.Prompt, maxTurnText), Turn: api.Turn{
			ID: from.ID, StepCount: len(from.Steps), Steps: keepSteps(from.Steps),
			Outcome: api.AgentOutcome(from.Outcome), Began: from.Began, Ended: from.Ended,
		}}
		one.Answer, one.Cut = agents.CutText(from.Answer, maxTurnText)
		kept.turns = append(kept.turns, one)
	}
	return kept
}

func keepSteps(steps []agents.Step) []api.TurnStep {
	var kept []api.TurnStep
	left, detail := maxStepsText, 0
	for _, step := range slices.Backward(steps[max(0, len(steps)-maxTurnSteps):]) {
		text := agents.StepText(step.Text)
		if left -= len(text); left < 0 {
			text = agents.OneLine(step.Text)
		}
		one := api.TurnStep{Widget: openedWidget(step), Tool: strings.Clone(step.Tool), Text: strings.Clone(text)}
		if detail += len(step.Call) + len(step.Input) + len(step.Output); detail <= maxTurnDetail {
			one.Call, one.Input, one.Output = strings.Clone(step.Call), step.Input, step.Output
		}
		kept = append(kept, one)
	}
	slices.Reverse(kept)
	return kept
}

// openedWidget is the widget a step opened, when it opened a new one.
func openedWidget(step agents.Step) string {
	if step.Tool != "widget_open" && !strings.HasSuffix(step.Tool, "__widget_open") {
		return ""
	}
	var ref api.WidgetRef
	if json.Unmarshal([]byte(step.Output), &ref) != nil || ref.Revision != 1 || !api.IsWidgetID(ref.ID) {
		return ""
	}
	return ref.ID
}

// shown is the turn for a client. It copies the steps it changes: the page they
// came from is kept for the next reader.
func (t turn) shown(sends []delivery.Send, detail bool) api.Turn {
	prompt := t.prompt.SentBy(sends, t.Began)
	shown := t.Turn
	shown.Prompt, shown.Cut = prompt.Message, t.Cut || prompt.Cut
	shown.From, shown.Via, shown.Widget, shown.Automation = prompt.From, prompt.Via, prompt.Widget, prompt.Cause
	if !detail {
		shown.Steps = slices.Clone(shown.Steps)
		for index := range shown.Steps {
			shown.Steps[index].Call, shown.Steps[index].Input, shown.Steps[index].Output = "", nil, ""
		}
	}
	return shown
}
