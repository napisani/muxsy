package tmux

import (
	"bytes"
	"context"
	"encoding/hex"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"

	"github.com/napisani/muxsy/internal/command"
	"github.com/napisani/muxsy/internal/mux"
)

var _ mux.Terminals = (*Backend)(nil)

// paneFacts reads what a pane's screen needs beyond its text, in the order
// paneState parses it. The first field tells a pane that is gone, for which
// display-message reads another pane.
const paneFacts = "#{pane_id} #{pane_width} #{pane_height} #{cursor_x} #{cursor_y} #{alternate_on} #{cursor_flag} " +
	"#{keypad_cursor_flag} #{keypad_flag} #{scroll_region_upper} #{scroll_region_lower} " +
	"#{mouse_standard_flag} #{mouse_button_flag} #{mouse_any_flag} #{mouse_sgr_flag} #{session_id}"

// scrollback is how many lines above the screen a stream starts with.
const scrollback = 1000

// maxKeys bounds the bytes of one send-keys a stream types.
const maxKeys = 256

// OpenTerminal attaches a control-mode client to the pane's session, which
// streams every pane of it as tmux reads their output. The client ignores
// its size, so it resizes nothing, and Clients leaves it out. It asks tmux
// nothing first: starting a process can take a busy machine a second.
func (b *Backend) OpenTerminal(ctx context.Context, session mux.SessionID, pane mux.PaneID, out func(mux.TerminalOutput)) (mux.Terminal, error) {
	ctx, cancel := context.WithCancel(ctx)
	stream := &terminal{backend: b, session: session, pane: pane, out: out, cancel: cancel, done: make(chan struct{})}
	// A session named by id: naming the pane would select its window, which
	// every client of the session would then show.
	stdin, exited, err := command.Converse(ctx, b.runner, stream.line, "tmux", utf8Flag, "-C", "attach-session", "-t", string(session), "-f", "ignore-size")
	if err != nil {
		cancel()
		return nil, err
	}
	stream.stdin = stdin
	go func() {
		err := <-exited
		stream.finish(err)
	}()
	if err := stream.Redraw(ctx); err != nil {
		cancel()
		return nil, err
	}
	return stream, nil
}

// terminal is one pane streamed through a control-mode client. line runs on
// the client's reader alone, which owns the parse state and calls out.
type terminal struct {
	backend *Backend
	pane    mux.PaneID
	out     func(mux.TerminalOutput)
	cancel  context.CancelFunc
	done    chan struct{}

	// fitting orders Fit and the replies it waits for, so a resize and the
	// unset that gives the size back are sent in the order they were asked.
	fitting sync.Mutex
	// mu guards writing commands and the replies they wait for, which tmux
	// answers in the order it was sent them.
	mu      sync.Mutex
	stdin   io.WriteCloser
	pending []func(reply []string, failed bool)
	ended   bool
	err     error
	// fitted is the window Fit sized, whose size goes back to its clients
	// when the stream ends. fits numbers the Fit calls, so a window's facts
	// answered after a later Fit, such as giving the size back, are dropped.
	fitted string
	fits   int

	// block is the reply being read, from its %begin; own when this client
	// sent its command, and end the %end or %error line that closes it.
	block *[]string
	own   bool
	end   string

	captured []string
	size     mux.Size
	attached bool
	// session is the one the client is attached to, whose output it hears.
	session mux.SessionID
}

func (t *terminal) Done() <-chan struct{} { return t.done }

func (t *terminal) Err() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.err
}

// close ends the stream at once: the pane closed, or tmux said it would end.
func (t *terminal) close() {
	t.mu.Lock()
	t.ended = true
	t.mu.Unlock()
	t.cancel()
}

// finish records why the client exited, which is no failure once the
// stream was ended on purpose or its context was.
func (t *terminal) finish(err error) {
	t.mu.Lock()
	if !t.ended && err != nil {
		t.err = err
	}
	t.ended = true
	t.mu.Unlock()
	t.cancel()
	t.fitting.Lock()
	_ = t.applyFit(context.Background(), "", 0, 0)
	t.fitting.Unlock()
	close(t.done)
}

// applyFit runs under fitting. Independent control clients can drain out of order;
// keep the backend lock until tmux has applied the corresponding window command.
func (t *terminal) applyFit(ctx context.Context, window string, width, height int) error {
	b := t.backend
	b.fitMu.Lock()
	defer b.fitMu.Unlock()
	if old := t.fitted; old != "" && old != window {
		t.fitted = ""
		b.fits[old]--
		if b.fits[old] == 0 {
			delete(b.fits, old)
			if _, err := b.run(ctx, "set-option", "-w", "-u", "-t", old, "window-size"); err != nil {
				return err
			}
		}
	}
	if window == "" {
		return nil
	}
	if _, err := b.run(ctx, "resize-window", "-t", window, "-x", strconv.Itoa(width), "-y", strconv.Itoa(height)); err != nil {
		return err
	}
	if t.fitted != window {
		if b.fits == nil {
			b.fits = make(map[string]int)
		}
		b.fits[window]++
		t.fitted = window
	}
	return nil
}

