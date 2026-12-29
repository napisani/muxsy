package daemon

import (
	"context"
	"sync"
	"time"

	"github.com/napisani/muxsy/internal/enrich"
	"github.com/napisani/muxsy/internal/metadata"
)

const (
	// workFresh is how long a session's work is not read again for someone
	// looking at it: moving through a list asks about each row.
	workFresh = 10 * time.Second
	// readLimit bounds one session's reading or lookup.
	readLimit = time.Minute
)

// sessionQueue holds sessions to look at, each once. One is looked at a time,
// since reading the edits of a large repository keeps a disk busy for a second.
type sessionQueue struct {
	mu      sync.Mutex
	order   []string
	settled map[string]bool
	wake    chan struct{}
}

func newSessionQueue() *sessionQueue {
	return &sessionQueue{settled: make(map[string]bool), wake: make(chan struct{}, 1)}
}

// ask queues the session with short id. settled is for an agent's turn having
// ended there, which may have changed or published anything.
func (q *sessionQueue) ask(short string, settled bool) {
	q.mu.Lock()
	if _, waiting := q.settled[short]; !waiting {
		q.order = append(q.order, short)
	}
	q.settled[short] = q.settled[short] || settled
	q.mu.Unlock()
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

func (q *sessionQueue) next() (short string, settled, ok bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.order) == 0 {
		return "", false, false
	}
	short, q.order = q.order[0], q.order[1:]
	settled = q.settled[short]
	delete(q.settled, short)
	return short, settled, true
}

// run gives look each session asked about until ctx ends.
func (q *sessionQueue) run(ctx context.Context, look func(ctx context.Context, short string, settled bool)) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-q.wake:
		}
		for ctx.Err() == nil {
			short, settled, ok := q.next()
			if !ok {
				break
			}
			limited, cancel := context.WithTimeout(ctx, readLimit)
			look(limited, short, settled)
			cancel()
		}
	}
}

// turnEnded reads the session's work again and, apart from that, looks its
// review up: a forge can be slow, and the work is known without it.
func (s *Server) turnEnded(short string) {
	s.work.ask(short, true)
	if s.deps.Enrichers != nil {
		s.lookups.ask(short, true)
	}
}

// lookUpAfterTurn looks a session's review up again, since a turn may have
// opened one or answered it. It may join another base than the work was
// compared with.
func (s *Server) lookUpAfterTurn(ctx context.Context, short string, _ bool) {
	session, err := s.own(short, "")
	if err != nil {
		return
	}
	_, results := enrich.Lookup(ctx, session, ownSession{server: s, session: session}, true, s.deps.Enrichers)
	for _, result := range results {
		if result.Err != nil {
			s.deps.Logger.Debug("work.lookup", "session", short, "lookup", result.Name, "err", result.Err.Error())
		}
	}
	s.work.ask(short, false)
}

// workRead is what a session's work was last compared with, and when.
type workRead struct {
	at              time.Time
	base, published string
}

// workReader reads one session after another, remembering what it last read.
// A failed reading leaves the work known before it.
func (s *Server) workReader() func(ctx context.Context, short string, settled bool) {
	read := make(map[string]workRead)
	return func(ctx context.Context, short string, settled bool) {
		latest, err := s.readSessionWork(ctx, short, read[short], settled)
		if err != nil {
			s.deps.Logger.Debug("work.unread", "session", short, "err", err.Error())
			delete(read, short)
			return
		}
		read[short] = latest
	}
}

func (s *Server) readSessionWork(ctx context.Context, short string, last workRead, settled bool) (workRead, error) {
	session, err := s.own(short, "")
	if err != nil {
		return last, err
	}
	review := session.Metadata.Review
	now := workRead{at: time.Now(), base: review.Base, published: review.Head}
	if !settled && now.base == last.base && now.published == last.published && now.at.Sub(last.at) < workFresh {
		return last, nil
	}
	work, err := s.deps.Standing(ctx, session.ID, now.base, now.published)
	if err != nil {
		return last, err
	}
	if work == session.Metadata.Work {
		return now, nil
	}
	encoded, err := metadata.EncodeWork(work)
	if err != nil {
		return last, err
	}
	if err := s.deps.Sessions.Cache(ctx, short, metadata.WorkKey, encoded); err != nil {
		return last, err
	}
	s.Refresh()
	return now, nil
}
