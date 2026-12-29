package core

import (
	"context"
	"errors"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/ui/present"
)

// enrichTimeout matches the daemon's own bound on a lookup.
const enrichTimeout = time.Minute

type MetadataRefreshed struct {
	Result api.MetadataRefresh
	Err    error
}

func (MetadataRefreshed) event() {}

func (c *Core) RefreshMetadata() Task {
	if c.refreshingMetadata || len(c.rows) == 0 {
		return nil
	}
	c.refreshingMetadata = true
	// Lazy replies from before a forced pass must not overwrite it.
	c.lookupGeneration++
	return func() Event {
		ctx, cancel := context.WithTimeout(context.Background(), api.LifecycleTimeout)
		defer cancel()
		result, err := c.deps.Daemon.RefreshMetadata(ctx)
		return MetadataRefreshed{Result: result, Err: err}
	}
}

// Enrich looks up one session unless a pass already covers it.
func (c *Core) Enrich(session api.Session, force bool) Task {
	if c.refreshingMetadata {
		return nil
	}
	generation := c.lookupGeneration
	return func() Event {
		finished := c.enrich(session, force)
		finished.generation = generation
		return finished
	}
}

func (c *Core) enrich(session api.Session, force bool) EnrichFinished {
	ctx, cancel := context.WithTimeout(context.Background(), enrichTimeout)
	defer cancel()
	finished := EnrichFinished{Ref: session.Ref(), shortID: session.ShortID}
	finished.Result, finished.CallErr = c.deps.Daemon.Enrich(ctx, session, force)
	for _, lookup := range finished.Result.Lookups {
		c.deps.Logger.Info("enrich", "ref", finished.Ref.String(), "lookup", lookup.Name, "state", string(lookup.State), "forced", force, "err", lookup.Error)
	}
	if finished.CallErr != nil {
		c.deps.Logger.Info("enrich", "ref", finished.Ref.String(), "forced", force, "err", finished.CallErr.Error())
	}
	return finished
}

// EnrichFinished reports one session’s lookups. CallErr is a daemon that could not be asked.
type EnrichFinished struct {
	Ref        api.SessionRef
	shortID    string
	generation uint64
	Result     api.SessionEnrichResult
	CallErr    error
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
	// The local answer bridges the lag between the RPC and its snapshot.
	snapshot api.Metadata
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
		stored = &lookup{shortID: finished.shortID, snapshot: row.Metadata, states: make(map[string]api.LookupState), found: make(map[string]bool)}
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
		// Work is no lookup's: the daemon reads it after them, and the list
		// that brings it can arrive before this answer.
		metadata.Work = row.Metadata.Work
		setMetadata(row, metadata)
		stored.metadata = &metadata
	}
	c.inboxRows = nil
}

// An unchanged snapshot can lag our lookup. A changed one may already
// include another client's refresh, including a cleared PR.
func (c *Core) applyLookups(row *api.Session) {
	found := c.lookups[row.Ref()]
	if found == nil {
		return
	}
	if found.shortID != row.ShortID {
		delete(c.lookups, row.Ref())
		return
	}
	if !row.Metadata.Equal(found.snapshot) {
		found.snapshot = row.Metadata
		found.metadata = nil
	} else if found.metadata != nil {
		setMetadata(row, *found.metadata)
	}
}

func setMetadata(row *api.Session, metadata api.Metadata) {
	row.Metadata = metadata
	row.Facets = present.WithFacet(row.Facets, api.FacetRepo, metadata.Project)
}
