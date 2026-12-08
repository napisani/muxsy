package core

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/ui/present"
)

// The reply's delivery is followed until it settles, which delivery bounds
// at ten seconds once the reply is typed; a reply queued longer is reported
// as still going.
const (
	replyFollow = 15 * time.Second
	replyPoll   = 200 * time.Millisecond
)

// NoTargetError is a row a reply has no one agent to go to: none runs in
// it, or Several do and the row does not say which.
type NoTargetError struct {
	Session string
	Several bool
}

func (e *NoTargetError) Error() string {
	if e.Several {
		return fmt.Sprintf("several agents run in %s; list its windows with Tab and pick one", e.Session)
	}
	return fmt.Sprintf("no agent runs in %s", e.Session)
}

// ReplyTarget is the agent a reply to entry goes to: the one running in its
// window's panes, or on a Session's row, its only agent, else the only one
// in the window it shows.
func (c *Core) ReplyTarget(entry Entry) (api.Agent, error) {
	session := entry.Session
	windows := session.Windows
	switch {
	case entry.Pane != "":
		windows = []api.Window{{Panes: []api.Pane{{ID: entry.Pane}}}}
	case entry.Window != nil:
		windows = []api.Window{*entry.Window}
	}
	found := c.agentsIn(session.Host, windows)
	if len(found) > 1 && entry.Window == nil {
		// Several agents narrow to the shown window's, when it has just one.
		shown := slices.IndexFunc(windows, func(window api.Window) bool { return window.Active })
		if shown >= 0 {
			if inShown := c.agentsIn(session.Host, windows[shown:shown+1]); len(inShown) == 1 {
				found = inShown
			}
		}
	}
	if len(found) == 1 {
		return found[0], nil
	}
	return api.Agent{}, &NoTargetError{Session: session.Name, Several: len(found) > 1}
}

// SessionAgents are the agents running in any of session's windows.
func (c *Core) SessionAgents(session api.Session) []api.Agent {
	return c.agentsIn(session.Host, session.Windows)
}

func (c *Core) agentsIn(host string, windows []api.Window) []api.Agent {
	return slices.DeleteFunc(present.AgentsIn(host, windows, c.agents), func(agent api.Agent) bool {
		return agent.State == api.AgentExited
	})
}

type failedReply struct{ recipient, text string }

// OpenReply opens the reply bar on entry's agent and restores any failed
// draft for that recipient.
func (c *Core) OpenReply(entry Entry) error {
	agent, err := c.ReplyTarget(entry)
	if err != nil {
		return err
	}
	c.replyingTo = present.Qualified(agent.Host, agent.ID)
	c.skills = promptSkills{}
	if c.failedReply.recipient == c.replyingTo {
		c.draft = Prompt{}.Type(c.failedReply.text)
		c.failedReply = failedReply{}
	}
	return nil
}

// Draft is the open reply's text; false when the reply bar is closed.
func (c *Core) Draft() (string, bool) { return c.draft.Text(), c.replyingTo != "" }

// ReplyInput applies one key to the open reply: action, or text typed or
// pasted when action is empty. ReplySend starts the send to entry's agent and
// closes the bar, returning its Task; an error is a refusal to show, which
// leaves the bar open.
func (c *Core) ReplyInput(action Action, text string, entry Entry) (Task, error) {
	if c.replyingTo == "" {
		return nil, nil
	}
	switch action {
	case "":
		c.draft = c.draft.Type(text)
	case ReplyNewline:
		c.draft = c.draft.Newline()
	case ReplyBackspace:
		c.draft = c.draft.Backspace()
	case ReplyCancel:
		c.replyingTo, c.draft = "", Prompt{}
	case ReplySend:
		if strings.TrimSpace(c.draft.Text()) == "" {
			return nil, errors.New("type a reply first")
		}
		agent, err := c.ReplyTarget(entry)
		if err != nil {
			return nil, err
		}
		if present.Qualified(agent.Host, agent.ID) != c.replyingTo {
			return nil, errors.New("the reply target changed; the draft was not sent")
		}
		task := c.reply(agent, entry.Session.Name, c.draft.Text())
		c.replyingTo, c.draft = "", Prompt{}
		return task, nil
	}
	return nil, nil
}

func (c *Core) rememberFailedReply(event ReplySent) {
	if event.Err == nil || event.recipient == "" {
		return
	}
	if event.recipient == c.replyingTo {
		if c.draft.Empty() {
			c.draft = Prompt{}.Type(event.Text)
		}
	} else if c.failedReply.recipient == "" {
		c.failedReply = failedReply{recipient: event.recipient, text: event.Text}
	}
}

func (c *Core) reply(agent api.Agent, session, text string) Task {
	address := present.Qualified(agent.Host, agent.ID)
	return func() Event {
		sent := ReplySent{Kind: agent.Kind, Session: session, Text: text, recipient: address}
		sent.Send, sent.Err = c.send(address, text)
		if sent.Err == nil {
			sent.Send, sent.Following = c.follow(sent.Send)
		}
		c.deps.Logger.Info("action.reply", "agent", address, "state", sent.Send.State, "err", errorText(sent.Err), "following", errorText(sent.Following))
		return sent
	}
}

// send queues text for the agent at address.
func (c *Core) send(address, text string) (api.Send, error) {
	ctx, cancel := context.WithTimeout(context.Background(), settingTimeout)
	defer cancel()
	return c.deps.Daemon.Send(ctx, api.SendParams{Agent: address, Text: text})
}

// follow asks after a send until it leaves the queue or replyFollow passes.
func (c *Core) follow(sent api.Send) (api.Send, error) {
	ctx, cancel := context.WithTimeout(context.Background(), replyFollow)
	defer cancel()
	for queued(sent) {
		select {
		case <-ctx.Done():
			return sent, nil
		case <-time.After(replyPoll):
		}
		next, err := c.deps.Daemon.SendStatus(ctx, sent.ID)
		if errors.Is(err, context.DeadlineExceeded) {
			return sent, nil
		}
		if err != nil {
			return sent, err
		}
		sent = next
	}
	return sent, nil
}

// queued reports a send not yet held, delivered or given up on.
func queued(sent api.Send) bool {
	return sent.State == api.SendQueued || sent.State == api.SendSubmitting
}
