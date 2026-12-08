package core

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/ui/present"
)

// restoreTimeout bounds a restore, which may start agents, as the daemon does.
const restoreTimeout = api.LifecycleTimeout

// Restore starts session.restore: the daemon of host, or the picker's own
// when host is empty, rebuilds the sessions its multiplexer lost when it
// restarted.
func (c *Core) Restore(host string) Task {
	return func() Event {
		ctx, cancel := context.WithTimeout(context.Background(), restoreTimeout)
		defer cancel()
		finished := RestoreFinished{Host: host}
		finished.Report, finished.Err = c.deps.Daemon.Restore(ctx, host)
		if finished.Err != nil {
			c.deps.Logger.Info("restore", "host", host, "err", finished.Err.Error())
		}
		return finished
	}
}

// RestoreFinished reports a restore: what the daemon did, or why it could not.
type RestoreFinished struct {
	Host   string
	Report api.RestoreReport
	Err    error
}

func (RestoreFinished) event() {}

// Summary says in a line what the restore did.
func (e RestoreFinished) Summary() string {
	if errors.Is(e.Err, api.ErrNoSnapshot) {
		return "Nothing to restore: no saved layout is pinned"
	}
	if e.Err != nil {
		return "Could not restore: " + present.Printable(e.Err.Error())
	}
	var parts []string
	if len(e.Report.Restored) > 0 {
		parts = append(parts, "restored "+printableNames(e.Report.Restored))
	}
	if len(e.Report.Started) > 0 {
		parts = append(parts, fmt.Sprintf("started %d", len(e.Report.Started)))
	}
	if len(e.Report.Skipped) > 0 {
		parts = append(parts, fmt.Sprintf("skipped %d already live", len(e.Report.Skipped)))
	}
	if len(e.Report.Fallbacks) > 0 {
		parts = append(parts, fmt.Sprintf("%d left as shells", len(e.Report.Fallbacks)))
	}
	for _, failure := range e.Report.Failed {
		parts = append(parts, present.Printable("could not make "+failure.Session+": "+failure.Error))
	}
	if len(e.Report.Warnings) > 0 {
		parts = append(parts, fmt.Sprintf("%d warnings, the first: %s", len(e.Report.Warnings), present.Printable(e.Report.Warnings[0])))
	}
	if len(parts) == 0 {
		return "Nothing to restore"
	}
	return "Layout of " + e.Report.Source.Local().Format(time.DateTime) + ": " + strings.Join(parts, "; ")
}

// Failed reports whether any session could not be made, or the call failed.
func (e RestoreFinished) Failed() bool { return e.Err != nil || len(e.Report.Failed) > 0 }

// Warned reports a restore that finished with warnings, such as a command
// that could not be typed.
func (e RestoreFinished) Warned() bool { return e.Err == nil && len(e.Report.Warnings) > 0 }

// printableNames is names as a line, with what a daemon sent made safe to show.
func printableNames(names []string) string {
	shown := make([]string, len(names))
	for index, name := range names {
		shown[index] = present.Printable(name)
	}
	return strings.Join(shown, ", ")
}
