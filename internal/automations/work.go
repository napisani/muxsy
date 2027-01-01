package automations

import (
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/delivery"
)

type Work struct {
	DurationMS int64             `json:"duration_ms"`
	Tokens     *agents.TurnUsage `json:"tokens,omitempty"`
}

type Progress struct {
	Phase        delivery.TurnPhase `json:"phase"`
	Agent        string             `json:"agent,omitempty"`
	Started      time.Time          `json:"started,omitzero"`
	Ended        time.Time          `json:"ended,omitzero"`
	ObservedWait bool               `json:"observed_wait,omitempty"`
}

type Report struct {
	Send    string    `json:"send"`
	State   string    `json:"state"`
	Summary string    `json:"summary"`
	Ref     string    `json:"ref,omitempty"`
	Agent   string    `json:"agent"`
	At      time.Time `json:"at"`
}

func observe(call Call, turn delivery.TurnObservation) Call {
	p := &call.Progress
	p.Phase, p.Agent = turn.Phase, turn.Agent
	if turn.Live() {
		p.Started = turn.Activity.TurnStarted
		p.ObservedWait = p.ObservedWait || turn.Phase != delivery.TurnWorking
	}
	if turn.Phase == delivery.TurnEnded {
		span := turn.Activity
		p.Started, p.Ended = span.LastStarted, span.LastEnded
		call.Work = &Work{DurationMS: span.LastEnded.Sub(span.LastStarted).Milliseconds(), Tokens: span.LastUsage}
	}
	return call
}

func (c Call) workSettled() bool {
	return c.Work != nil || c.Progress.Phase == delivery.TurnDeliveryFailed
}

// Published views share the calls slice. Replace it before changing observations.
func (e *Engine) RecordTurns(turns map[string]delivery.TurnObservation) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	changed := false
	for key, state := range e.saved.States {
		settled := false
		for i := range state.Runs {
			run := &state.Runs[i]
			copied := false
			for j, call := range run.Calls {
				if call.Send == "" || call.workSettled() {
					continue
				}
				turn, ok := turns[call.Send]
				if !ok {
					if call.Progress.Phase == "" {
						continue
					}
					turn = delivery.TurnObservation{Phase: delivery.TurnUnknown, Agent: call.Progress.Agent}
				}
				next := observe(call, turn)
				if next == call {
					continue
				}
				if !copied {
					run.Calls = slices.Clone(run.Calls)
					copied = true
				}
				run.Calls[j] = next
				settled = settled || next.workSettled()
				changed = true
			}
		}
		if settled {
			state.trimHistory()
			e.saved.States[key] = state
		}
	}
	if changed || e.unsavedTurns {
		e.unsavedTurns = true
		return e.save()
	}
	return nil
}

var ErrNotTurn = errors.New("no unambiguous active local automation turn for this caller")

func (e *Engine) RecordReport(turns map[string]delivery.TurnObservation, report Report) (Report, error) {
	if report.State != "done" && report.State != "blocked" || strings.TrimSpace(report.Summary) == "" ||
		len(report.Summary) > 512 || len(report.Ref) > 256 || strings.ContainsAny(report.Summary+report.Ref, "\r\n\x00\x1b") {
		return Report{}, errors.New("report: use done or blocked, a one-line summary (1–512 bytes) and optional reference (up to 256 bytes)")
	}
	var send string
	for id, turn := range turns {
		if turn.Agent == report.Agent && turn.Live() {
			if send != "" {
				return Report{}, ErrNotTurn
			}
			send = id
		}
	}
	if send == "" {
		return Report{}, ErrNotTurn
	}
	report.Send = send
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, state := range e.saved.States {
		for i := range state.Runs {
			r := &state.Runs[i]
			for j, call := range r.Calls {
				if call.Send != send || call.Work != nil {
					continue
				}
				if prev := call.Report; prev != nil {
					if prev.State == report.State && prev.Summary == report.Summary && prev.Ref == report.Ref {
						return *prev, nil
					}
					if prev.State != "blocked" || report.State != "done" {
						return Report{}, errors.New("report conflicts with the existing report for this turn")
					}
				}
				before := r.Calls
				r.Calls = slices.Clone(before)
				call.Report = &report
				r.Calls[j] = observe(call, turns[send])
				if err := e.save(); err != nil {
					r.Calls = before
					return Report{}, err
				}
				return report, nil
			}
		}
	}
	return Report{}, ErrNotTurn
}

// AgentWork counts agent time, not wall time: concurrent turns add.
// A missing send or usage sample must never look like a cheaper run.
func (r Run) AgentWork() (Work, bool) {
	if r.Ended.IsZero() {
		return Work{}, false
	}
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
