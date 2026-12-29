package tmux

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/napisani/muxsy/internal/command"
	"github.com/napisani/muxsy/internal/mux"
)

func (r socketRunner) Converse(ctx context.Context, line func([]byte), name string, args ...string) (io.WriteCloser, <-chan error, error) {
	return command.Local{}.Converse(ctx, line, name, r.args(name, args)...)
}

func TestControlModeOutputIsUnescapedByteForByte(t *testing.T) {
	got := unescapeOutput(`a\015\012\033[1mé\134b\01`)
	if want := []byte("a\r\n\x1b[1mé\\b\\01"); !bytes.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestAFitSizesTheWindowSoThePaneGetsTheSize(t *testing.T) {
	window, width, height, ok := windowFor([]string{"@3 200 50 100 25"}, mux.Size{Width: 60, Height: 20})
	if !ok || window != "@3" || width != 120 || height != 40 {
		t.Fatalf("window=%q %dx%d ok=%v", window, width, height, ok)
	}
	if _, _, _, ok := windowFor([]string{"@3 200 50 0 25"}, mux.Size{Width: 60, Height: 20}); ok {
		t.Fatal("a pane of no width was fitted")
	}
}

func TestPaneStateIsReadOnlyForThePaneAsked(t *testing.T) {
	reply := []string{"%3 80 24 4 2 1 0 1 0 0 23 1 0 0 1 $1"}
	state, ok := paneStateOf(reply, "%3")
	want := paneState{width: 80, height: 24, x: 4, y: 2, alternate: true, keypadCursor: true, scrollBottom: 23, mouse: [3]bool{true, false, false}, mouseSGR: true, session: "$1"}
	if !ok || state != want {
		t.Fatalf("state=%+v ok=%v", state, ok)
	}
	if _, ok := paneStateOf(reply, "%4"); ok {
		t.Fatal("another pane's facts were taken")
	}
	if _, ok := paneStateOf([]string{"%3 80"}, "%3"); ok {
		t.Fatal("a short reply was taken")
	}
}

func TestAScreenRedrawsFromAnyStateAndLeavesTheCursorAndModesAsThePanes(t *testing.T) {
	state := paneState{width: 10, height: 2, x: 3, y: 1, cursorShown: true, scrollBottom: 1, keypad: true}
	got := string(screenOf([]string{"old", "\x1b[31mred", "two"}, state))
	want := "\x1b[?1049l\x1b[!p\x1b[H\x1b[2J\x1b[3J" +
		"old\x1b[0m\r\n\x1b[31mred\x1b[0m\r\ntwo\x1b[0m" +
		"\x1b[2;4H\x1b[?1l\x1b[?25h\x1b[?1000l\x1b[?1002l\x1b[?1003l\x1b[?1006l\x1b="
	if got != want {
		t.Fatalf("screen\n got %q\nwant %q", got, want)
	}
	alternate := string(screenOf([]string{"x"}, paneState{height: 5, alternate: true, scrollTop: 1, scrollBottom: 3}))
	if !strings.Contains(alternate, "\x1b[3J\x1b[?1049h\x1b[H\x1b[2Jx") || !strings.Contains(alternate, "\x1b[2;4r\x1b[1;1H") {
		t.Fatalf("alternate screen with a scroll region: %q", alternate)
	}
}

// received gathers a stream's output for a test to wait on.
type received struct {
	mu      sync.Mutex
	outputs []mux.TerminalOutput
}

func (r *received) add(output mux.TerminalOutput) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.outputs = append(r.outputs, output)
}

// waitFor waits until an output since from satisfies match, and returns
// where the next search starts.
func (r *received) waitFor(t *testing.T, from int, what string, match func(mux.TerminalOutput) bool) int {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		r.mu.Lock()
		for index := from; index < len(r.outputs); index++ {
			if match(r.outputs[index]) {
				r.mu.Unlock()
				return index + 1
			}
		}
		r.mu.Unlock()
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, output := range r.outputs[from:] {
		t.Logf("size=%v screen=%q data=%q", output.Size, output.Screen, output.Data)
	}
	t.Fatalf("no %s in %d outputs", what, len(r.outputs))
	return 0
}

