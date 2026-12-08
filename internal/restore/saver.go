package restore

import (
	"bytes"
	"context"
	"encoding/json"
	"sync"
	"time"
)

// Saver keeps the layout a host's multiplexer has now, and pins the last
// run's when the multiplexer restarts.
type Saver struct {
	mu        sync.Mutex
	snapshots Snapshots
	// settle is how long a layout must stand still before it is saved, so
	// the changes a shutdown makes, as it ends every program, are not saved
	// over the layout a restore should bring back.
	settle time.Duration
	// known is whether last was read, and last what is saved as current.
	known bool
	last  *Saved
	// seenAt orders refresh and restore captures before either changes the pin.
	seenAt time.Time
	// pending is a layout seen and not yet saved, first seen at its TakenAt.
	pending *Saved
}

func NewSaver(snapshots Snapshots, settle time.Duration) *Saver {
	return &Saver{snapshots: snapshots, settle: settle}
}

// Keep records now, the layout read from the running multiplexer at its
// TakenAt, or does nothing when there is no multiplexer (an empty BootID). A
// layout of no sessions is never saved, so a restarted server cannot replace
// what a restore would bring back; a layout equal to the last saved is not
// saved again; a new one is saved once seen to stand still for the settle
// time.
func (s *Saver) Keep(ctx context.Context, now Saved) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if now.BootID == "" || now.TakenAt.Before(s.seenAt) {
		return nil
	}
	s.seenAt = now.TakenAt
	if !s.known {
		current, ok, err := s.snapshots.Current(ctx)
		if err != nil {
			return err
		}
		if ok {
			s.last = &current
		}
		s.known = true
	}
	if s.last != nil && s.last.BootID != now.BootID {
		if err := s.snapshots.Pin(ctx); err != nil {
			return err
		}
		s.last, s.pending = nil, nil
	}
	switch {
	case len(now.Sessions) == 0, s.last != nil && sameSessions(s.last.Sessions, now.Sessions):
		s.pending = nil
		return nil
	case s.pending == nil || s.pending.BootID != now.BootID || !sameSessions(s.pending.Sessions, now.Sessions):
		s.pending = &now
		return nil
	case now.TakenAt.Sub(s.pending.TakenAt) < s.settle:
		return nil
	}
	if err := s.snapshots.Save(ctx, now); err != nil {
		return err
	}
	s.last, s.pending = &now, nil
	return nil
}

// sameSessions reports whether two layouts say the same, as the file would.
func sameSessions(a, b []SavedSession) bool {
	first, errFirst := json.Marshal(a)
	second, errSecond := json.Marshal(b)
	return errFirst == nil && errSecond == nil && bytes.Equal(first, second)
}
