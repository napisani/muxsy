package daemon

import (
	"sync"

	"github.com/napisani/muxsy/internal/mux"
)

type paneLock struct {
	mu   sync.Mutex
	uses int
}

type paneLocks struct {
	mu    sync.Mutex
	panes map[mux.PaneID]*paneLock
}

func (l *paneLocks) lock(pane mux.PaneID) func() {
	l.mu.Lock()
	if l.panes == nil {
		l.panes = make(map[mux.PaneID]*paneLock)
	}
	entry := l.panes[pane]
	if entry == nil {
		entry = &paneLock{}
		l.panes[pane] = entry
	}
	entry.uses++
	l.mu.Unlock()
	entry.mu.Lock()
	return func() {
		entry.mu.Unlock()
		l.mu.Lock()
		defer l.mu.Unlock()
		entry.uses--
		if entry.uses == 0 {
			delete(l.panes, pane)
		}
	}
}
