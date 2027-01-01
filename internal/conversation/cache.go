package conversation

import (
	"sync"
	"time"

	"github.com/napisani/muxsy/internal/agents"
)

// pagesKept bounds the cache; past it, every entry goes.
const pagesKept = 16

// cache keeps the pages last read, so that polling an open conversation
// reads its record only once it changed, and several clients share one reading.
// The zero value is ready to use.
type cache struct {
	mu    sync.Mutex
	pages map[pageKey]*heldPage
}

type pageKey struct {
	record, before string
	limit          int
}

// version tells a record from the same one later. One that is no file
// has no size, and only its agent's turns.
type version struct {
	size            int64
	modified        time.Time
	starts, settles uint64
}

func (v version) sameTurn(other version) bool {
	return v.starts == other.starts && v.settles == other.settles
}

// heldPage is one page, locked while it is read.
type heldPage struct {
	mu      sync.Mutex
	version version
	read    time.Time
	took    time.Duration
	page    page
}

func (c *cache) page(key pageKey, now version, clock func() time.Time, read func() ([]agents.Turn, error)) (page, error) {
	held := c.hold(key)
	held.mu.Lock()
	defer held.mu.Unlock()
	began := clock()
	unchanged := now.size > 0 && held.version == now
	// Reading a turn full of pictures, or asking a program, takes long, and
	// would come around again at every poll.
	recent := held.version.sameTurn(now) && began.Sub(held.read) < 10*held.took
	if !held.read.IsZero() && (unchanged || recent) {
		return held.page, nil
	}
	turns, err := read()
	if err != nil {
		return page{}, err
	}
	held.version, held.read, held.page = now, clock(), keep(turns)
	held.took = held.read.Sub(began)
	return held.page, nil
}

func (c *cache) hold(key pageKey) *heldPage {
	c.mu.Lock()
	defer c.mu.Unlock()
	held, ok := c.pages[key]
	if !ok {
		if c.pages == nil || len(c.pages) >= pagesKept {
			c.pages = make(map[pageKey]*heldPage)
		}
		held = &heldPage{}
		c.pages[key] = held
	}
	return held
}
