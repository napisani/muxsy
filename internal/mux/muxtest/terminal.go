package muxtest

import (
	"context"
	"fmt"
	"slices"
	"sync"

	"github.com/napisani/muxsy/internal/mux"
)

var _ mux.Terminals = (*Backend)(nil)

// TerminalSize is the size every stream of this Backend reports.
var TerminalSize = mux.Size{Width: 80, Height: 24}

// Terminal is an open stream of a pane, which a test drives: Print stands in
// for the pane's program, and Typed holds what was typed into it.
type Terminal struct {
	pane mux.PaneID
	out  func(mux.TerminalOutput)
	done chan struct{}

	mu     sync.Mutex
	typed  []byte
	fitted mux.Size
	ended  bool
	screen func() string
	err    error
}

// OpenTerminal streams a pane that Sessions lists: its size and Screens
// entry first, then what Print sends. Closing the pane ends the stream.
func (b *Backend) OpenTerminal(ctx context.Context, _ mux.SessionID, pane mux.PaneID, out func(mux.TerminalOutput)) (mux.Terminal, error) {
	b.mu.Lock()
	if err := b.record("terminal " + string(pane)); err != nil {
		b.mu.Unlock()
		return nil, err
	}
	if !b.hasPane(pane) {
		b.mu.Unlock()
		return nil, fmt.Errorf("pane %s: no such pane", pane)
	}
	stream := &Terminal{pane: pane, out: out, done: make(chan struct{}), screen: func() string {
		b.mu.Lock()
		defer b.mu.Unlock()
		return b.Screens[pane]
	}}
	b.terminals = append(b.terminals, stream)
	b.mu.Unlock()
	if err := stream.Redraw(ctx); err != nil {
		return nil, err
	}
	go func() {
		select {
		case <-ctx.Done():
			stream.end(nil)
		case <-stream.done:
		}
	}()
	return stream, nil
}

func (b *Backend) hasPane(pane mux.PaneID) bool {
	for _, session := range b.Sessions {
		for _, window := range session.Windows {
			if slices.ContainsFunc(window.Panes, func(found mux.Pane) bool { return found.ID == pane }) {
				return true
			}
		}
	}
	return false
}

// Terminals are the streams of pane still open, oldest first.
func (b *Backend) Terminals(pane mux.PaneID) []*Terminal {
	b.mu.Lock()
	defer b.mu.Unlock()
	var open []*Terminal
	for _, stream := range b.terminals {
		if stream.pane == pane && !stream.Ended() {
			open = append(open, stream)
		}
	}
	return open
}

// Print sends data to every open stream of pane, as its program would.
func (b *Backend) Print(pane mux.PaneID, data string) {
	for _, stream := range b.Terminals(pane) {
		stream.out(mux.TerminalOutput{Data: []byte(data)})
	}
}

// endTerminals ends the streams of pane, which closed. The lock is held.
func (b *Backend) endTerminals(pane mux.PaneID) {
	for _, stream := range b.terminals {
		if stream.pane == pane {
			stream.end(nil)
		}
	}
	b.terminals = slices.DeleteFunc(b.terminals, func(stream *Terminal) bool { return stream.pane == pane })
}

// Input records data, and echoes it to the stream as a pane's terminal does,
// whose screen then holds it too.
func (t *Terminal) Input(_ context.Context, data []byte) error {
	t.mu.Lock()
	if t.ended {
		t.mu.Unlock()
		return fmt.Errorf("pane %s: the stream has ended", t.pane)
	}
	t.typed = append(t.typed, data...)
	t.mu.Unlock()
	t.out(mux.TerminalOutput{Data: data})
	return nil
}

// Fit records the size, the zero Size when it was given back.
func (t *Terminal) Fit(_ context.Context, size mux.Size) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.fitted = size
	return nil
}

// Fitted is the size the stream last asked for.
func (t *Terminal) Fitted() mux.Size {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.fitted
}

// Typed is everything typed into the stream.
func (t *Terminal) Typed() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.typed)
}

func (t *Terminal) Redraw(context.Context) error {
	size := TerminalSize
	t.out(mux.TerminalOutput{Size: &size, Screen: []byte(mux.ScreenReset + t.screen() + t.Typed())})
	return nil
}

// Fail ends the stream with err, as a broken connection would.
func (t *Terminal) Fail(err error) { t.end(err) }

func (t *Terminal) end(err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.ended {
		return
	}
	t.ended, t.err = true, err
	close(t.done)
}

// Ended reports whether the stream has ended.
func (t *Terminal) Ended() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.ended
}

func (t *Terminal) Done() <-chan struct{} { return t.done }

func (t *Terminal) Err() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.err
}