// Fit pins the pane's window at the size that gives the pane size, keeping
// the layout's proportions; resize-window makes the window's size manual.
func (t *terminal) Fit(ctx context.Context, size mux.Size) error {
	t.fitting.Lock()
	defer t.fitting.Unlock()
	t.fits++
	fit := t.fits
	if size == (mux.Size{}) {
		return t.applyFit(ctx, "", 0, 0)
	}
	return t.send(fmt.Sprintf("display-message -p -t %s '%s'", t.pane, windowFacts), func(reply []string, failed bool) {
		window, width, height, ok := windowFor(reply, size)
		t.fitting.Lock()
		defer t.fitting.Unlock()
		t.mu.Lock()
		ended := t.ended
		t.mu.Unlock()
		if !failed && ok && !ended && fit == t.fits {
			_ = t.applyFit(context.Background(), window, width, height)
		}
	})
}

// windowFacts reads what windowFor needs of a pane's window.
const windowFacts = "#{window_id} #{window_width} #{window_height} #{pane_width} #{pane_height}"

// windowFor is the window, and its size, that gives a pane in it size: the
// window grows by as much as the pane is smaller than it.
func windowFor(reply []string, size mux.Size) (string, int, int, bool) {
	if len(reply) != 1 {
		return "", 0, 0, false
	}
	fields := strings.Fields(reply[0])
	if len(fields) != 5 {
		return "", 0, 0, false
	}
	numbers := make([]int, 4)
	for index, field := range fields[1:] {
		number, err := strconv.Atoi(field)
		if err != nil || number <= 0 {
			return "", 0, 0, false
		}
		numbers[index] = number
	}
	width := (size.Width*numbers[0] + numbers[2]/2) / numbers[2]
	height := (size.Height*numbers[1] + numbers[3]/2) / numbers[3]
	return fields[0], max(width, 1), max(height, 1), true
}

// send writes one command line; each reply calls the next of then in turn.
func (t *terminal) send(line string, then ...func(reply []string, failed bool)) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.ended {
		return fmt.Errorf("pane %s: the stream has ended", t.pane)
	}
	t.pending = append(t.pending, then...)
	if _, err := io.WriteString(t.stdin, line+"\n"); err != nil {
		t.pending = t.pending[:len(t.pending)-len(then)]
		return err
	}
	return nil
}

func ignore([]string, bool) {}

// Input types data as hex bytes, which reach the pane exactly as given.
func (t *terminal) Input(_ context.Context, data []byte) error {
	// Copy mode would take the keys, and the stream never shows it.
	if err := t.send("copy-mode -q -t "+string(t.pane), ignore); err != nil {
		return err
	}
	for len(data) > 0 {
		chunk := data[:min(len(data), maxKeys)]
		data = data[len(chunk):]
		encoded := hex.EncodeToString(chunk)
		codes := make([]string, len(chunk))
		for index := range chunk {
			codes[index] = encoded[2*index : 2*index+2]
		}
		if err := t.send("send-keys -t "+string(t.pane)+" -H "+strings.Join(codes, " "), ignore); err != nil {
			return err
		}
	}
	return nil
}

// Redraw captures the screen and reads its cursor and modes in one command
// line, which tmux runs before it reads more output, so both replies hold the
// screen as it stood where they land among the output.
func (t *terminal) Redraw(context.Context) error {
	capture := fmt.Sprintf("capture-pane -p -e -N -t %s -S -%d", t.pane, scrollback)
	facts := fmt.Sprintf("display-message -p -t %s '%s'", t.pane, paneFacts)
	return t.send(capture+" ; "+facts, t.capturedScreen, t.drawScreen)
}

func (t *terminal) capturedScreen(reply []string, failed bool) {
	t.captured = nil
	if !failed {
		t.captured = reply
	}
}

func (t *terminal) drawScreen(reply []string, failed bool) {
	state, ok := paneStateOf(reply, t.pane)
	if failed || !ok || t.captured == nil {
		t.close()
		return
	}
	if state.session != t.session {
		// The pane moved, and this client would never hear what it prints.
		t.session, t.captured = state.session, nil
		if t.send("switch-client -t '"+string(state.session)+"'", ignore) != nil || t.Redraw(context.Background()) != nil {
			t.close()
		}
		return
	}
	size := mux.Size{Width: state.width, Height: state.height}
	t.size = size
	t.out(mux.TerminalOutput{Size: &size, Screen: screenOf(t.captured, state)})
	t.captured = nil
}

// check runs when the session's layout changed: a pane that is gone ends the
// stream, and one that changed size is drawn again at its new size.
func (t *terminal) check() {
	err := t.send(fmt.Sprintf("display-message -p -t %s '%s'", t.pane, paneFacts), func(reply []string, failed bool) {
		state, ok := paneStateOf(reply, t.pane)
		switch {
		case failed || !ok:
			t.close()
		case state.width != t.size.Width || state.height != t.size.Height:
			_ = t.Redraw(context.Background())
		}
	})
	if err != nil {
		t.close()
	}
}

