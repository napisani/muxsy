// Package noisews carries ordered text and binary messages over Noise NN.
// It protects against passive observation, not impersonation of either endpoint.
package noisews

import (
	"context"
	"errors"

	"github.com/coder/websocket"
	"github.com/flynn/noise"
)

const (
	tag      = 16
	chunk    = noise.MaxMsgLen - tag - 1
	final    = 0x80
	prologue = "muxsy/1"
)

var errFrame = errors.New("invalid encrypted message")

// Conn supports one reader and concurrent writers. A failed record ends
// the stream: skipping even one record would desynchronize the cipher states.
type Conn struct {
	ws            *websocket.Conn
	receive, send *noise.CipherState
	writing       chan struct{}
	limit         int64
}

// Handshake uses empty payloads so the unauthenticated first flight never
// carries credentials. The caller bounds the entire admission with ctx.
func Handshake(ctx context.Context, ws *websocket.Conn, initiator bool) (*Conn, error) {
	h, err := noise.NewHandshakeState(noise.Config{
		CipherSuite: noise.NewCipherSuite(noise.DH25519, noise.CipherChaChaPoly, noise.HashSHA256),
		Pattern:     noise.HandshakeNN,
		Initiator:   initiator,
		Prologue:    []byte(prologue),
	})
	if err != nil {
		return nil, err
	}
	if initiator {
		first, _, _, err := h.WriteMessage(nil, nil)
		if err != nil {
			return nil, err
		}
		if err = ws.Write(ctx, websocket.MessageBinary, first); err != nil {
			return nil, err
		}
	}
	size := 32
	if initiator {
		size += tag
	}
	ws.SetReadLimit(int64(size))
	kind, data, err := ws.Read(ctx)
	if err != nil {
		return nil, err
	}
	if kind != websocket.MessageBinary || len(data) != size {
		return nil, errFrame
	}
	// Split returns initiator-to-responder first, regardless of our role.
	_, out, in, err := h.ReadMessage(nil, data)
	if err != nil {
		return nil, err
	}
	if !initiator {
		var reply []byte
		reply, in, out, err = h.WriteMessage(nil, nil)
		if err != nil {
			return nil, err
		}
		if err = ws.Write(ctx, websocket.MessageBinary, reply); err != nil {
			return nil, err
		}
	}
	return &Conn{ws: ws, receive: in, send: out, writing: make(chan struct{}, 1)}, nil
}

// SetReadLimit bounds the plaintext and the ciphertext allocation before Read.
func (c *Conn) SetReadLimit(n int64) {
	c.limit = n
	c.ws.SetReadLimit(wireSize(n))
}

func wireSize(n int64) int64 {
	return n + max(1, (n+chunk-1)/chunk)*(tag+1)
}

// Write serializes encryption with delivery, including concurrent event pushes.
func (c *Conn) Write(ctx context.Context, kind websocket.MessageType, data []byte) error {
	select {
	case c.writing <- struct{}{}:
		defer func() { <-c.writing }()
	case <-ctx.Done():
		return ctx.Err()
	}
	// Both cases may be ready; cancellation is harmless until sealing starts.
	if err := ctx.Err(); err != nil {
		return err
	}
	message, err := seal(c.send, kind, data)
	if err == nil {
		err = c.ws.Write(ctx, websocket.MessageBinary, message)
	}
	if err != nil {
		_ = c.ws.CloseNow()
	}
	return err
}

func (c *Conn) Read(ctx context.Context) (websocket.MessageType, []byte, error) {
	kind, data, err := c.ws.Read(ctx)
	if err != nil {
		return 0, nil, err
	}
	if kind == websocket.MessageBinary {
		kind, data, err = open(c.receive, data, c.limit)
		if err == nil {
			return kind, data, nil
		}
	}
	_ = c.ws.CloseNow()
	return 0, nil, errFrame
}

// Close reasons travel outside Noise and may contain application data.
func (c *Conn) Close(code websocket.StatusCode, _ string) error { return c.ws.Close(code, "") }
func (c *Conn) CloseNow() error                                 { return c.ws.CloseNow() }

// Each WebSocket message contains full-size records and one final record.
// Encrypt the kind and final bit so a split or joined message is rejected.
func seal(state *noise.CipherState, kind websocket.MessageType, data []byte) ([]byte, error) {
	if kind != websocket.MessageBinary && kind != websocket.MessageText {
		return nil, errFrame
	}
	out := make([]byte, 0, wireSize(int64(len(data))))
	buf := make([]byte, 1+min(chunk, len(data)))
	for {
		n := min(len(data), chunk)
		buf[0] = byte(kind)
		if n == len(data) {
			buf[0] |= final
		}
		copy(buf[1:], data[:n])
		var err error
		out, err = state.Encrypt(out, nil, buf[:1+n])
		if err != nil || n == len(data) {
			return out, err
		}
		data = data[n:]
	}
}

func open(state *noise.CipherState, data []byte, limit int64) (websocket.MessageType, []byte, error) {
	var kind websocket.MessageType
	out := make([]byte, 0, len(data))
	for len(data) > 0 {
		n := min(len(data), noise.MaxMsgLen)
		record, err := state.Decrypt(nil, nil, data[:n])
		if err != nil || len(record) == 0 || (record[0]&final != 0) != (n == len(data)) {
			return 0, nil, errFrame
		}
		next := websocket.MessageType(record[0] &^ final)
		if next != websocket.MessageText && next != websocket.MessageBinary {
			return 0, nil, errFrame
		}
		if kind != 0 && (kind != next || len(record) == 1) {
			return 0, nil, errFrame
		}
		kind = next
		out = append(out, record[1:]...)
		data = data[n:]
	}
	if kind == 0 || int64(len(out)) > limit {
		return 0, nil, errFrame
	}
	return kind, out, nil
}
