// Package review is the Enricher that adds the Review of a Session's line,
// looked up with whichever forge hosts its repository.
package review

import (
	"context"
	"fmt"
	"time"

	"github.com/napisani/muxsy/internal/enrich"
	"github.com/napisani/muxsy/internal/forge"
	"github.com/napisani/muxsy/internal/metadata"
	"github.com/napisani/muxsy/internal/snapshot"
	"github.com/napisani/muxsy/internal/vcs"
)

// Name is the Enricher's name.
const Name = "review"

const defaultTTL = 15 * time.Minute

// Finder finds the Review of a line. forge.Set is one.
type Finder interface {
	OfLine(ctx context.Context, line vcs.State) (forge.Review, error)
}

// Enricher adds Metadata.Review. A lookup is cached in a session setting as
// a metadata.Record, which stays valid for the TTL while the Session's
// checkout follows the same line; the next launch hydrates it at startup.
type Enricher struct {
	forges Finder
	now    func() time.Time
	ttl    time.Duration
}

func New(forges Finder) *Enricher {
	return &Enricher{forges: forges, now: time.Now, ttl: defaultTTL}
}

func (*Enricher) Name() string { return Name }

// Enrich keeps a matching cached answer when the forge is unavailable, as stale.
func (e *Enricher) Enrich(ctx context.Context, in enrich.Input) (enrich.Enrichment, error) {
	id := in.Session.Ref().ID
	cached, cachedOK := metadata.LoadRecord(in.Host, id)
	checkout, ok, err := in.Checkout()
	if err != nil {
		return enrich.Enrichment{State: enrich.Failed}, fmt.Errorf("read the checkout: %w", err)
	}
	if !ok {
		if cachedOK {
			return answer(cached.Review), nil
		}
		return enrich.Enrichment{State: enrich.Absent}, nil
	}
	same := cachedOK && cached.Checkout == checkout
	now := e.now()
	if same && !in.Force && now.Sub(cached.CheckedAt) < e.ttl {
		return answer(cached.Review), nil
	}
	found, err := e.forges.OfLine(ctx, checkout)
	if err != nil {
		warning := fmt.Errorf("look up the review: %w", err)
		if same {
			stale := answer(cached.Review)
			stale.State = enrich.Stale
			return stale, warning
		}
		// The cached record belongs to another line. An Apply that clears the
		// review keeps the Core from restoring the row's earlier answer.
		return enrich.Enrichment{State: enrich.Failed, Apply: Apply(forge.Review{})}, warning
	}
	var warning error
	if err := metadata.SaveRecord(in.Host, id, metadata.NewRecord(checkout, now, found)); err != nil {
		warning = fmt.Errorf("cache the review: %w", err)
	}
	return answer(found), warning
}

func answer(found forge.Review) enrich.Enrichment {
	state := enrich.Absent
	if found.Found() {
		state = enrich.Present
	}
	return enrich.Enrichment{State: state, Apply: Apply(found)}
}

// Apply replaces the row's review with found, including with none. Its text
// can come from another Host's cache, so control characters are removed.
func Apply(found forge.Review) func(*snapshot.Session) {
	found = snapshot.PrintableReview(found)
	return func(row *snapshot.Session) { row.Metadata.Review = found }
}

var _ enrich.Enricher = (*Enricher)(nil)
