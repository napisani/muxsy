package restore

import (
	"context"
	"testing"
	"time"
)

var fixedTime = time.Unix(1795000000, 0).UTC()

// memory is Snapshots kept in memory; the database's are tested in store/sqlite.
type memory struct{ current, previous *Saved }

func open(testing.TB) *memory { return &memory{} }

func (m *memory) Save(_ context.Context, saved Saved) error {
	saved.Version = Version
	m.current = &saved
	return nil
}

func (m *memory) Current(context.Context) (Saved, bool, error) {
	if m.current == nil {
		return Saved{}, false, nil
	}
	return *m.current, true, nil
}

func (m *memory) Pin(context.Context) error {
	if m.current != nil {
		m.previous, m.current = m.current, nil
	}
	return nil
}

func (m *memory) Previous(context.Context) (Saved, bool, error) {
	if m.previous == nil {
		return Saved{}, false, nil
	}
	return *m.previous, true, nil
}

func (m *memory) Discard(context.Context) error {
	m.previous = nil
	return nil
}
