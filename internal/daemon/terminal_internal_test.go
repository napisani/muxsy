package daemon

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/coder/websocket"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/audit"
	"github.com/napisani/muxsy/internal/host"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/mux/muxtest"
	"github.com/napisani/muxsy/internal/snapshot"
)

type stalledTerminal struct{ *muxtest.Backend }

func (stalledTerminal) OpenTerminal(ctx context.Context, _ mux.SessionID, _ mux.PaneID, _ func(mux.TerminalOutput)) (mux.Terminal, error) {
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
		s := &Server{hub: newHub(), deps: Deps{Backend: backend, Snapshots: fakeSnapshots{All: []snapshot.Session{row}}}}
		start := time.Now()
		s.openTerminal(t.Context(), openingConn{}, "browser", api.NetworkOpen{Pane: "%1"})
		if elapsed := time.Since(start); elapsed != terminalAttachTimeout {
			t.Fatalf("attachment lasted %v", elapsed)
		}
		if n := s.terminals.open["browser"]; n != 0 {
			t.Fatalf("still holding %d terminal slots", n)
		}
	})
}

// streamConn is a client's end of a stream: Read yields what arrives, and the
// messages written to it are kept, or refused with refuse.
type streamConn struct {
	arrives chan string
	refuse  error

	mu   sync.Mutex
	sent []string
}

func (*streamConn) SetReadLimit(int64)                       {}
func (*streamConn) Close(websocket.StatusCode, string) error { return nil }

func (c *streamConn) Read(ctx context.Context) (websocket.MessageType, []byte, error) {
	select {
	case message := <-c.arrives:
		return websocket.MessageText, []byte(message), nil
	case <-ctx.Done():
		return 0, nil, ctx.Err()
	}
}

func (c *streamConn) Write(_ context.Context, _ websocket.MessageType, data []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.refuse != nil {
		return c.refuse
	}
	c.sent = append(c.sent, string(data))
	return nil
}

func (c *streamConn) count(text string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(slices.DeleteFunc(slices.Clone(c.sent), func(sent string) bool { return !strings.Contains(sent, text) }))
}

// streamingServer serves pane %$1 of one session.
func streamingServer() *Server {
	backend := muxtest.New(muxtest.Session("$1", "alpha"))
	backend.Supports.Terminals = true
	row := snapshot.Session{Host: host.Local, Windows: []snapshot.Window{{Panes: []snapshot.Pane{{ID: "%$1"}}}}}
	return &Server{hub: newHub(), deps: Deps{Backend: backend, Snapshots: fakeSnapshots{All: []snapshot.Session{row}}, Logger: slog.New(slog.DiscardHandler)}}
}

// A client retries a stream that breaks, but not one whose pane closed.
func TestACanceledTerminalDoesNotSayItsPaneClosed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		conn := &streamConn{}
		done := make(chan struct{})
		go func() {
			defer close(done)
			streamingServer().openTerminal(ctx, conn, "browser", api.NetworkOpen{Pane: "%$1"})
		}()
		synctest.Wait()
		cancel()
		<-done
		if conn.count(api.TerminalSize) != 1 || conn.count(`"end"`) != 0 {
			t.Fatalf("sent %q", conn.sent)
		}
	})
}

// ssh on this host may not notice for hours that a linked host is gone.
func TestAPeersTerminalEndsOnceThePeerGoesSilent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for _, client := range []struct {
			kind   api.PairingKind
			alive  time.Duration
			lasted time.Duration
		}{
			{api.PairPeer, 0, peerSilence},
			{api.PairPeer, 10 * time.Minute, 10*time.Minute + peerSilence},
		} {
			ctx := context.WithValue(t.Context(), pairingKindKey{}, client.kind)
			conn := &streamConn{arrives: make(chan string)}
			start, lasted := time.Now(), make(chan time.Duration)
			go func() {
				streamingServer().openTerminal(ctx, conn, "peer", api.NetworkOpen{Pane: "%$1"})
				lasted <- time.Since(start)
			}()
			for elapsed := aliveInterval; elapsed <= client.alive; elapsed += aliveInterval {
				time.Sleep(aliveInterval)
				conn.arrives <- `{"type":"alive"}`
			}
			if got := <-lasted; got != client.lasted {
				t.Errorf("alive for %v: the stream lasted %v, want %v", client.alive, got, client.lasted)
			}
		}

		ctx, cancel := context.WithCancel(context.WithValue(t.Context(), pairingKindKey{}, api.PairBrowser))
		start := time.Now()
		time.AfterFunc(time.Hour, cancel)
		streamingServer().openTerminal(ctx, &streamConn{}, "browser", api.NetworkOpen{Pane: "%$1"})
		if got := time.Since(start); got != time.Hour {
			t.Errorf("a browser that only reads was let go after %v", got)
		}
	})
}

func TestARelayedTerminalTellsItsOwnerItIsAlive(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		remote := &streamConn{}
		time.AfterFunc(10*aliveInterval+time.Second, cancel)
		streamingServer().joinTerminal(ctx, &streamConn{}, remote, "beta/%1")
		if got := remote.count(`"alive"`); got != 10 {
			t.Fatalf("sent %d in ten intervals", got)
		}
	})
}

type auditLog struct {
	audit.Log
	entries []string
}

func (l *auditLog) Append(_ context.Context, entry audit.Entry) error {
	l.entries = append(l.entries, entry.Action+" "+entry.Target)
	return nil
}

// The owner's log names only this host, so this one must name the browser
// even when it left before it could be told the pane is open.
func TestARelayedTerminalIsAuditedEvenIfTheBrowserHasLeft(t *testing.T) {
	log := &auditLog{}
	s := streamingServer()
	s.deps.Audit = log
	s.joinTerminal(t.Context(), &streamConn{refuse: errors.New("gone")}, &streamConn{}, "beta/%1")
	if want := []string{"terminal.open beta/%1", "terminal.close beta/%1"}; !slices.Equal(log.entries, want) {
		t.Fatalf("audited %q", log.entries)
	}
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
