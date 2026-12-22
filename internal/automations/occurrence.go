package automations

import (
	"context"
	"time"
)

// Actor is what a host does for its automations' runs.
type Actor interface {
	// Pending reports whether any of sends is still on its way to its agent.
	Pending(sends []string) bool
	// Act runs the automation's program, or the prompt that is shorthand for
	// one, within ctx. record keeps each send it queues on the run as it
	// queues it, so the next occurrence waits behind it even if this run
	// never finishes.
	Act(ctx context.Context, automation Automation, run Run, record func(send string) error) (Outcome, string, []Call)
}

// Ending is how a run that acted ended: its record and the pause it caused.
// Stopped is a run its context cut off, left unfinished for the next start
// to record as interrupted. Err is a failure to save the ending.
type Ending struct {
	Run     Run
	Pause   Pause
	Stopped bool
	Err     error
}

// Carry acts on a run Begin let act, within the automation's timeout, and
// records how it ended.
type Carry func(ctx context.Context) Ending

// Begin passes an occurrence through the policy and records its run before
// anything acts. A run that acts comes with its Carry, which the caller runs
// at once or in the background. Whether the previous run's sends still wait
// is asked of actor outside the Engine's lock; the answer counts only if
// those sends did not change meanwhile.
func (e *Engine) Begin(occurrence Occurrence, actor Actor, now func() time.Time) (Run, Carry, error) {
	checked := e.sends(occurrence.Automation)
	pending := actor.Pending(checked)
	automation, run, err := e.begin(occurrence, checked, pending, now())
	if err != nil || !run.Acted {
		return run, nil, err
	}
	return run, func(ctx context.Context) Ending {
		acting, cancel := context.WithTimeout(ctx, automation.Timeout)
		record := func(send string) error { return e.sent(automation.Name, run.ID, send) }
		outcome, reason, calls := actor.Act(acting, automation, run, record)
		cancel()
		if ctx.Err() != nil {
			return Ending{Run: run, Stopped: true}
		}
		ended := now()
		paused, err := e.finish(automation.Name, run.ID, outcome, reason, calls, ended)
		run.Ended, run.Outcome, run.Reason, run.Calls = ended, outcome, reason, calls
		return Ending{Run: run, Pause: paused, Err: err}
	}, nil
}
