package core

import (
	"context"
	"time"

	"github.com/napisani/muxsy/api"
)

// StoppedRead is the stopped agents whose latest run was in Entry's
// session, read for its recovery menu; Err leaves the menu to failed panes.
type StoppedRead struct {
	Entry  Entry
	Agents []api.StoppedAgent
	Err    error
}

func (StoppedRead) event() {}

// StoppedOf reads the stopped agents of entry's session, on its host.
func (c *Core) StoppedOf(entry Entry) Task {
	return func() Event {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		on := entry.Session.Host
		if on == api.LocalHost {
			on = ""
		}
		stopped, err := c.deps.Daemon.Stopped(ctx, on)
		read := StoppedRead{Entry: entry, Err: err}
		for _, agent := range stopped.Agents {
			if agent.Session != "" && agent.Session == entry.Session.ShortID {
				read.Agents = append(read.Agents, agent)
			}
		}
		return read
	}
}

// ResumeFinished is a resume's result; In is the session it was asked from.
type ResumeFinished struct {
	In     string
	Result api.Spawned
	Err    error
}

func (ResumeFinished) event() {}

// Resume starts the stopped agent at address (g3, or host/g3) again, asked
// from the session called in.
func (c *Core) Resume(address, in string, tuning api.AgentTuning) Task {
	if c.Busy() {
		return nil
	}
	c.operation = operation{kind: operationResuming}
	return func() Event {
		ctx, cancel := context.WithTimeout(context.Background(), api.WorktreeTimeout)
		defer cancel()
		result, err := c.deps.Daemon.Resume(ctx, api.ResumeParams{Agent: address, AgentTuning: tuning})
		return ResumeFinished{In: in, Result: result, Err: err}
	}
}
