package present

import (
	"fmt"
	"strings"
	"time"

	"github.com/napisani/muxsy/api"
)

func Elapsed(start, end time.Time) string {
	return max(end.Sub(start), 0).Truncate(time.Second).String()
}

func Resources(r api.AgentResources, now time.Time) string {
	var parts []string
	if r.Failure != "" {
		parts = append(parts, "failure "+Line(r.Failure))
	}
	if c := r.Context; c != nil {
		parts = append(parts, fmt.Sprintf("context ~%d/%d left (%s ago)", max(0, c.Window-c.Used), c.Window, Elapsed(c.At, now)))
	}
	if q := r.Request; q != nil {
		label := "last request"
		if u := q.Usage; u != nil {
			label += fmt.Sprintf(" %d in/%d out, cache %d read/%d written", u.Input, u.Output, u.CacheRead, u.CacheWrite)
		}
		if q.DurationMS != nil {
			label += fmt.Sprintf(" %dms", *q.DurationMS)
		}
		parts = append(parts, label+" ("+Elapsed(q.At, now)+" ago)")
	}
	if !r.CompactedAt.IsZero() {
		parts = append(parts, "compacted "+Elapsed(r.CompactedAt, now)+" ago")
	}
	return strings.Join(parts, " · ")
}

// Activity describes observed wall time, including tools and questions.
func Activity(agent api.Agent, now time.Time) string {
	a := agent.Activity
	var parts []string
	if !a.QueuedSince.IsZero() {
		parts = append(parts, "queued "+Elapsed(a.QueuedSince, now))
	}
	if agent.State.Asking() && !agent.Since.IsZero() {
		parts = append(parts, "waiting "+Elapsed(agent.Since, now))
	}
	if !a.TurnStarted.IsZero() && !agent.Restored {
		parts = append(parts, "turn "+Elapsed(a.TurnStarted, now))
	}
	if !a.LastStarted.IsZero() && !a.LastEnded.Before(a.LastStarted) {
		parts = append(parts, "last turn "+Elapsed(a.LastStarted, a.LastEnded))
	}
	if a.LastTool != "" && !a.ToolAt.IsZero() {
		parts = append(parts, "last tool "+Line(a.LastTool)+" "+Elapsed(a.ToolAt, now)+" ago")
	}
	if !a.LastActivity.IsZero() && !a.LastActivity.Equal(a.ToolAt) {
		parts = append(parts, "active "+Elapsed(a.LastActivity, now)+" ago")
	}
	return strings.Join(parts, " · ")
}
