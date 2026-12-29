package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/audit"
	"github.com/napisani/muxsy/internal/host"
	"github.com/napisani/muxsy/internal/mux"
)

const (
	// maxTerminals bounds the streams one browser holds open at once, on this
	// host and its peers together: a page keeps the last few it showed, and a
	// person has a few pages.
	maxTerminals = 16
	// maxPeerTerminals bounds a peer's, which carry all of its browsers'.
	maxPeerTerminals = 64
	// terminalBacklog bounds the output queued for a slow reader, past which
	// it is dropped and the reader gets the screen drawn again instead.
	terminalBacklog = 1 << 20
	// maxTyped bounds one message of keys from the client, such as a paste.
	maxTyped = 64 << 10
	// terminalWrite bounds one write to the client, past which it is gone.
	terminalWrite         = 30 * time.Second
	terminalAttachTimeout = 8 * time.Second
	// aliveInterval is how often a relayed stream tells its owner it is there,
	// and peerSilence how long the owner waits for a peer that says nothing.
	aliveInterval = 15 * time.Second
	peerSilence   = time.Minute
	// maxFitCols and maxFitRows bound the size a client may fit a pane to.
	maxFitCols = 500
	maxFitRows = 200
)

// terminalCount is each pairing's open streams.
type terminalCount struct {
	mu   sync.Mutex
	open map[string]int
}

func (c *terminalCount) take(pairing string, limit int) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.open[pairing] >= limit {
		return false
	}
	if c.open == nil {
		c.open = make(map[string]int)
	}
	c.open[pairing]++
	return true
}

func (c *terminalCount) give(pairing string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.open[pairing]--
}

// openTerminal streams the pane request names: one of this host's, or for a
// browser one of a linked host's. A peer asks only for this host's own, so a
// stream passes through one daemon at most.
func (s *Server) openTerminal(ctx context.Context, conn messageConn, pairing string, request api.NetworkOpen) {
	limit := maxTerminals
	if ctx.Value(pairingKindKey{}) == api.PairPeer {
		if request.Host != "" {
			sendStatus(ctx, conn, http.StatusForbidden)
			return
		}
		limit = maxPeerTerminals
	}
	peer, err := s.resolve(host.Name(request.Host))
	if err != nil {
		sendStatus(ctx, conn, http.StatusNotFound)
		return
	}
	if !s.terminals.take(pairing, limit) {
		sendStatus(ctx, conn, http.StatusTooManyRequests)
		return
	}
	defer s.terminals.give(pairing)
	if peer == "" {
		s.serveTerminal(ctx, conn, mux.PaneID(request.Pane))
	} else {
		s.relayTerminal(ctx, conn, peer, request.Pane)
	}
}

