package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/audit"
	"github.com/napisani/muxsy/internal/auth"
	"github.com/napisani/muxsy/internal/host"
	"github.com/napisani/muxsy/internal/mux"
)

const (
	// maxTerminals bounds the streams one pairing holds open at once.
	maxTerminals = 8
	// terminalBacklog bounds the output queued for a slow reader, past which
	// it is dropped and the reader gets the screen drawn again instead.
	terminalBacklog = 1 << 20
	// maxTyped bounds one message of keys from the client, such as a paste.
	maxTyped = 64 << 10
	// terminalWrite bounds one write to the client, past which it is gone.
	terminalWrite = 30 * time.Second
	// maxFitCols and maxFitRows bound the size a client may fit a pane to.
	maxFitCols = 500
	maxFitRows = 200
)

// terminalCount is each pairing's open streams.
type terminalCount struct {
	mu   sync.Mutex
	open map[string]int
}

func (c *terminalCount) take(pairing string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.open[pairing] >= maxTerminals {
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

// serveTerminal streams one of this host's panes to a paired client, which
// types into it: a terminal of its own, which a revoked pairing loses at
// once. Another host's pane is not streamed (ADR 0030).
func (s *Server) serveTerminal(w http.ResponseWriter, r *http.Request) {
	if !s.compatible(w, r, true) {
		return
	}
	pairing, err := s.deps.Pairings.SpendTicket(r.Context(), r.URL.Query().Get("ticket"))
	if err != nil || s.admittedKind(r.Context(), pairing) != api.PairBrowser {
		http.Error(w, auth.ErrDenied.Error(), http.StatusUnauthorized)
		return
	}
	terminals, err := mux.TerminalsOf(s.deps.Backend)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotImplemented)
		return
	}
	pane := mux.PaneID(r.URL.Query().Get("pane"))
	if !s.ownsPane(pane) {
		http.Error(w, fmt.Sprintf("%s has no pane %q", s.deps.Self, pane), http.StatusNotFound)
		return
	}
	if !s.terminals.take(pairing) {
		http.Error(w, fmt.Sprintf("this browser has %d terminals open already", maxTerminals), http.StatusTooManyRequests)
		return
	}
	defer s.terminals.give(pairing)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	key, ok, err := s.connections.track(pairing, cancel, func(id string) (bool, error) { return s.deps.Pairings.Paired(r.Context(), id) })
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if !ok {
		http.Error(w, auth.ErrDenied.Error(), http.StatusUnauthorized)
		return
	}
	defer s.connections.untrack(pairing, key)
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		s.deps.Logger.Warn("daemon.accept", "err", err.Error())
		return
	}
	defer conn.CloseNow()
	conn.SetReadLimit(maxTyped)
	by := s.pairedHost(context.WithValue(ctx, pairingKey{}, pairing))
	queue := newTerminalQueue()
	stream, err := terminals.OpenTerminal(ctx, pane, queue.add)
	if err != nil {
		s.deps.Logger.Warn("terminal.open", "pane", string(pane), "err", err.Error())
		_ = conn.Close(websocket.StatusInternalError, truncateReason(err.Error()))
		return
	}
	s.auditTerminal(ctx, "terminal.open", pane, by)
	opened := time.Now()
	go s.typeInto(ctx, cancel, conn, stream)
	reason := s.sendTerminal(ctx, conn, queue, stream)
	s.auditTerminal(context.WithoutCancel(ctx), "terminal.close", pane, fmt.Sprintf("%s after %s", by, time.Since(opened).Round(time.Second)))
	end, _ := json.Marshal(api.TerminalMessage{Type: api.TerminalEnd, Reason: reason})
	writeCtx, done := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
	defer done()
	_ = conn.Write(writeCtx, websocket.MessageText, end)
	_ = conn.Close(websocket.StatusNormalClosure, "")
}

// ownsPane reports whether pane is one of this host's own.
func (s *Server) ownsPane(pane mux.PaneID) bool {
	current, err := s.deps.Snapshots.Load()
	if err != nil || pane == "" {
		return false
	}
	for _, session := range current.All {
		if session.Host != host.Local {
			continue
		}
		for _, window := range session.Windows {
			for _, candidate := range window.Panes {
				if candidate.ID == string(pane) {
					return true
				}
			}
		}
	}
	return false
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
func (s *Server) typeInto(ctx context.Context, cancel context.CancelFunc, conn *websocket.Conn, stream mux.Terminal) {
	defer cancel()
	for {
		kind, data, err := conn.Read(ctx)
		if err != nil {
			return
		}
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
func (s *Server) sendTerminal(ctx context.Context, conn *websocket.Conn, queue *terminalQueue, stream mux.Terminal) string {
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

func writeOutputs(ctx context.Context, conn *websocket.Conn, batch terminalBatch) error {
	for _, output := range batch.outputs {
		if output.Size != nil {
			size, _ := json.Marshal(api.TerminalMessage{Type: api.TerminalSize, Cols: output.Size.Width, Rows: output.Size.Height})
			if err := writeWithin(ctx, conn, websocket.MessageText, size); err != nil {
				return err
			}
		}
		for _, data := range [][]byte{output.Screen, output.Data} {
			if len(data) == 0 {
				continue
			}
			if err := writeWithin(ctx, conn, websocket.MessageBinary, data); err != nil {
				return err
			}
		}
	}
	return nil
}

func writeWithin(ctx context.Context, conn *websocket.Conn, kind websocket.MessageType, data []byte) error {
	ctx, cancel := context.WithTimeout(ctx, terminalWrite)
	defer cancel()
	return conn.Write(ctx, kind, data)
}

func (s *Server) auditTerminal(ctx context.Context, action string, pane mux.PaneID, detail string) {
	s.deps.Logger.Info(action, "pane", string(pane), "by", detail)
	if s.deps.Audit == nil {
		return
	}
	if err := s.deps.Audit.Append(ctx, audit.Entry{Time: time.Now(), Action: action, Target: string(pane), Detail: detail}); err != nil {
		s.deps.Logger.Warn("audit", "err", err.Error())
	}
}

// truncateReason fits a WebSocket close reason, which may be 123 bytes.
func truncateReason(reason string) string {
	if len(reason) > 120 {
		return reason[:120]
	}
	return reason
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