// line reads one line the control-mode client wrote.
func (t *terminal) line(raw []byte) {
	text := string(raw)
	if t.block != nil {
		if text == "%end "+t.end || text == "%error "+t.end {
			t.answer(*t.block, strings.HasPrefix(text, "%error"))
			return
		}
		*t.block = append(*t.block, text)
		return
	}
	kind, rest, _ := strings.Cut(text, " ")
	switch kind {
	case "%begin":
		t.block, t.end = &[]string{}, rest
		// Its last field is 1 for a command this client sent, else 0, as
		// for the attach itself.
		t.own = strings.HasSuffix(rest, " 1")
	case "%output":
		pane, data, _ := strings.Cut(rest, " ")
		if pane == string(t.pane) {
			t.out(mux.TerminalOutput{Data: unescapeOutput(data)})
		}
	case "%session-changed":
		// The first is the attach; a later one moved this client off a
		// session that was destroyed.
		if t.attached {
			t.check()
		}
		t.attached = true
	case "%layout-change", "%window-close", "%unlinked-window-close":
		t.check()
	case "%exit":
		t.close()
	}
}

// answer hands a reply to the command that waits for it.
func (t *terminal) answer(reply []string, failed bool) {
	own := t.own
	t.block, t.own, t.end = nil, false, ""
	if !own {
		return
	}
	t.mu.Lock()
	if len(t.pending) == 0 {
		t.mu.Unlock()
		return
	}
	then := t.pending[0]
	t.pending = t.pending[1:]
	t.mu.Unlock()
	then(reply, failed)
}

// unescapeOutput reverses control mode's escaping of %output, which writes
// each byte below a space, and the backslash, as a backslash and three
// octal digits.
func unescapeOutput(text string) []byte {
	data := make([]byte, 0, len(text))
	for index := 0; index < len(text); index++ {
		if text[index] == '\\' && index+3 < len(text) && isOctal(text[index+1:index+4]) {
			code, _ := strconv.ParseUint(text[index+1:index+4], 8, 8)
			data = append(data, byte(code))
			index += 3
			continue
		}
		data = append(data, text[index])
	}
	return data
}

func isOctal(digits string) bool {
	for _, digit := range []byte(digits) {
		if digit < '0' || digit > '7' {
			return false
		}
	}
	return len(digits) == 3
}

// paneState is what paneFacts reads.
type paneState struct {
	width, height, x, y     int
	alternate, cursorShown  bool
	keypadCursor, keypad    bool
	scrollTop, scrollBottom int
	mouse                   [3]bool
	mouseSGR                bool
	session                 mux.SessionID
}

// paneStateOf parses the reply to paneFacts, which is for another pane, or
// malformed, when pane is gone.
func paneStateOf(reply []string, pane mux.PaneID) (paneState, bool) {
	if len(reply) != 1 {
		return paneState{}, false
	}
	fields := strings.Fields(reply[0])
	if len(fields) != 16 || fields[0] != string(pane) {
		return paneState{}, false
	}
	numbers := make([]int, 0, 14)
	for _, field := range fields[1:15] {
		number, err := strconv.Atoi(field)
		if err != nil {
			return paneState{}, false
		}
		numbers = append(numbers, number)
	}
	on := func(index int) bool { return numbers[index] == 1 }
	return paneState{
		width: numbers[0], height: numbers[1], x: numbers[2], y: numbers[3],
		alternate: on(4), cursorShown: on(5), keypadCursor: on(6), keypad: on(7),
		scrollTop: numbers[8], scrollBottom: numbers[9],
		mouse: [3]bool{on(10), on(11), on(12)}, mouseSGR: on(13), session: mux.SessionID(fields[15]),
	}, true
}

// screenOf draws captured lines, the scrollback then the screen, onto a
// terminal of any prior state, and leaves its cursor and modes as the pane's.
func screenOf(lines []string, state paneState) []byte {
	var screen bytes.Buffer
	screen.WriteString(mux.ScreenReset)
	if state.alternate {
		screen.WriteString("\x1b[?1049h\x1b[H\x1b[2J")
	}
	for index, line := range lines {
		if index > 0 {
			screen.WriteString("\r\n")
		}
		screen.WriteString(line)
		screen.WriteString("\x1b[0m")
	}
	if state.scrollTop != 0 || state.scrollBottom != state.height-1 {
		fmt.Fprintf(&screen, "\x1b[%d;%dr", state.scrollTop+1, state.scrollBottom+1)
	}
	fmt.Fprintf(&screen, "\x1b[%d;%dH", state.y+1, state.x+1)
	// DECSTR leaves mouse tracking as it was, so every mode is set either way.
	modes := []struct {
		on   bool
		code int
	}{
		{state.keypadCursor, 1}, {state.cursorShown, 25},
		{state.mouse[0], 1000}, {state.mouse[1], 1002}, {state.mouse[2], 1003}, {state.mouseSGR, 1006},
	}
	for _, mode := range modes {
		fmt.Fprintf(&screen, "\x1b[?%d%s", mode.code, map[bool]string{true: "h", false: "l"}[mode.on])
	}
	if state.keypad {
		screen.WriteString("\x1b=")
	} else {
		screen.WriteString("\x1b>")
	}
	return screen.Bytes()
}