func (s *Server) serveTerminal(ctx context.Context, conn messageConn, pane mux.PaneID) {
	terminals, err := mux.TerminalsOf(s.deps.Backend)
	if err != nil {
		sendStatus(ctx, conn, http.StatusNotImplemented)
		return
	}
	session, ok := s.sessionOf(pane)
	if !ok {
		sendStatus(ctx, conn, http.StatusNotFound)
		return
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	conn.SetReadLimit(maxTyped)
	by := s.pairedHost(ctx)
	queue := newTerminalQueue()
	// The backend keeps ctx for the stream's lifetime, so only arm the timeout during attachment.
	startup := time.AfterFunc(terminalAttachTimeout, cancel)
	stream, err := terminals.OpenTerminal(ctx, session, pane, queue.add)
	if !startup.Stop() {
		return
	}
	if err != nil {
		s.deps.Logger.Warn("terminal.open", "pane", string(pane), "err", err.Error())
		sendStatus(ctx, conn, http.StatusInternalServerError)
		return
	}
	if !sendStatus(ctx, conn, http.StatusOK) {
		return
	}
	s.auditTerminal(ctx, "terminal.open", string(pane), by)
	opened := time.Now()
	go s.typeInto(ctx, cancel, conn, stream)
	reason := s.sendTerminal(ctx, conn, queue, stream)
	s.auditTerminal(context.WithoutCancel(ctx), "terminal.close", string(pane), fmt.Sprintf("%s after %s", by, time.Since(opened).Round(time.Second)))
	// A canceled stream says nothing of its pane, which a client may open again.
	if ctx.Err() == nil {
		end, _ := json.Marshal(api.TerminalMessage{Type: api.TerminalEnd, Reason: reason})
		writeCtx, done := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
		defer done()
		_ = conn.Write(writeCtx, websocket.MessageText, end)
	}
	_ = conn.Close(websocket.StatusNormalClosure, "")
}

// sessionOf is this host's session holding pane. The published list answers
// for all but a pane made since: reading the host again takes its turn behind
// every other read, while a person waits for their terminal.
func (s *Server) sessionOf(pane mux.PaneID) (mux.SessionID, bool) {
	if session, _, ok := s.hub.holding(string(pane)); ok {
		return mux.SessionID(session.ID), true
	}
	current, err := s.deps.Snapshots.Load()
	if err != nil || pane == "" {
		return "", false
	}
	for _, session := range current.All {
		if session.Host != host.Local {
			continue
		}
		for _, window := range session.Windows {
			for _, candidate := range window.Panes {
				if candidate.ID == string(pane) {
					return mux.SessionID(session.ID), true
				}
			}
		}
	}
	return "", false
}

// fitSize is the size a fit asks for, within bounds; none gives it back.
func fitSize(message api.TerminalMessage) mux.Size {
	if message.Cols <= 0 || message.Rows <= 0 {
		return mux.Size{}
	}
	return mux.Size{Width: min(message.Cols, maxFitCols), Height: min(message.Rows, maxFitRows)}
}

// typeInto passes the client's keys to the pane, and its asks for a redraw,
// until the client goes, which ends the stream.
func (s *Server) typeInto(ctx context.Context, cancel context.CancelFunc, conn messageConn, stream mux.Terminal) {
	defer cancel()
	// TCP keepalive notices a browser that vanished. A peer's stream arrives
	// from this host's sshd, which can hold it open for hours.
	heard := func() {}
	if ctx.Value(pairingKindKey{}) == api.PairPeer {
		silence := time.AfterFunc(peerSilence, cancel)
		defer silence.Stop()
		heard = func() { silence.Reset(peerSilence) }
	}
	for {
		kind, data, err := conn.Read(ctx)
		if err != nil {
			return
		}
		heard()
		if kind == websocket.MessageBinary {
			if err := stream.Input(ctx, data); err != nil {
				s.deps.Logger.Warn("terminal.input", "err", err.Error())
				return
			}
			continue
		}
		var message api.TerminalMessage
		if json.Unmarshal(data, &message) != nil {
			continue
		}
		switch message.Type {
		case api.TerminalRedraw:
			err = stream.Redraw(ctx)
		case api.TerminalFit:
			err = stream.Fit(ctx, fitSize(message))
		}
		if err != nil {
			s.deps.Logger.Warn("terminal."+message.Type, "err", err.Error())
			return
		}
	}
}

// sendTerminal writes the stream's output to the client until it ends, and
// says why it ended: empty when the pane closed or the client went.
func (s *Server) sendTerminal(ctx context.Context, conn messageConn, queue *terminalQueue, stream mux.Terminal) string {
	for {
		select {
		case <-ctx.Done():
			return ""
		case <-stream.Done():
			// What the pane printed last is still queued.
			if err := writeOutputs(ctx, conn, queue.take()); err != nil {
				return ""
			}
			if err := stream.Err(); err != nil {
				return err.Error()
			}
			return ""
		case <-queue.wake:
			batch := queue.take()
			if err := writeOutputs(ctx, conn, batch); err != nil {
				return ""
			}
			if batch.redraw {
				if err := stream.Redraw(ctx); err != nil && !errors.Is(err, context.Canceled) {
					return err.Error()
				}
			}
		}
	}
}

func writeOutputs(ctx context.Context, conn messageConn, batch terminalBatch) error {
	for _, output := range batch.outputs {
		if output.Size != nil {
			size, _ := json.Marshal(api.TerminalMessage{Type: api.TerminalSize, Cols: output.Size.Width, Rows: output.Size.Height})
			if err := writeWithin(ctx, conn, websocket.MessageText, size); err != nil {
				return err
			}
		}
		for _, data := range [][]byte{output.Screen, output.Data} {
			// A full screen can exceed the per-message limit; its bytes stay contiguous.
			for part := range slices.Chunk(data, api.MaxMessageBytes) {
				if err := writeWithin(ctx, conn, websocket.MessageBinary, part); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func writeWithin(ctx context.Context, conn messageConn, kind websocket.MessageType, data []byte) error {
	ctx, cancel := context.WithTimeout(ctx, terminalWrite)
	defer cancel()
	return conn.Write(ctx, kind, data)
}

func (s *Server) auditTerminal(ctx context.Context, action, pane, detail string) {
	s.deps.Logger.Info(action, "pane", pane, "by", detail)
	if s.deps.Audit == nil {
		return
	}
	if err := s.deps.Audit.Append(ctx, audit.Entry{Time: time.Now(), Action: action, Target: pane, Detail: detail}); err != nil {
		s.deps.Logger.Warn("audit", "err", err.Error())
	}
}

// terminalQueue holds a stream's output between the multiplexer, which must
// never wait, and the client, which may be slow. Past terminalBacklog it
// drops what it holds and asks for the screen again, once.
type terminalQueue struct {
	wake chan struct{}

	mu      sync.Mutex
	outputs []mux.TerminalOutput
	bytes   int
	behind  bool
	redrawn bool
}

// terminalBatch is what the queue held, and whether the screen must be
// drawn again since output was dropped.
type terminalBatch struct {
	outputs []mux.TerminalOutput
	redraw  bool
}

func newTerminalQueue() *terminalQueue {
	return &terminalQueue{wake: make(chan struct{}, 1)}
}

func (q *terminalQueue) add(output mux.TerminalOutput) {
	q.mu.Lock()
	switch {
	case output.Screen != nil:
		// A screen draws over everything before it, and is never dropped: one
		// over the limit would be asked for again forever.
		q.outputs, q.bytes, q.behind, q.redrawn = []mux.TerminalOutput{output}, 0, false, false
	case q.behind:
		q.mu.Unlock()
		return
	default:
		q.outputs = append(q.outputs, output)
		q.bytes += len(output.Data)
		if q.bytes > terminalBacklog {
			q.outputs, q.bytes, q.behind = waitingScreen(q.outputs), 0, true
		}
	}
	q.mu.Unlock()
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

// waitingScreen keeps the screen that leads outputs, if one does.
func waitingScreen(outputs []mux.TerminalOutput) []mux.TerminalOutput {
	if len(outputs) > 0 && outputs[0].Screen != nil {
		return outputs[:1]
	}
	return nil
}

func (q *terminalQueue) take() terminalBatch {
	q.mu.Lock()
	defer q.mu.Unlock()
	batch := terminalBatch{outputs: q.outputs, redraw: q.behind && !q.redrawn}
	if batch.redraw {
		q.redrawn = true
	}
	q.outputs, q.bytes = nil, 0
	return batch
}
