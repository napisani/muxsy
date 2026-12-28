package agents

import "time"

const ResourceEvent = "resources"

// ObservationOnly reports facts without evidence that the pane changed.
func (e Event) ObservationOnly() bool {
	return e.Event == SelectionEvent || e.Event == ResourceEvent
}

type Tokens struct {
	Input      int64 `json:"input"`
	Output     int64 `json:"output"`
	CacheRead  int64 `json:"cache_read"`
	CacheWrite int64 `json:"cache_write"`
}

// TurnUsage excludes separately reported cache reads and writes.
type TurnUsage struct {
	Input  int64 `json:"input"`
	Output int64 `json:"output"`
}

type ResourceReport struct {
	TurnUsage  *TurnUsage `json:"turn_usage,omitempty"`
	Compacted  bool       `json:"compacted,omitempty"`
	Window     int64      `json:"window,omitempty"`
	Used       int64      `json:"used,omitempty"`
	Request    bool       `json:"request,omitempty"`
	Usage      Tokens     `json:"usage,omitzero"`
	DurationMS *int64     `json:"duration_ms,omitempty"`
	Failure    string     `json:"failure,omitempty"`
}

type Resources struct {
	CompactedAt time.Time `json:"compacted_at,omitzero"`
	ContextAt   time.Time `json:"context_at,omitzero"`
	Window      int64     `json:"window,omitempty"`
	Used        int64     `json:"used,omitempty"`
	RequestAt   time.Time `json:"request_at,omitzero"`
	Usage       Tokens    `json:"usage,omitzero"`
	Timed       bool      `json:"timed,omitempty"`
	DurationMS  int64     `json:"duration_ms,omitempty"`
	Failure     string    `json:"failure,omitempty"`
}

func (r *Resources) observe(report ResourceReport, changedModel bool, now time.Time) {
	if changedModel || report.Compacted || report.Request {
		r.Window, r.Used, r.ContextAt = 0, 0, time.Time{}
	}
	if report.Compacted {
		r.CompactedAt = now
	}
	if report.Window > 0 && report.Used >= 0 {
		r.Window, r.Used, r.ContextAt = report.Window, report.Used, now
	}
	if !report.Request {
		return
	}
	r.RequestAt, r.Usage = now, Tokens{}
	u := report.Usage
	if u.Input >= 0 && u.Output >= 0 && u.CacheRead >= 0 && u.CacheWrite >= 0 {
		r.Usage = u
	}
	r.Timed, r.DurationMS = false, 0
	if ms := report.DurationMS; ms != nil && *ms >= 0 {
		r.DurationMS, r.Timed = *ms, true
	}
}
