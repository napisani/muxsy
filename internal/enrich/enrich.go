// Package enrich defines how data the multiplexer's topology lacks gets onto a
// Session. An Enricher is named for what it adds, looks one Session up on the
// Session's Host, and answers with an Enrichment that writes only the data it
// owns. Lookup runs the Enrichers of one lookup and keeps their answers apart.
//
// This package imports only snapshot and metadata, so any internal package can
// define an Enricher: it may import anything except core, and snapshot must
// never import an Enricher. Go's import cycle check enforces both. Only the
// composition root knows which Enrichers exist.
package enrich

import (
	"context"

	"github.com/napisani/muxsy/internal/metadata"
	"github.com/napisani/muxsy/internal/snapshot"
)

// State is where one Enricher stands for one Session.
type State int

const (
	// Unknown means the Enricher has not looked the Session up.
	Unknown State = iota
	// Absent means it looked and its source has nothing for the Session.
	Absent
	// Present means it found data for the Session.
	Present
	// Stale means the lookup failed and an earlier answer is shown.
	Stale
	// Failed means the lookup failed and there is nothing to show.
	Failed
)

func (s State) String() string {
	return [...]string{"unknown", "absent", "present", "stale", "failed"}[s]
}

// Enrichment is one Enricher's answer about one Session. Apply writes it into
// a row and touches only data that Enricher owns, so the answers of several
// Enrichers merge in any order and one failing leaves the others' data alone.
// Apply is nil when the lookup produced nothing to write.
type Enrichment struct {
	State State
	Apply func(*snapshot.Session)
}

// Input is what an Enricher is given for one Session in one lookup.
type Input struct {
	Session snapshot.Session
	// Host reaches the Session's settings and Git state on its Host.
	Host metadata.SessionHost
	// Force bypasses a fresh cache.
	Force bool
	// Once shares work between the Enrichers of this lookup.
	Once *Once
}

// Enricher adds data to a Session. Names must be unique, because the Core keeps
// one Enrichment per Session and name. The Enrichers of one lookup run one after
// another.
//
// An Enricher's cached answer that is wanted at startup has to arrive through
// the Session Snapshot (as metadata.Hydrate does): the startup multiplexer
// snapshot has a fixed format, and an Enricher must not widen it.
type Enricher interface {
	Name() string
	// Enrich looks the Session up. A non-nil error with a State of Present,
	// Absent or Stale is a warning about the answer, such as a cache that could
	// not be written; with Failed it is the reason there is no answer.
	Enrich(ctx context.Context, in Input) (Enrichment, error)
}

// Result is the outcome of one Enricher for one lookup.
type Result struct {
	Name       string
	Enrichment Enrichment
	Err        error
}

// Once shares work between the Enrichers of one lookup: the first to ask for
// a key computes its answer, and every later asker gets the same one, so two
// Enrichers that need the same slow read, such as a Session's Git state, pay
// for it once. It takes no lock because the Enrichers of a lookup do not run
// concurrently. A nil *Once computes every time.
type Once struct {
	answers map[string]answer
}

type answer struct {
	value any
	err   error
}

// NewOnce returns the Once for one lookup.
func NewOnce() *Once { return &Once{answers: make(map[string]answer)} }

// Shared is the answer to key, which fn computes the first time a lookup's
// Enrichers ask. Each key is computed by one function, so its answer is a T.
func Shared[T any](once *Once, key string, fn func() (T, error)) (T, error) {
	if once == nil {
		return fn()
	}
	if known, ok := once.answers[key]; ok {
		value, _ := known.value.(T)
		return value, known.err
	}
	value, err := fn()
	once.answers[key] = answer{value, err}
	return value, err
}

// Lookup runs every Enricher on session, one after another, sharing their
// slow reads, and applies each answer to the Session it returns; one failing
// leaves the others' answers alone. sessionHost reaches the Session on its
// Host, and force bypasses fresh caches.
func Lookup(ctx context.Context, session snapshot.Session, sessionHost metadata.SessionHost, force bool, enrichers []Enricher) (snapshot.Session, []Result) {
	input := Input{Session: session, Host: sessionHost, Force: force, Once: NewOnce()}
	results := make([]Result, 0, len(enrichers))
	for _, enricher := range enrichers {
		enrichment, err := enricher.Enrich(ctx, input)
		if enrichment.Apply != nil {
			enrichment.Apply(&session)
		}
		results = append(results, Result{Name: enricher.Name(), Enrichment: enrichment, Err: err})
	}
	return session, results
}
