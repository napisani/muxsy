package core

import (
	"sync"

	"github.com/napisani/muxsy/api"
)

// Outcome is what a view shows when a Removal finishes: its own result, and
// the failures and warnings of every Removal in the same batch.
type Outcome struct {
	Ref       api.SessionRef
	Current   api.SessionList
	Refreshed bool
	Pending   int
	Failures  []string
	Warnings  []string
}

// batch gathers Removals started while another is pending into one aggregate
// outcome, so a view reports them together.
type batch struct {
	mu       sync.Mutex
	pending  int
	failures []string
	warnings []string
}

// start registers a Removal of target before its work begins and returns
// what runs remove.
func (b *batch) start(target api.Session, remove func() api.Removed) func() Outcome {
	b.mu.Lock()
	if b.pending == 0 {
		b.failures, b.warnings = nil, nil
	}
	b.pending++
	b.mu.Unlock()

	return func() Outcome {
		removed := remove()
		b.mu.Lock()
		defer b.mu.Unlock()
		for _, warning := range removed.Warnings {
			b.warnings = append(b.warnings, target.Name+": "+warning)
		}
		if removed.Failure != "" {
			b.failures = append(b.failures, target.Name+": "+removed.Failure)
		}
		b.pending--
		return Outcome{
			Ref: target.Ref(), Current: removed.Current, Refreshed: removed.Refreshed,
			Pending: b.pending, Failures: append([]string(nil), b.failures...),
			Warnings: append([]string(nil), b.warnings...),
		}
	}
}
