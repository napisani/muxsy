package tmux

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/napisani/muxsy/internal/mux"
)

func TestADelayedReleaseCannotUndoAnotherConnectionsFit(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux is not installed")
	}
	socket := fmt.Sprintf("muxsy-fit-order-%d", os.Getpid())
	scratchServer(t, socket)
	runner := socketRunner{socket: socket}
	b := New(runner)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	session, _, err := b.CreateSession(ctx, mux.SessionSpec{Name: "shell", Width: 70, Height: 15, Command: []string{"sleep", "60"}})
	if err != nil {
		t.Fatal(err)
	}
	snap, err := b.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	pane := snap.Sessions[0].Windows[0].Panes[0].ID
	open := func() *terminal {
		stream, err := b.OpenTerminal(ctx, session, pane, func(mux.TerminalOutput) {})
		if err != nil {
			t.Fatal(err)
		}
		term, ok := stream.(*terminal)
		if !ok {
			t.Fatal("not a control stream")
		}
		return term
	}
	first, second := open(), open()
	fit := func(stream *terminal, width int) {
		if err := stream.Fit(ctx, mux.Size{Width: width, Height: 12}); err != nil {
			t.Fatal(err)
		}
		for {
			out, err := runner.Run(ctx, "tmux", "display-message", "-p", "-t", string(session), "#{window_width}")
			if err != nil {
				t.Fatal(err)
			}
			if strings.TrimSpace(string(out)) == fmt.Sprint(width) {
				return
			}
			time.Sleep(time.Millisecond)
		}
	}
	fit(first, 51)
	if err := first.send("wait-for release-first", ignore); err != nil {
		t.Fatal(err)
	}
	if err := first.Fit(ctx, mux.Size{}); err != nil {
		t.Fatal(err)
	}
	fit(second, 47)
	if _, err := runner.Run(ctx, "tmux", "wait-for", "-S", "release-first"); err != nil {
		t.Fatal(err)
	}
	settled(t, first)
	if got := windowSize(t, runner, session); got != "manual" {
		t.Fatalf("after the old connection drained, second fit has window-size %q", got)
	}
}
