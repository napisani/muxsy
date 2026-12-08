package daemon

import (
	"bytes"
	"testing"

	"github.com/napisani/muxsy/internal/mux"
)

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
