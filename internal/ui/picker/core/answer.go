package core

import (
	"context"
	"errors"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/ui/present"
)

// Answering is a waiting agent being answered from the picker: the screen
// it last showed, and the hash of the screen the last input left, which the
// next key names so it lands only on a screen the person saw.
type Answering struct {
	Agent   api.Agent
	Session string
	Screen  string
	Hash    string
	// Loaded is false until the agent's screen is first read.
	Loaded bool
}

// answer is the open Answering, with the input in flight and what the person
// pressed meanwhile.
type answer struct {
	Answering
	address string
	sending bool
	queued  []api.InputParams
}

// AnswerRead reports the screen an answer opens on, and AnswerRefreshed a
// later look, which is shown but leaves the hash the next key names alone.
type AnswerRead struct {
	Address string
	Read    api.ReadResult
	Err     error
}

type AnswerRefreshed struct {
	Address string
	Screen  string
}

// AnswerSent reports one input: the screen it left, or why it was refused.
type AnswerSent struct {
	Address string
	Result  api.InputResult
	Err     error
}

func (AnswerRead) event()      {}
func (AnswerRefreshed) event() {}
func (AnswerSent) event()      {}

// AnswerNote is what an answer's latest event means to the person: Ended
// says answering stopped, Err why when it failed.
type AnswerNote struct {
	Kind  AnswerNoteKind
	Agent string
	Err   error
}

type AnswerNoteKind int

const (
	// NoteUnchanged is an input that left the screen as it was.
	NoteUnchanged AnswerNoteKind = iota + 1
	// NoteMovedOn is a key refused because the screen changed by itself;
	// the keys pressed after it were dropped.
	NoteMovedOn
	// NoteNoLongerWaits ends answering: the agent waits on nothing now.
	NoteNoLongerWaits
	// NoteUnreadable ends answering: its screen could not be read.
	NoteUnreadable
	// NoteFailed ends answering: an input failed.
	NoteFailed
)

// OpenAnswer starts answering entry's agent, when it waits on someone; the
// Task reads its screen. False is a row whose agent waits on nothing, or has
// no one agent.
func (c *Core) OpenAnswer(entry Entry) (Task, bool) {
	agent, err := c.ReplyTarget(entry)
	if err != nil || !agent.State.Asking() {
		return nil, false
	}
	address := present.Qualified(agent.Host, agent.ID)
	c.answer = &answer{Answering: Answering{Agent: agent, Session: entry.Session.Name}, address: address}
	return func() Event {
		read, err := c.readScreen(address)
		return AnswerRead{Address: address, Read: read, Err: err}
	}, true
}

// RefreshAnswer reads the answered agent's screen again, to show what it
// does by itself; nil while an input is in flight, whose screen is newer.
func (c *Core) RefreshAnswer() Task {
	if c.answer == nil || !c.answer.Loaded || c.answer.sending {
		return nil
	}
	address := c.answer.address
	return func() Event {
		read, err := c.readScreen(address)
		if err != nil {
			// The next refresh tries again; an input reports its own failure.
			return nil
		}
		return AnswerRefreshed{Address: address, Screen: read.Screen}
	}
}

func (c *Core) readScreen(address string) (api.ReadResult, error) {
	ctx, cancel := context.WithTimeout(context.Background(), settingTimeout)
	defer cancel()
	return c.deps.Daemon.Read(ctx, api.ReadParams{Agent: address, Colors: true})
}

// Answer is the open answer; false when none is.
func (c *Core) Answer() (Answering, bool) {
	if c.answer == nil {
		return Answering{}, false
	}
	return c.answer.Answering, true
}

// CloseAnswer stops answering; an input in flight still lands.
func (c *Core) CloseAnswer() { c.answer = nil }

// TakeAnswerNote is what the latest answer event means to the person, once.
func (c *Core) TakeAnswerNote() (AnswerNote, bool) {
	note := c.answerNote
	c.answerNote = nil
	if note == nil {
		return AnswerNote{}, false
	}
	return *note, true
}