func TestATerminalStreamsAPaneWithoutBecomingOneOfItsClients(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux is not installed")
	}
	ctx := context.Background()
	socket := fmt.Sprintf("muxsy-terminal-%d", os.Getpid())
	scratchServer(t, socket)
	runner := socketRunner{socket: socket}
	backend := New(runner)
	session, _, err := backend.CreateSession(ctx, mux.SessionSpec{Name: "shell", Width: 60, Height: 12, Command: []string{"sh", "-c", "printf 'ready\\n'; exec cat"}})
	if err != nil {
		t.Fatal(err)
	}
	read, err := backend.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	pane := read.Sessions[0].Windows[0].Panes[0].ID
	var got received
	streamCtx, stop := context.WithCancel(ctx)
	defer stop()
	stream, err := backend.OpenTerminal(streamCtx, session, pane, got.add)
	if err != nil {
		t.Fatal(err)
	}
	next := got.waitFor(t, 0, "first screen", func(output mux.TerminalOutput) bool {
		return output.Size != nil && *output.Size == mux.Size{Width: 60, Height: 12} && bytes.HasPrefix(output.Screen, []byte(mux.ScreenReset))
	})
	// The program may print before the screen is read or after.
	got.waitFor(t, 0, "what the program printed", func(output mux.TerminalOutput) bool {
		return bytes.Contains(output.Screen, []byte("ready")) || bytes.Contains(output.Data, []byte("ready"))
	})

	// Someone scrolled the pane back at its desk.
	if _, err := runner.Run(ctx, "tmux", "copy-mode", "-t", string(pane)); err != nil {
		t.Fatal(err)
	}
	if err := stream.Input(ctx, []byte("typed é\r")); err != nil {
		t.Fatal(err)
	}
	next = got.waitFor(t, next, "typed text echoed", func(output mux.TerminalOutput) bool {
		return bytes.Contains(output.Data, []byte("typed é"))
	})

	if clients, err := backend.Clients(ctx); err != nil || len(clients) != 0 {
		t.Fatalf("the stream is listed as a client: %+v err=%v", clients, err)
	}
	if _, err := backend.PaneClient(ctx, pane); !errors.Is(err, mux.ErrNoClient) {
		t.Fatalf("PaneClient named the stream: err=%v", err)
	}
	if size, err := runner.Run(ctx, "tmux", "display-message", "-p", "-t", string(session), "#{window_width}x#{window_height}"); err != nil || strings.TrimSpace(string(size)) != "60x12" {
		t.Fatalf("the stream resized the window: %q err=%v", size, err)
	}

	if err := stream.Fit(ctx, mux.Size{Width: 50, Height: 10}); err != nil {
		t.Fatal(err)
	}
	next = got.waitFor(t, next, "redraw at the fitted size", func(output mux.TerminalOutput) bool {
		return output.Size != nil && *output.Size == mux.Size{Width: 50, Height: 10} && output.Screen != nil
	})
	if pinned, err := runner.Run(ctx, "tmux", "show-options", "-w", "-v", "-t", string(session), "window-size"); err != nil || strings.TrimSpace(string(pinned)) != "manual" {
		t.Fatalf("fitting left window-size %q err=%v", pinned, err)
	}
	if err := stream.Fit(ctx, mux.Size{}); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		pinned, _ := runner.Run(ctx, "tmux", "show-options", "-w", "-v", "-t", string(session), "window-size")
		if strings.TrimSpace(string(pinned)) == "" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("giving the size back left window-size %q", pinned)
		}
	}
	_ = next

	if _, err := runner.Run(ctx, "tmux", "kill-pane", "-t", string(pane)); err != nil {
		t.Fatal(err)
	}
	select {
	case <-stream.Done():
		if err := stream.Err(); err != nil {
			t.Fatalf("a closed pane ended the stream with %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the stream outlived its pane")
	}
}

