package noisews

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/flynn/noise"
)

func connected(t *testing.T) (*Conn, *Conn) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	t.Cleanup(cancel)
	accepted := make(chan *Conn, 1)
	done := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer ws.CloseNow()
		remote, err := Handshake(ctx, ws, false)
		if err != nil {
			t.Error(err)
			return
		}
		accepted <- remote
		<-done
	}))
	t.Cleanup(server.Close)
	t.Cleanup(func() { close(done) })
	ws, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ws.CloseNow() })
	local, err := Handshake(ctx, ws, true)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case remote := <-accepted:
		return local, remote
	case <-ctx.Done():
		t.Fatal(ctx.Err())
		return nil, nil
	}
}

func TestRecordsPreserveWholeMessages(t *testing.T) {
	client, server := connected(t)
	for _, size := range []int{0, 1, chunk - 1, chunk, chunk + 1, 2 * chunk, 16 << 20} {
		data := bytes.Repeat([]byte{'x'}, size)
		wire, err := seal(client.send, websocket.MessageBinary, data)
		if err != nil {
			t.Fatal(err)
		}
		if size > 32 && bytes.Contains(wire, data[:32]) {
			t.Fatal("cleartext on wire")
		}
		kind, got, err := open(server.receive, wire, int64(size))
		if err != nil || kind != websocket.MessageBinary || !bytes.Equal(got, data) {
			t.Fatalf("size %d: kind %d, length %d, %v", size, kind, len(got), err)
		}
	}
}

func TestInvalidMessagesDeliverNothing(t *testing.T) {
	for _, test := range []string{"tamper", "split", "join", "replay", "oversize", "different socket"} {
		t.Run(test, func(t *testing.T) {
			client, server := connected(t)
			data := bytes.Repeat([]byte("x"), chunk+1)
			wire, err := seal(client.send, websocket.MessageText, data)
			if err != nil {
				t.Fatal(err)
			}
			limit := int64(len(data))
			switch test {
			case "tamper":
				wire[len(wire)-1] ^= 1
			case "split":
				wire = wire[:noise.MaxMsgLen]
			case "join":
				wire = append(wire, wire...)
			case "oversize":
				limit--
			case "replay":
				if _, _, err = open(server.receive, wire, limit); err != nil {
					t.Fatal(err)
				}
			case "different socket":
				_, server = connected(t)
			}
			if _, got, err := open(server.receive, wire, limit); err == nil || got != nil {
				t.Fatal("accepted invalid frame")
			}
		})
	}
}

func TestCanceledWriterLeavesTheStreamUsable(t *testing.T) {
	client, server := connected(t)
	server.SetReadLimit(32)
	client.writing <- struct{}{}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if err := client.Write(ctx, websocket.MessageText, []byte("queued")); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("queued write: %v", err)
	}
	<-client.writing
	if err := client.Write(ctx, websocket.MessageText, []byte("expired")); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expired write: %v", err)
	}
	if err := client.Write(t.Context(), websocket.MessageText, []byte("next")); err != nil {
		t.Fatal(err)
	}
	if _, data, err := server.Read(t.Context()); err != nil || string(data) != "next" {
		t.Fatalf("next message: %q, %v", data, err)
	}
}

func TestConcurrentWritersShareOneOrderedStream(t *testing.T) {
	client, server := connected(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	client.SetReadLimit(32)
	const count = 64
	results := make(chan error, count)
	for i := range count {
		go func() { results <- server.Write(ctx, websocket.MessageText, fmt.Appendf(nil, "event %d", i)) }()
	}
	seen := make(map[string]bool)
	for range count {
		kind, data, err := client.Read(ctx)
		if err != nil || kind != websocket.MessageText || seen[string(data)] {
			t.Fatalf("out of sequence or duplicate: %v", err)
		}
		seen[string(data)] = true
	}
	for range count {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
}
