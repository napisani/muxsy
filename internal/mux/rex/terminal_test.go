package rex

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/napisani/muxsy/internal/command"
	"github.com/napisani/muxsy/internal/mux"
)

func TestTheScannerSplitsRexsMessagesFromOutputAcrossReads(t *testing.T) {
	scanner := apcScanner{marker: []byte("\x1b_rex1;42;")}
	var parts []streamPart
	for _, chunk := range []string{
		"one\x1b_re",
		"x1;42;{\"type\":\"resize\"",
		"}\x1b\\two\x1b_rex1;7;{\"forged\":1}\x1b\\three\x1b",
		"_rex1;42;{}\x1b\\",
	} {
		parts = append(parts, scanner.feed([]byte(chunk))...)
	}
	want := []streamPart{
		{data: []byte("one")},
		{message: []byte(`{"type":"resize"}`)},
		{data: []byte("two\x1b_rex1;7;{\"forged\":1}\x1b\\three")},
		{message: []byte("{}")},
	}
	if !reflect.DeepEqual(parts, want) {
		t.Fatalf("parts:\n got %q\nwant %q", parts, want)
	}
	if len(scanner.pending) != 0 {
		t.Fatalf("left pending: %q", scanner.pending)
	}
}

func TestTheScannerHoldsOnlyWhatCouldStartAMessage(t *testing.T) {
	scanner := apcScanner{marker: []byte("\x1b_rex1;42;")}
	if parts := scanner.feed([]byte("plain\x1b[31m")); len(parts) != 1 || string(parts[0].data) != "plain\x1b[31m" {
		t.Fatalf("parts=%q", parts)
	}
	if parts := scanner.feed([]byte("text\x1b_r")); len(parts) != 1 || string(parts[0].data) != "text" || string(scanner.pending) != "\x1b_r" {
		t.Fatalf("parts=%q pending=%q", parts, scanner.pending)
	}
}

type collected struct {
	mu      sync.Mutex
	outputs []mux.TerminalOutput
}

func (c *collected) add(output mux.TerminalOutput) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.outputs = append(c.outputs, output)
}

func (c *collected) waitFor(t *testing.T, from int, what string, match func(mux.TerminalOutput) bool) int {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(25 * time.Millisecond) {
		c.mu.Lock()
		for index := from; index < len(c.outputs); index++ {
			if match(c.outputs[index]) {
				c.mu.Unlock()
				return index + 1
			}
		}
		c.mu.Unlock()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, output := range c.outputs[from:] {
		t.Logf("size=%v screen=%q data=%q", output.Size, output.Screen, output.Data)
	}
	t.Fatalf("no %s in %d outputs", what, len(c.outputs))
	return 0
}

func TestATerminalStreamsABlockOfAPrivateRexServer(t *testing.T) {
	rex := rexExecutable(t)
	ctx := context.Background()
	backend := New(command.Local{}, rex, privateServer(t, rex))
	if _, _, err := backend.CreateSession(ctx, mux.SessionSpec{Name: "shell", Command: []string{"sh", "-c", "printf 'ready\\n'; exec cat"}}); err != nil {
		t.Fatal(err)
	}
	read, err := backend.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	pane := read.Sessions[0].Windows[0].Panes[0].ID
	var got collected
	streamCtx, stop := context.WithCancel(ctx)
	defer stop()
	stream, err := backend.OpenTerminal(streamCtx, read.Sessions[0].ID, pane, got.add)
	if err != nil {
		t.Fatal(err)
	}
	next := got.waitFor(t, 0, "first screen", func(output mux.TerminalOutput) bool {
		return output.Size != nil && output.Size.Width > 0 && bytes.HasPrefix(output.Screen, []byte(mux.ScreenReset))
	})
	// The program may print before the screen is read or after.
	got.waitFor(t, 0, "what the program printed", func(output mux.TerminalOutput) bool {
		return bytes.Contains(output.Screen, []byte("ready")) || bytes.Contains(output.Data, []byte("ready"))
	})
	if err := stream.Input(ctx, []byte("typed é\r")); err != nil {
		t.Fatal(err)
	}
	got.waitFor(t, next, "typed text echoed", func(output mux.TerminalOutput) bool {
		return bytes.Contains(output.Data, []byte("typed é"))
	})
	if clients, err := backend.Clients(ctx); err != nil || len(clients) != 0 {
		t.Fatalf("the stream is listed as an app: %+v err=%v", clients, err)
	}
	if err := backend.Close(ctx, pane); err != nil {
		t.Fatal(err)
	}
	select {
	case <-stream.Done():
		if err := stream.Err(); err != nil {
			t.Fatalf("a closed block ended the stream with %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the stream outlived its block")
	}
}

// fakeRex is a Rex server whose data connection closes as soon as it has
// welcomed the stream, as one does when its block closes while it opens.
func fakeRex(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "rexfake")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	socket := filepath.Join(dir, "rex.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	routes := http.NewServeMux()
	routes.HandleFunc("/api/control", func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{controlProtocol}})
		if err != nil {
			return
		}
		defer conn.CloseNow()
		ctx := r.Context()
		if _, _, err := conn.Read(ctx); err != nil {
			return
		}
		_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"welcome","protocol":"rex.control.v1"}`))
		for {
			_, message, err := conn.Read(ctx)
			if err != nil {
				return
			}
			var request struct {
				ID string `json:"id"`
			}
			_ = json.Unmarshal(message, &request)
			answer := fmt.Sprintf(`{"type":"response","id":%q,"payload":{"ticket":"AAAAAAAAAAAAAAAAAAAAAA"}}`, request.ID)
			if conn.Write(ctx, websocket.MessageText, []byte(answer)) != nil {
				return
			}
		}
	})
	routes.HandleFunc("/api/data", func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{terminalProtocol}})
		if err != nil {
			return
		}
		if _, _, err := conn.Read(r.Context()); err != nil {
			return
		}
		welcome := make([]byte, welcomeSize)
		welcome[0], welcome[24] = dataWelcome, 1
		_ = conn.Write(r.Context(), websocket.MessageBinary, welcome)
		_ = conn.Close(blockClosed, "block closed")
	})
	server := &http.Server{Handler: routes}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() { _ = server.Close() })
	return socket
}

func TestAStreamWhoseConnectionClosesAtOnceEndsCleanly(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stream, err := openStream(ctx, cancel, fakeRex(t), "session:1", "block:1", func(mux.TerminalOutput) {})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-stream.Done():
		if err := stream.Err(); err != nil {
			t.Fatalf("a closed block ended the stream with %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the stream outlived its connection")
	}
}
