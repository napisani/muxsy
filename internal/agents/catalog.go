package agents

import (
	"context"
	"sync"
	"time"

	"github.com/napisani/muxsy/internal/command"
)

// ModelCatalogTTL is how long a kind's models are kept before the next need of
// them lists them again; models change with an agent's upgrades, not often.
const ModelCatalogTTL = 6 * time.Hour

// listTimeout bounds one listing: an agent that hangs on the network
// fails it, rather than holding up everyone who needs its models.
const listTimeout = 20 * time.Second

// ModelCatalog keeps each agent's models, listed the first time they are needed
// and again the first time after they are ModelCatalogTTL old.
type ModelCatalog struct {
	run command.Runner
	now func() time.Time

	// mu guards kinds and what each listing holds; a listing's own turn
	// lets one program run for it at a time without holding up the rest.
	mu    sync.Mutex
	kinds map[Kind]*listing
}

type listing struct {
	// turn is held while the kind's program runs; a waiter gives up with
	// its context.
	turn   chan struct{}
	models []Model
	at     time.Time
}

func NewModelCatalog(run command.Runner, now func() time.Time) *ModelCatalog {
	return &ModelCatalog{run: run, now: now, kinds: make(map[Kind]*listing)}
}

func (c *ModelCatalog) listing(kind Kind) *listing {
	c.mu.Lock()
	defer c.mu.Unlock()
	found, ok := c.kinds[kind]
	if !ok {
		found = &listing{turn: make(chan struct{}, 1)}
		c.kinds[kind] = found
	}
	return found
}

// kept is what held holds, if it is still fresh.
func (c *ModelCatalog) kept(held *listing) ([]Model, time.Time, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if held.at.IsZero() || c.now().Sub(held.at) >= ModelCatalogTTL {
		return nil, time.Time{}, false
	}
	return held.models, held.at, true
}

// Models are kind's models, and when they were listed: the kept ones while
// fresh, else listed now by lister through command. A failed listing keeps
// nothing new, so the next need tries again.
func (c *ModelCatalog) Models(ctx context.Context, kind Kind, lister ModelLister, command []string) ([]Model, time.Time, error) {
	held := c.listing(kind)
	if models, at, fresh := c.kept(held); fresh {
		return models, at, nil
	}
	select {
	case held.turn <- struct{}{}:
		defer func() { <-held.turn }()
	case <-ctx.Done():
		return nil, time.Time{}, ctx.Err()
	}
	// Another caller may have listed them while this one waited.
	if models, at, fresh := c.kept(held); fresh {
		return models, at, nil
	}
	listCtx, cancel := context.WithTimeout(ctx, listTimeout)
	defer cancel()
	models, err := lister.Models(listCtx, c.run, command)
	if err != nil {
		return nil, time.Time{}, err
	}
	at := c.now()
	c.mu.Lock()
	held.models, held.at = models, at
	c.mu.Unlock()
	return models, at, nil
}

// Kept are kind's models while fresh, nil otherwise. It never waits on a
// program, so a spawn need not; a stale list judges nothing, leaving the
// agent to.
func (c *ModelCatalog) Kept(kind Kind) []Model {
	models, _, _ := c.kept(c.listing(kind))
	return models
}
