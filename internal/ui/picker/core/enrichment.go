package core

import (
	"context"
	"errors"
	"time"

	"github.com/napisani/muxsy/api"
)

// enrichTimeout matches the daemon's own bound on a lookup.
const enrichTimeout = time.Minute

// Enrich starts metadata.refresh when force is set, else the lazy lookup of
// one Session by every lookup the daemon runs.
func (c *Core) Enrich(session api.Session, force bool) Task {
	return func() Event { return c.enrich(session, force) }
}

func (c *Core) enrich(session api.Session, force bool) EnrichFinished {
	ctx, cancel := context.WithTimeout(context.Background(), enrichTimeout)
	defer cancel()
	finished := EnrichFinished{Ref: session.Ref(), shortID: session.ShortID, Forced: force}
	finished.Result, finished.CallErr = c.deps.Daemon.Enrich(ctx, session, force)
	for _, lookup := range finished.Result.Lookups {
		c.deps.Logger.Info("enrich", "ref", finished.Ref.String(), "lookup", lookup.Name, "state", string(lookup.State), "forced", force, "err", lookup.Error)
	}
	if finished.CallErr != nil {
		c.deps.Logger.Info("enrich", "ref", finished.Ref.String(), "forced", force, "err", finished.CallErr.Error())
	}
	return finished
}

// EnrichFinished reports one Session's lookups; Forced marks metadata.refresh
// over the lazy lookup. CallErr is a daemon that could not be asked.
type EnrichFinished struct {
	Ref     api.SessionRef
	shortID string
	Forced  bool
	Result  api.SessionEnrichResult
	CallErr error
}

// Err joins the call's failure and every lookup's.
func (e EnrichFinished) Err() error {
	errs := []error{e.CallErr}
	for _, lookup := range e.Result.Lookups {
		if lookup.Error != "" {
			errs = append(errs, &LookupError{Lookup: lookup.Name, Reason: lookup.Error})
		}
	}
	return errors.Join(errs...)
}

// LookupError is a lookup that failed, with the reason the daemon gave.
type LookupError struct{ Lookup, Reason string }

func (e *LookupError) Error() string { return e.Lookup + ": " + e.Reason }

func (EnrichFinished) event() {}

// lookup is what the lookups found for one Session this launch.
type lookup struct {
	shortID string
	states  map[string]api.LookupState
	// found are the lookups that have found something this launch.
	found map[string]bool
	// metadata is the Session's Metadata after the last lookup that found
	// something, or nil.
	metadata *api.Metadata
}

// LookupState is where the named lookup stands for ref.
func (c *Core) LookupState(ref api.SessionRef, name string) api.LookupState {
	if found := c.lookups[ref]; found != nil {
		if state, ok := found.states[name]; ok {
			return state
		}
	}
	return api.LookupUnknown
}

// Enriched reports whether ref has been looked up, whatever was found; a
// failed lookup is not retried until a forced refresh.
func (c *Core) Enriched(ref api.SessionRef) bool { return c.lookups[ref] != nil }

// recordLookups stores each lookup's state and writes what they found into
// the Session's row. A lookup that found nothing this time keeps its earlier
// answer, marked stale.
func (c *Core) recordLookups(finished EnrichFinished) bool {
	for i := range c.rows {
		if c.rows[i].Ref() == finished.Ref && c.rows[i].ShortID == finished.shortID {
			c.recordRowLookups(&c.rows[i], finished)
			return true
		}
	}
	return false
}

func (c *Core) recordRowLookups(row *api.Session, finished EnrichFinished) {
	stored := c.lookups[finished.Ref]
	if stored == nil {
		stored = &lookup{shortID: finished.shortID, states: make(map[string]api.LookupState), found: make(map[string]bool)}
		c.lookups[finished.Ref] = stored
	}
	applied := false
	for _, found := range finished.Result.Lookups {
		state := found.State
		switch {
		case state == api.LookupUnknown || state == "":
			state = api.LookupFailed
		case !found.Applied && stored.found[found.Name]:
			state = api.LookupStale
		}
		stored.states[found.Name] = state
		stored.found[found.Name] = stored.found[found.Name] || found.Applied
		applied = applied || found.Applied
	}
	if applied {
		metadata := finished.Result.Metadata
		stored.metadata = &metadata
	}
	c.applyLookups(row)
	c.inboxRows = nil
}

// applyLookups writes what this launch's lookups found for the row's Session
// into it.
func (c *Core) applyLookups(row *api.Session) {
	found := c.lookups[row.Ref()]
	if found == nil {
		return
	}
	if found.shortID != row.ShortID {
		delete(c.lookups, row.Ref())
		return
	}
	if found.metadata != nil {
		row.Metadata = *found.metadata
	}
}
