package core

import (
	"context"
	"errors"
	"strings"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/ui/present"
)

// ForkField is a field of the fork form, in the order Tab moves through them.
type ForkField int

const (
	ForkName ForkField = iota
	ForkWhere
	ForkPrompt
	ForkModel
	ForkEffort
)

// ForkForm is the open fork form: the agent whose conversation is copied,
// and the new agent's name, place and first prompt. Its methods return the
// changed form.
type ForkForm struct {
	api.AgentTuning
	// Agent is the agent forked, and Session the name of the session that
	// shows it.
	Agent   api.Agent
	Session string
	name    string
	// Here starts the copy in a new session in the agent's directory, not a
	// new worktree.
	Here   bool
	prompt Prompt
	focus  ForkField
}

// Name is the new worktree's and session's name; empty lets the daemon name
// it after the agent's session.
func (f ForkForm) Name() string { return f.name }

// Prompt is the new agent's first message, empty for none.
func (f ForkForm) Prompt() string { return f.prompt.Text() }

// Focus is the field keys go to.
func (f ForkForm) Focus() ForkField { return f.focus }

// OpenFork opens the fork form on the agent a reply to entry would reach; an
// error says why entry has none to fork.
func (c *Core) OpenFork(entry Entry) error {
	agent, err := c.ReplyTarget(entry)
	if err != nil {
		return err
	}
	c.forking = &ForkForm{Agent: agent, Session: entry.Session.Name}
	c.skills = promptSkills{}
	return nil
}

// Forking is the open fork form; false when it is closed.
func (c *Core) Forking() (ForkForm, bool) {
	if c.forking == nil {
		return ForkForm{}, false
	}
	return *c.forking, true
}

// ForkInput applies one key to the open fork form: action, or text typed when
// action is empty. Submitting starts the fork and returns its Task; an error
// is the form's refusal, to show. Input waits while a fork runs.
func (c *Core) ForkInput(action Action, text string) (Task, error) {
	if c.forking == nil || c.Busy() {
		return nil, nil
	}
	form := *c.forking
	switch action {
	case "":
		form = form.typed(text)
	case FormCancel:
		c.forking = nil
		return nil, nil
	case FormNext:
		form.focus = (form.focus + 1) % (ForkEffort + 1)
	case FormPrev:
		form.focus = (form.focus + ForkEffort) % (ForkEffort + 1)
	case FormChooseNext, FormChoosePrev:
		if form.focus == ForkWhere {
			form.Here = !form.Here
		}
	case FormBackspace:
		form = form.backspaced()
	case FormNewline:
		if form.focus == ForkPrompt {
			form.prompt = form.prompt.Newline()
		}
	case FormSubmit:
		c.forking = nil
		return c.fork(form), nil
	}
	c.forking = &form
	return nil, nil
}

// ForkPaste adds pasted text to the fork form's focused text field.
func (c *Core) ForkPaste(text string) {
	if c.forking != nil && !c.Busy() {
		form := c.forking.typed(text)
		c.forking = &form
	}
}

func (f ForkForm) typed(text string) ForkForm {
	switch f.focus {
	case ForkName:
		// A name is one line, as a worktree's and a session's are.
		f.name += strings.Map(func(r rune) rune {
			if r == '\n' || r == '\r' || r == '\t' {
				return -1
			}
			return r
		}, text)
	case ForkModel:
		f.Model += present.Line(text)
	case ForkEffort:
		f.Effort += present.Line(text)
	case ForkPrompt:
		f.prompt = f.prompt.Type(text)
	case ForkWhere:
	}
	return f
}

func (f ForkForm) backspaced() ForkForm {
	switch f.focus {
	case ForkName, ForkModel, ForkEffort:
		field := &f.name
		if f.focus == ForkModel {
			field = &f.Model
		} else if f.focus == ForkEffort {
			field = &f.Effort
		}
		runes := []rune(*field)
		*field = string(runes[:max(len(runes)-1, 0)])
	case ForkPrompt:
		f.prompt = f.prompt.Backspace()
	case ForkWhere:
	}
	return f
}

// fork starts agent.fork for form, followed by a switch to the new Session.
func (c *Core) fork(form ForkForm) Task {
	c.operation = operation{kind: operationCreating}
	host := present.AgentHost(form.Agent)
	params := api.ForkParams{AgentTuning: form.AgentTuning, Agent: present.Qualified(host, form.Agent.ID), Name: strings.TrimSpace(form.name), Here: form.Here, Prompt: form.Prompt()}
	return func() Event {
		err := c.forked(host, params)
		c.deps.Logger.Info("action.fork", "agent", params.Agent, "name", params.Name, "here", params.Here, "err", errorText(err))
		return ForkFinished{Err: err}
	}
}

func (c *Core) forked(host string, params api.ForkParams) error {
	ctx, cancel := context.WithTimeout(context.Background(), api.WorktreeTimeout)
	defer cancel()
	spawned, err := c.deps.Daemon.Fork(ctx, params)
	for _, warning := range spawned.Warnings {
		c.deps.Logger.Warn("action.fork", "agent", params.Agent, "hook", warning)
	}
	if errors.Is(err, api.ErrUntrusted) {
		return errors.New(err.Error() + "; trust the repo first: muxsy repo trust")
	}
	if err != nil {
		return err
	}
	return c.switchTo(api.Session{Host: host, ID: spawned.Session, Name: spawned.SessionName}, "")
}