// AnswerKeys presses keys, InputKeys names or characters, in the answered
// agent's pane, and AnswerText types text there. Each waits behind the one in
// flight, so it names the screen that one left; the Task is nil while one is.
func (c *Core) AnswerKeys(keys ...string) Task {
	return c.answerInput(api.InputParams{Keys: keys})
}

func (c *Core) AnswerText(text string) Task {
	return c.answerInput(api.InputParams{Text: text})
}

func (c *Core) answerInput(input api.InputParams) Task {
	if c.answer == nil {
		return nil
	}
	c.answer.queued = append(c.answer.queued, input)
	return c.NextAnswer()
}

// NextAnswer sends the oldest input pressed while another was in flight,
// once none is; nil when there is nothing to send yet.
func (c *Core) NextAnswer() Task {
	open := c.answer
	if open == nil || !open.Loaded || open.sending || len(open.queued) == 0 {
		return nil
	}
	params := open.queued[0]
	open.queued = open.queued[1:]
	params.Agent, params.ScreenHash = open.address, open.Hash
	open.sending = true
	return func() Event {
		ctx, cancel := context.WithTimeout(context.Background(), settingTimeout)
		defer cancel()
		result, err := c.deps.Daemon.Input(ctx, params)
		c.deps.Logger.Info("action.answer", "agent", params.Agent, "keys", len(params.Keys), "text", len(params.Text), "err", errorText(err))
		return AnswerSent{Address: params.Agent, Result: result, Err: err}
	}
}

// applyAnswer folds a read or an input into the open answer and notes what
// it means; false for one of an answer since closed.
func (c *Core) applyAnswer(event Event) bool {
	open := c.answer
	switch ev := event.(type) {
	case AnswerRead:
		if open == nil || ev.Address != open.address {
			return false
		}
		if ev.Err != nil {
			c.endAnswer(NoteUnreadable, ev.Err)
			return true
		}
		open.Screen, open.Hash, open.Loaded = ev.Read.Screen, ev.Read.ScreenHash, true
	case AnswerRefreshed:
		// The person has not answered this screen yet: a key still names
		// the last one an input confirmed, and is refused if it moved.
		if open == nil || ev.Address != open.address || open.sending {
			return false
		}
		open.Screen = ev.Screen
	case AnswerSent:
		if open == nil || ev.Address != open.address {
			return false
		}
		open.sending = false
		now, movedOn := api.ScreenNow(ev.Err)
		switch {
		case ev.Err == nil:
			open.Screen, open.Hash = ev.Result.Screen, ev.Result.ScreenHash
			open.Agent.State = ev.Result.State
			if !ev.Result.Changed {
				c.answerNote = &AnswerNote{Kind: NoteUnchanged, Agent: open.Agent.ID}
			}
		case movedOn:
			// Keys pressed for the screen that went would land on another.
			open.Screen, open.Hash, open.queued = now.Screen, now.ScreenHash, nil
			c.answerNote = &AnswerNote{Kind: NoteMovedOn, Agent: open.Agent.ID}
		case errors.Is(ev.Err, api.ErrNotWaiting):
			c.endAnswer(NoteNoLongerWaits, nil)
		default:
			c.endAnswer(NoteFailed, ev.Err)
		}
	}
	return true
}

// answerListed ends the answer once its agent waits on nothing, or is gone,
// as the list now says.
func (c *Core) answerListed() {
	if c.answer == nil {
		return
	}
	for _, agent := range c.agents {
		if agent.ID == c.answer.Agent.ID && agent.Host == c.answer.Agent.Host {
			if agent.State.Asking() {
				c.answer.Agent = agent
				return
			}
			break
		}
	}
	c.endAnswer(NoteNoLongerWaits, nil)
}

func (c *Core) endAnswer(kind AnswerNoteKind, err error) {
	c.answerNote = &AnswerNote{Kind: kind, Agent: c.answer.Agent.ID, Err: err}
	c.answer = nil
}
