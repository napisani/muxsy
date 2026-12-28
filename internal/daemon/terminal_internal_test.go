package daemon

import (
	"bytes"
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/napisani/muxsy/internal/host"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/mux/muxtest"
	"github.com/napisani/muxsy/internal/snapshot"
)

type stalledTerminal struct{ *muxtest.Backend }

func (stalledTerminal) OpenTerminal(ctx context.Context, _ mux.PaneID, _ func(mux.TerminalOutput)) (mux.Terminal, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

type openingConn struct{ messageConn }

func (openingConn) SetReadLimit(int64) {}

func TestStalledAttachmentReleasesTheTerminalSlot(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		backend := stalledTerminal{muxtest.New()}
		backend.Supports.Terminals = true
		row := snapshot.Session{Host: host.Local, Windows: []snapshot.Window{{Panes: []snapshot.Pane{{ID: "%1"}}}}}
		s := &Server{deps: Deps{Backend: backend, Snapshots: fakeSnapshots{All: []snapshot.Session{row}}}}
		start := time.Now()
		s.serveTerminal(t.Context(), openingConn{}, "browser", "%1")
		if elapsed := time.Since(start); elapsed != terminalAttachTimeout {
			t.Fatalf("attachment lasted %v", elapsed)
		}
		if n := s.terminals.open["browser"]; n != 0 {
			t.Fatalf("still holding %d terminal slots", n)
		}
	})
}

func TestAScreenOverTheLimitIsKeptAndOnlyOutputBehindItIsDropped(t *testing.T) {
	queue := newTerminalQueue()
	size := mux.Size{Width: 200, Height: 60}
	queue.add(mux.TerminalOutput{Size: &size, Screen: bytes.Repeat([]byte("x"), 2*terminalBacklog)})
	if batch := queue.take(); len(batch.outputs) != 1 || batch.redraw {
		t.Fatalf("an oversized screen was dropped: %d outputs, redraw=%v", len(batch.outputs), batch.redraw)
	}

	queue.add(mux.TerminalOutput{Size: &size, Screen: []byte("screen")})
	queue.add(mux.TerminalOutput{Data: bytes.Repeat([]byte("y"), terminalBacklog+1)})
	queue.add(mux.TerminalOutput{Data: []byte("dropped while behind")})
	batch := queue.take()
	if len(batch.outputs) != 1 || string(batch.outputs[0].Screen) != "screen" || !batch.redraw {
		t.Fatalf("after an overflow: %d outputs, redraw=%v", len(batch.outputs), batch.redraw)
	}
	if again := queue.take(); again.redraw {
		t.Fatal("the redraw was asked for twice")
	}
	queue.add(mux.TerminalOutput{Size: &size, Screen: []byte("redrawn")})
	queue.add(mux.TerminalOutput{Data: []byte("live again")})
	if batch := queue.take(); len(batch.outputs) != 2 || batch.redraw {
		t.Fatalf("after the redraw: %d outputs, redraw=%v", len(batch.outputs), batch.redraw)
	}
}
