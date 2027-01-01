package snapshot

import (
	"sync"
	"time"

	"github.com/napisani/muxsy/internal/mux"
)

// Reader reads this host's Sessions. *Loader is one.
type Reader interface{ Load() (Snapshot, error) }

// Watcher reads this host over time and decides what has left it. A
// multiplexer that is busy can leave a pane out of one answer, so nothing has
// left until a second read, made at once, lacks it too.
type Watcher struct {
	source Reader
	now    func() time.Time

	mu sync.Mutex
	// panes is the session each pane was in at the last look.
	panes map[mux.PaneID]Session
}

// NewWatcher watches source, by the clock now.
func NewWatcher(source Reader, now func() time.Time) *Watcher {
	return &Watcher{source: source, now: now}
}

// Look reads the host.
func (w *Watcher) Look() (*Sighting, error) {
	began := w.now()
	current, err := w.source.Load()
	if err != nil {
		return nil, err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	sighting := &Sighting{source: w.source, began: began, before: w.panes}
	sighting.see(current)
	w.panes = sighting.panes
	return sighting, nil
}

// Sighting is one look at the host.
type Sighting struct {
	source Reader
	began  time.Time
	before map[mux.PaneID]Session

	mu        sync.Mutex
	confirmed bool
	unsure    bool
	current   Snapshot
	sessions  map[string]bool
	// panes and dead are what any read of this look showed.
	panes map[mux.PaneID]Session
	dead  map[mux.PaneID]bool
}

func (s *Sighting) see(current Snapshot) {
	s.current = current
	if s.sessions == nil {
		s.sessions, s.panes, s.dead = map[string]bool{}, map[mux.PaneID]Session{}, map[mux.PaneID]bool{}
	}
	for _, session := range current.All {
		s.sessions[session.ShortID] = true
		for _, window := range session.Windows {
			for _, pane := range window.Panes {
				id := mux.PaneID(pane.ID)
				s.panes[id] = session
				if pane.Dead {
					s.dead[id] = true
				}
			}
		}
	}
}

// Snapshot is the latest read of this look.
func (s *Sighting) Snapshot() Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.current
}

// SessionLeft reports whether the session with a short id is gone. known is
// since when the caller has known of it: one newer than this look is not
// judged by it.
func (s *Sighting) SessionLeft(short string, known time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.leftLocked(known, func() bool { return s.sessions[short] })
}

// Pane is what this look says of a pane the caller has known of since known.
func (s *Sighting) Pane(pane mux.PaneID, known time.Time) mux.Presence {
	s.mu.Lock()
	defer s.mu.Unlock()
	seen := func() bool { _, ok := s.panes[pane]; return ok }
	switch {
	case s.leftLocked(known, seen):
		return mux.PaneLeft
	case !seen(), s.dead[pane] && known.After(s.began):
		return mux.PaneUnsure
	case s.dead[pane]:
		return mux.PaneDead
	}
	return mux.PaneOpen
}

// SessionOf is the session pane is in, or was in at the look before this one.
func (s *Sighting) SessionOf(pane mux.PaneID) (Session, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	session, ok := s.panes[pane]
	if !ok {
		session, ok = s.before[pane]
	}
	return session, ok
}

// leftLocked reads the host again before it answers that something is gone.
func (s *Sighting) leftLocked(known time.Time, seen func() bool) bool {
	if seen() || known.After(s.began) {
		return false
	}
	if !s.confirmed {
		s.confirmed = true
		again, err := s.source.Load()
		if err != nil {
			s.unsure = true
			return false
		}
		s.see(again)
	}
	return !s.unsure && !seen()
}
