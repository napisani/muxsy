package daemon

import (
	"context"
	"crypto/rand"
	"errors"
	"slices"
	"sync"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/comparison"
	"github.com/napisani/muxsy/internal/mux"
)

type reviewScope struct {
	instance             mux.InstanceID
	session, short, pane string
}

type openReview struct {
	scope  reviewScope
	review comparison.Review
	info   api.Review
}

// Handles are local to one daemon lifetime. Retain only the endpoints,
// never the patches or file contents, for the most recently used reviews.
type reviewCache struct {
	mu     sync.Mutex
	recent []openReview
}

const maxReviews = 256

func (c *reviewCache) add(entry openReview) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.recent) == maxReviews {
		c.recent = slices.Delete(c.recent, 0, 1)
	}
	c.recent = append(c.recent, entry)
}

func (c *reviewCache) lookup(scope reviewScope, handle string) (openReview, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i, entry := range c.recent {
		if entry.info.Handle == handle && entry.scope == scope {
			copy(c.recent[i:], c.recent[i+1:])
			c.recent[len(c.recent)-1] = entry
			return entry, true
		}
	}
	return openReview{}, false
}

func (s *Server) openComparison(ctx context.Context, dir, selection string) (comparison.Review, error) {
	switch selection {
	case "", api.CompareWorktree:
		return comparison.OpenWorktree(ctx, s.deps.Reviews, dir)
	case api.ComparePublished, api.CompareEverything:
		return comparison.OpenPublished(ctx, s.deps.Reviews, s.deps.Publisher, dir, selection == api.CompareEverything)
	default:
		return comparison.Review{}, invalidParams(errors.New("unsupported comparison"))
	}
}

func (s *Server) resolveReview(ctx context.Context, scope reviewScope, dir string, p api.SessionChangesParams) (openReview, error) {
	if p.Handle != "" {
		if p.Comparison != "" {
			return openReview{}, invalidParams(errors.New("supply a comparison or a handle, not both"))
		}
		entry, ok := s.reviews.lookup(scope, p.Handle)
		if !ok {
			return openReview{}, invalidParams(errors.New("this review is unavailable. Refresh to open a new comparison"))
		}
		root, err := s.deps.Reviews.Root(ctx, dir)
		if err != nil {
			return openReview{}, err
		}
		if root != entry.review.Root() {
			return openReview{}, invalidParams(errors.New("the pane changed checkouts. Refresh to review the current checkout"))
		}
		return entry, nil
	}
	review, err := s.openComparison(ctx, dir, p.Comparison)
	if err != nil {
		return openReview{}, err
	}
	entry := openReview{scope: scope, review: review}
	if p.Comparison != "" {
		entry.info = wireReview(review, string(s.deps.Self), p.Comparison, rand.Text())
	}
	return entry, nil
}
