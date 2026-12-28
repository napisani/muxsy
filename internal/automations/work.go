package automations

import (
	"slices"

	"github.com/napisani/muxsy/internal/agents"
)

type Work struct {
	DurationMS int64             `json:"duration_ms"`
	Tokens     *agents.TurnUsage `json:"tokens,omitempty"`
}

// RecordTurns freezes matched observations into the retained history. A published
// view can still be reading a run's calls, so replace rather than edit the slice.
func (e *Engine) RecordTurns(turns map[string]agents.Activity) error {
	if len(turns) == 0 {
		return nil
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	changed := false
	for _, state := range e.saved.States {
		for i := range state.Runs {
			run := &state.Runs[i]
			copied := false
			for j, call := range run.Calls {
				span, ok := turns[call.Send]
				if !ok || call.Work != nil {
					continue
				}
				if !copied {
					run.Calls = slices.Clone(run.Calls)
					copied = true
				}
				run.Calls[j].Work = &Work{DurationMS: span.LastEnded.Sub(span.LastStarted).Milliseconds(), Tokens: span.LastUsage}
				changed = true
			}
		}
	}
	if changed {
		return e.save()
	}
	return nil
}

// AgentWork counts agent time, not wall time: concurrent turns add.
// A missing send or usage sample must never look like a cheaper run.
func (r Run) AgentWork() (Work, bool) {
	var total Work
	var tokens agents.TurnUsage
	seen, complete := false, true
	for _, call := range r.Calls {
		if call.Send == "" {
			continue
		}
		w := call.Work
		if w == nil {
			return Work{}, false
		}
		seen = true
		total.DurationMS += w.DurationMS
		if w.Tokens == nil || w.Tokens.Input+w.Tokens.Output > 1<<53-1-tokens.Input-tokens.Output {
			complete = false
			continue
		}
		tokens.Input += w.Tokens.Input
		tokens.Output += w.Tokens.Output
	}
	if seen && complete {
		total.Tokens = &tokens
	}
	return total, seen
}