// The caller names the session it last saw the pane in. One that moved since
// is still heard, not only drawn once.
func TestATerminalFollowsAPaneThatMovedToAnotherSession(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux is not installed")
	}
	ctx := context.Background()
	socket := fmt.Sprintf("muxsy-moved-%d", os.Getpid())
	scratchServer(t, socket)
	runner := socketRunner{socket: socket}
	backend := New(runner)
	before, _, err := backend.CreateSession(ctx, mux.SessionSpec{Name: "before", Command: []string{"cat"}})
	if err != nil {
		t.Fatal(err)
	}
	read, err := backend.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	pane := read.Sessions[0].Windows[0].Panes[0].ID
	if _, err := runner.Run(ctx, "tmux", "split-window", "-d", "-t", string(pane), "sleep 600"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := backend.CreateSession(ctx, mux.SessionSpec{Name: "after", Command: []string{"sleep", "600"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := runner.Run(ctx, "tmux", "break-pane", "-d", "-s", string(pane), "-t", "after:"); err != nil {
		t.Fatal(err)
	}
	var got received
	streamCtx, stop := context.WithCancel(ctx)
	defer stop()
	stream, err := backend.OpenTerminal(streamCtx, before, pane, got.add)
	if err != nil {
		t.Fatal(err)
	}
	next := got.waitFor(t, 0, "first screen", func(output mux.TerminalOutput) bool { return output.Screen != nil })
	if err := stream.Input(ctx, []byte("heard\r")); err != nil {
		t.Fatal(err)
	}
	got.waitFor(t, next, "what it prints in its new session", func(output mux.TerminalOutput) bool {
		return bytes.Contains(output.Data, []byte("heard"))
	})
}

// windowSize is the window-size option pinned on session's window, empty
// when it follows the clients.
func windowSize(t *testing.T, runner socketRunner, session mux.SessionID) string {
	t.Helper()
	pinned, err := runner.Run(context.Background(), "tmux", "show-options", "-w", "-v", "-t", string(session), "window-size")
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(pinned))
}

// A reply to this client's own marker, unlike a layout redraw notification,
// cannot predate the fit whose window facts the client is waiting for.
func settled(t *testing.T, stream mux.Terminal) {
	t.Helper()
	client, ok := stream.(*terminal)
	if !ok {
		t.Fatal("not a control stream")
	}
	answered := make(chan struct{})
	if err := client.send("display-message -p ordered", func([]string, bool) { close(answered) }); err != nil {
		t.Fatal(err)
	}
	select {
	case <-answered:
	case <-time.After(5 * time.Second):
		t.Fatal("tmux did not answer the marker")
	}
}

func TestALateFitReplyCannotRepinAReleasedWindow(t *testing.T) {
	commands, err := os.CreateTemp(t.TempDir(), "control")
	if err != nil {
		t.Fatal(err)
	}
	defer commands.Close()
	runner := &scriptRunner{}
	stream := terminal{backend: New(runner), pane: "%1", stdin: commands}
	if err := stream.Fit(t.Context(), mux.Size{Width: 40, Height: 10}); err != nil {
		t.Fatal(err)
	}
	if err := stream.Fit(t.Context(), mux.Size{}); err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"%begin 1 1 1", "@1 80 24 80 24", "%end 1 1 1"} {
		stream.line([]byte(line))
	}
	sent, err := os.ReadFile(commands.Name())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(sent, []byte("display-message")) || bytes.Contains(sent, []byte("resize-window")) || len(runner.calls) != 0 || len(stream.backend.fits) != 0 {
		t.Fatalf("release followed by late facts: control=%q commands=%v holders=%v", sent, runner.calls, stream.backend.fits)
	}
}

func TestAFitGivenBackAtOnceLeavesTheWindowAndOnlyTheLastHolderUnpinsIt(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux is not installed")
	}
	ctx := context.Background()
	socket := fmt.Sprintf("muxsy-fit-%d", os.Getpid())
	scratchServer(t, socket)
	runner := socketRunner{socket: socket}
	backend := New(runner)
	session, _, err := backend.CreateSession(ctx, mux.SessionSpec{Name: "shell", Width: 60, Height: 12, Command: []string{"sleep", "600"}})
	if err != nil {
		t.Fatal(err)
	}
	read, err := backend.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	pane := read.Sessions[0].Windows[0].Panes[0].ID
	open := func() mux.Terminal {
		streamCtx, stop := context.WithCancel(ctx)
		t.Cleanup(stop)
		stream, err := backend.OpenTerminal(streamCtx, session, pane, func(mux.TerminalOutput) {})
		if err != nil {
			t.Fatal(err)
		}
		return stream
	}
	first := open()
	second := open()

	// Given back before tmux answered the fit, the fit is dropped.
	if err := first.Fit(ctx, mux.Size{Width: 40, Height: 10}); err != nil {
		t.Fatal(err)
	}
	if err := first.Fit(ctx, mux.Size{}); err != nil {
		t.Fatal(err)
	}
	settled(t, first)
	if pinned := windowSize(t, runner, session); pinned != "" {
		t.Fatalf("a fit given back at once left window-size %q", pinned)
	}

	// Two streams fit the window; it stays pinned until both let go.
	for _, stream := range []mux.Terminal{first, second} {
		if err := stream.Fit(ctx, mux.Size{Width: 40, Height: 10}); err != nil {
			t.Fatal(err)
		}
	}
	settled(t, first)
	settled(t, second)
	if pinned := windowSize(t, runner, session); pinned != "manual" {
		t.Fatalf("two fits left window-size %q", pinned)
	}
	if err := first.Fit(ctx, mux.Size{}); err != nil {
		t.Fatal(err)
	}
	settled(t, first)
	if pinned := windowSize(t, runner, session); pinned != "manual" {
		t.Fatalf("one stream let go and unpinned the other's fit: %q", pinned)
	}
	if err := second.Fit(ctx, mux.Size{}); err != nil {
		t.Fatal(err)
	}
	settled(t, second)
	if pinned := windowSize(t, runner, session); pinned != "" {
		t.Fatalf("the last stream let go and left window-size %q", pinned)
	}
}
