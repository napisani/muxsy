package core

import (
	"context"
	"errors"
	"time"

	"github.com/napisani/muxsy/api"
)

// RestartFinished carries the rows as they are after a restart, so that the
// new run is there to act on; Refreshed is whether they could be read.
type RestartFinished struct {
	Result    api.Restarted
	Err       error
	Current   api.SessionList
	Refreshed bool
}

func (RestartFinished) event() {}

func (c *Core) RestartAgent(entry Entry) (Task, error) {
	if c.Busy() {
		return nil, errors.New("another picker action is in progress")
	}
	agent, err := c.ReplyTarget(entry)
	if err != nil {
		return nil, err
	}
	if entry.Session.Ref().Remote() {
		return nil, errors.New("restart is available only on the agent's host")
	}
	if c.failedReply.recipient == agent.ID && c.failedReply.text != "" {
		return nil, errors.New("the picker has an unsent draft for this run")
	}
	c.operation = operation{kind: operationRestarting}
	return func() Event {
		ctx, cancel := context.WithTimeout(context.Background(), api.RestartTimeout+time.Second)
		defer cancel()
		result, err := c.deps.Daemon.RestartAgent(ctx, api.RestartParams{Run: agent.ID})
		if err != nil {
			return RestartFinished{Err: err}
		}
		current, err := c.list()
		return RestartFinished{Result: result, Current: current, Refreshed: err == nil}
	}, nil
}
