package core

import (
	"context"
	"time"

	"github.com/napisani/muxsy/api"
)

type RecoveryFinished struct {
	Action string
	Result api.Recovered
	Err    error
}

func (RecoveryFinished) event() {}

func (c *Core) Recover(p api.RecoverParams) Task {
	if c.Busy() {
		return nil
	}
	c.operation = operation{kind: operationRecovering}
	return func() Event {
		ctx, cancel := context.WithTimeout(context.Background(), api.LifecycleTimeout+time.Second)
		defer cancel()
		result, err := c.deps.Daemon.RecoverPane(ctx, p)
		return RecoveryFinished{Action: p.Action, Result: result, Err: err}
	}
}

func FailedPanes(entry Entry) []api.Pane {
	windows := entry.Session.Windows
	if entry.Window != nil {
		windows = []api.Window{*entry.Window}
	}
	var panes []api.Pane
	for _, window := range windows {
		for _, pane := range window.Panes {
			if pane.Dead && pane.Failure != nil && (entry.Pane == "" || entry.Pane == pane.ID) {
				panes = append(panes, pane)
			}
		}
	}
	return panes
}
