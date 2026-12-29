package rex

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"sync"

	"github.com/coder/websocket"
	"github.com/napisani/muxsy/internal/mux"
)

var _ mux.Terminals = (*Backend)(nil)

// A terminal streams over Rex's own API, which the rex executable has no
// command for: a control connection that attaches to the block's session and
// types into it, and a data connection that carries the block's output.
const (
	controlProtocol  = "rex.control.v1"
	terminalProtocol = "rex.data.terminal.v1"
	// apiRevision is the revision of Rex's API these messages are shaped for.
	apiRevision = 24
	// maxRexMessage is Rex's own limit on a control message, and above its
	// largest data message.
	maxRexMessage = 1 << 20
	// maxScreen bounds one format reply, under Rex's limit once encoded.
	maxScreen = 900_000
)

// The data connection's handshake (Rex's API, "Data Connections").
const (
	dataHello   = 0x01
	dataWelcome = 0x81
	dataReject  = 0x82
	welcomeSize = 32
	// blockClosed is the data connection's close status for a closed block.
	blockClosed = 4000
)

// OpenTerminal attaches a control connection to the block's session, opens
// the block's terminal stream, and draws its screen once the stream gives
// its size. Rex starts a stream with a snapshot in a binary format only its
// own terminals read, so the screen comes from format instead.
func (b *Backend) OpenTerminal(ctx context.Context, _ mux.SessionID, pane mux.PaneID, out func(mux.TerminalOutput)) (mux.Terminal, error) {
	socket, err := b.socket(ctx)
	if err != nil {
		return nil, err
	}
	session, err := b.targetSession(ctx, "block", string(pane))
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	stream, err := openStream(ctx, cancel, socket, session, string(pane), out)
	if err != nil {
		cancel()
		return nil, err
	}
	return stream, nil
}

// socket is the path of the unix socket the Rex server listens on.
func (b *Backend) socket(ctx context.Context) (string, error) {
	output, err := b.run(ctx, false, "server", "status", "--json")
	if err != nil {
		return "", err
	}
	var status struct {
		Endpoint string `json:"endpoint"`
	}
	if err := json.Unmarshal(output, &status); err != nil {
		return "", fmt.Errorf("read the Rex server's status: %w", err)
	}
	endpoint, err := url.Parse(status.Endpoint)
	if err != nil || endpoint.Scheme != "unix" {
		return "", fmt.Errorf("the Rex server at %q is not on a unix socket, which terminals stream through", status.Endpoint)
	}
	return endpoint.Path, nil
}

func unixClient(socket string) *http.Client {
	return &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", socket)
	}}}
}

// stream is one block's terminal. outMu keeps outputs in order: a redraw
// holds it while it reads the screen, which pauses the output behind it.
type stream struct {
	control       *control
	data          *websocket.Conn
	session, pane string
	out           func(mux.TerminalOutput)
	cancel        context.CancelFunc
	done          chan struct{}

	outMu sync.Mutex
	size  mux.Size

	mu  sync.Mutex
	err error
}

// blockCall names a block and the arguments of one of its methods.
//
// CONTRACT: Rex's block methods each take their own arguments under args.
type blockCall struct {
	SessionID string `json:"session_id"`
	BlockID   string `json:"block_id"`
	Args      any    `json:"args"`
}

// openStream starts the reader only once the stream is whole: a connection
// that closes at once ends the stream through cancel.
func openStream(ctx context.Context, cancel context.CancelFunc, socket, session, pane string, out func(mux.TerminalOutput)) (*stream, error) {
	ctl, err := dialControl(ctx, socket)
	if err != nil {
		return nil, err
	}
	if err := ctl.call(ctx, "session.attach", struct {
		SessionID string `json:"session_id"`
	}{session}, nil); err != nil {
		ctl.close()
		return nil, err
	}
	var ticket struct {
		Ticket string `json:"ticket"`
	}
	connect := struct {
		SessionID   string `json:"session_id"`
		BlockID     string `json:"block_id"`
		DataRefID   string `json:"data_ref_id"`
		Subprotocol string `json:"subprotocol"`
	}{session, pane, "terminal", terminalProtocol}
	if err := ctl.call(ctx, "data.connect", connect, &ticket); err != nil {
		ctl.close()
		return nil, err
	}
	data, nonce, err := dialData(ctx, socket, ticket.Ticket)
	if err != nil {
		ctl.close()
		return nil, err
	}
	s := &stream{control: ctl, data: data, session: session, pane: pane, out: out, cancel: cancel, done: make(chan struct{})}
	go s.read(ctx, nonce)
	return s, nil
}

// dialData opens the data connection with a ticket, and returns it with the
// nonce that marks Rex's own messages in the stream.
func dialData(ctx context.Context, socket, ticket string) (*websocket.Conn, uint64, error) {
	key, err := base64.RawURLEncoding.DecodeString(ticket)
	if err != nil {
		return nil, 0, fmt.Errorf("read the Rex data ticket: %w", err)
	}
	conn, _, err := websocket.Dial(ctx, "ws://rex/api/data", &websocket.DialOptions{HTTPClient: unixClient(socket), Subprotocols: []string{terminalProtocol}})
	if err != nil {
		return nil, 0, fmt.Errorf("open the Rex data connection: %w", err)
	}
	conn.SetReadLimit(maxRexMessage)
	if err := conn.Write(ctx, websocket.MessageBinary, append([]byte{dataHello}, key...)); err != nil {
		conn.CloseNow()
		return nil, 0, err
	}
	_, answer, err := conn.Read(ctx)
	if err != nil {
		conn.CloseNow()
		return nil, 0, err
	}
	if len(answer) == 2 && answer[0] == dataReject {
		conn.CloseNow()
		return nil, 0, fmt.Errorf("the Rex server refused the data connection, reason %#02x", answer[1])
	}
	if len(answer) != welcomeSize || answer[0] != dataWelcome {
		conn.CloseNow()
		return nil, 0, fmt.Errorf("the Rex data connection opened with %d bytes, not a welcome", len(answer))
	}
	return conn, binary.LittleEndian.Uint64(answer[24:32]), nil
}

// rexMessage is one of Rex's own messages in a terminal stream.
type rexMessage struct {
	Type string `json:"type"`
	Cols int    `json:"cols"`
	Rows int    `json:"rows"`
}

// read follows the stream until it ends. What comes before the first resize
// is the snapshot, which is dropped.
func (s *stream) read(ctx context.Context, nonce uint64) {
	scanner := apcScanner{marker: []byte("\x1b_rex1;" + strconv.FormatUint(nonce, 10) + ";")}
	live := false
	for {
		_, chunk, err := s.data.Read(ctx)
		if err != nil {
			s.finish(ctx, err)
			return
		}
		for _, part := range scanner.feed(chunk) {
			if part.message == nil {
				if live {
					s.emit(mux.TerminalOutput{Data: part.data})
				}
				continue
			}
			var message rexMessage
			if json.Unmarshal(part.message, &message) != nil || message.Type != "resize" {
				continue
			}
			live = true
			if err := s.resized(ctx, mux.Size{Width: message.Cols, Height: message.Rows}); err != nil {
				s.finish(ctx, err)
				return
			}
		}
	}
}

func (s *stream) resized(ctx context.Context, size mux.Size) error {
	s.outMu.Lock()
	changed := size != s.size
	s.size = size
	s.outMu.Unlock()
	if !changed {
		return nil
	}
	return s.Redraw(ctx)
}

func (s *stream) emit(output mux.TerminalOutput) {
	s.outMu.Lock()
	defer s.outMu.Unlock()
	s.out(output)
}

// finish ends the stream: a closed block, a stream Rex ended and a context
// that ended are no failures.
func (s *stream) finish(ctx context.Context, err error) {
	status := websocket.CloseStatus(err)
	s.mu.Lock()
	if ctx.Err() == nil && status != blockClosed && status != websocket.StatusNormalClosure {
		s.err = err
	}
	s.mu.Unlock()
	s.cancel()
	s.data.CloseNow()
	s.control.close()
	close(s.done)
}

func (s *stream) Done() <-chan struct{} { return s.done }

func (s *stream) Err() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.err
}

// Input types data as the user would, keys' escape sequences included.
func (s *stream) Input(ctx context.Context, data []byte) error {
	return s.control.call(ctx, terminal+".write", blockCall{s.session, s.pane, struct {
		Data string `json:"data"`
	}{string(data)}}, nil)
}

// Fit asks Rex for the size, which it applies only while no app owns the
// block; the app that shows it keeps its own size. A zero size asks nothing.
func (s *stream) Fit(ctx context.Context, size mux.Size) error {
	if size == (mux.Size{}) {
		return nil
	}
	return s.control.call(ctx, terminal+".resize", blockCall{s.session, s.pane, struct {
		Columns int `json:"columns"`
		Rows    int `json:"rows"`
	}{size.Width, size.Height}}, nil)
}

// Redraw reads the screen with its scrollback, cursor and modes. Output that
// Rex sends while it reads is drawn after it, and may repeat what it holds.
func (s *stream) Redraw(ctx context.Context) error {
	s.outMu.Lock()
	defer s.outMu.Unlock()
	if s.size == (mux.Size{}) {
		// The first resize draws the first screen.
		return nil
	}
	screen, err := s.screen(ctx)
	if err != nil {
		return err
	}
	size := s.size
	s.out(mux.TerminalOutput{Size: &size, Screen: append([]byte(mux.ScreenReset), screen...)})
	return nil
}

// formatArgs asks format for escape sequences that redraw the screen on a
// reset terminal: its modes, then its text, then its cursor.
type formatArgs struct {
	Format          string `json:"format"`
	Cursor          bool   `json:"extra_cursor"`
	Modes           bool   `json:"extra_modes"`
	ScrollingRegion bool   `json:"extra_scrolling_region"`
	Charsets        bool   `json:"extra_charsets"`
	MaxBytes        int    `json:"max_bytes"`
}

// screen reads format's result, in parts when it is too large for one reply.
func (s *stream) screen(ctx context.Context) ([]byte, error) {
	var first struct {
		Content string `json:"content"`
		ID      int    `json:"id"`
	}
	args := formatArgs{Format: "vt", Cursor: true, Modes: true, ScrollingRegion: true, Charsets: true, MaxBytes: maxScreen}
	if err := s.control.call(ctx, terminal+".format", blockCall{s.session, s.pane, args}, &first); err != nil {
		return nil, err
	}
	screen := []byte(first.Content)
	for first.ID != 0 {
		var part struct {
			Data string `json:"data"`
			EOF  bool   `json:"eof"`
		}
		read := struct {
			ID       int `json:"id"`
			Offset   int `json:"offset"`
			MaxBytes int `json:"max_bytes"`
		}{first.ID, len(screen), maxScreen}
		if err := s.control.call(ctx, terminal+".blob_read", blockCall{s.session, s.pane, read}, &part); err != nil {
			return nil, err
		}
		screen = append(screen, part.Data...)
		if part.EOF || part.Data == "" {
			break
		}
	}
	return screen, nil
}

// apcScanner splits a stream into the program's output and Rex's messages,
// each ESC _ rex1;<nonce>;<json> ESC \. One with another nonce is the
// program's own output. A message may be split across reads.
type apcScanner struct {
	marker  []byte
	pending []byte
}

// maxPending bounds an unfinished message, past which it is output after all.
const maxPending = 1 << 20

type streamPart struct {
	data    []byte
	message []byte
}

func (s *apcScanner) feed(chunk []byte) []streamPart {
	buffer := append(s.pending, chunk...)
	s.pending = nil
	var parts []streamPart
	for len(buffer) > 0 {
		start := bytes.Index(buffer, s.marker)
		if start < 0 {
			keep := partialSuffix(buffer, s.marker)
			parts = appendData(parts, buffer[:len(buffer)-keep])
			s.pending = bytes.Clone(buffer[len(buffer)-keep:])
			break
		}
		parts = appendData(parts, buffer[:start])
		end := bytes.Index(buffer[start+len(s.marker):], []byte("\x1b\\"))
		if end < 0 {
			if len(buffer)-start > maxPending {
				parts = appendData(parts, buffer[start:])
				break
			}
			s.pending = bytes.Clone(buffer[start:])
			break
		}
		body := buffer[start+len(s.marker) : start+len(s.marker)+end]
		parts = append(parts, streamPart{message: bytes.Clone(body)})
		buffer = buffer[start+len(s.marker)+end+2:]
	}
	return parts
}

func appendData(parts []streamPart, data []byte) []streamPart {
	if len(data) == 0 {
		return parts
	}
	return append(parts, streamPart{data: bytes.Clone(data)})
}

// partialSuffix is the length of the longest end of buffer that begins marker.
func partialSuffix(buffer, marker []byte) int {
	for length := min(len(buffer), len(marker)-1); length > 0; length-- {
		if bytes.HasPrefix(marker, buffer[len(buffer)-length:]) {
			return length
		}
	}
	return 0
}

// control is a connection to the Rex server's control API: requests matched
// to their responses by id. Events are dropped.
type control struct {
	conn *websocket.Conn

	mu      sync.Mutex
	next    int
	waiting map[string]chan controlResponse
	err     error
}

type controlResponse struct {
	Type    string          `json:"type"`
	ID      string          `json:"id"`
	Payload json.RawMessage `json:"payload"`
	Error   *struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func dialControl(ctx context.Context, socket string) (*control, error) {
	conn, _, err := websocket.Dial(ctx, "ws://rex/api/control", &websocket.DialOptions{HTTPClient: unixClient(socket), Subprotocols: []string{controlProtocol}})
	if err != nil {
		return nil, fmt.Errorf("open the Rex control connection: %w", err)
	}
	conn.SetReadLimit(maxRexMessage)
	type clientInfo struct {
		Kind string `json:"kind"`
		Name string `json:"name"`
	}
	// Its kind keeps muxsy's own connection out of the apps it switches.
	hello := struct {
		Type        string     `json:"type"`
		APIRevision int        `json:"api_revision"`
		APIMin      int        `json:"api_min_revision"`
		Client      clientInfo `json:"client"`
	}{"hello", apiRevision, apiRevision, clientInfo{"other", "muxsy"}}
	encoded, err := json.Marshal(hello)
	if err != nil {
		conn.CloseNow()
		return nil, err
	}
	if err := conn.Write(ctx, websocket.MessageText, encoded); err != nil {
		conn.CloseNow()
		return nil, err
	}
	_, answer, err := conn.Read(ctx)
	var welcome struct {
		Type     string `json:"type"`
		Protocol string `json:"protocol"`
	}
	if err != nil || json.Unmarshal(answer, &welcome) != nil || welcome.Type != "welcome" || welcome.Protocol != controlProtocol {
		conn.CloseNow()
		return nil, fmt.Errorf("the Rex server did not welcome muxsy's control connection: %v", err)
	}
	c := &control{conn: conn, waiting: make(map[string]chan controlResponse)}
	go c.read()
	return c, nil
}

func (c *control) read() {
	for {
		_, message, err := c.conn.Read(context.Background())
		if err != nil {
			c.mu.Lock()
			c.err = err
			for id, waiter := range c.waiting {
				close(waiter)
				delete(c.waiting, id)
			}
			c.mu.Unlock()
			return
		}
		var response controlResponse
		if json.Unmarshal(message, &response) != nil || response.Type != "response" {
			continue
		}
		c.mu.Lock()
		waiter := c.waiting[response.ID]
		delete(c.waiting, response.ID)
		c.mu.Unlock()
		if waiter != nil {
			waiter <- response
		}
	}
}

var errControlClosed = errors.New("the Rex control connection closed")

// call sends one request and decodes its payload into result, unless nil.
//
// CONTRACT: encoding/json's Marshal and Unmarshal take payload and result as any.
func (c *control) call(ctx context.Context, method string, payload, result any) error {
	c.mu.Lock()
	if c.err != nil {
		c.mu.Unlock()
		return errControlClosed
	}
	c.next++
	id := strconv.Itoa(c.next)
	waiter := make(chan controlResponse, 1)
	c.waiting[id] = waiter
	c.mu.Unlock()
	request := struct {
		Type    string `json:"type"`
		ID      string `json:"id"`
		Method  string `json:"method"`
		Payload any    `json:"payload"`
	}{"request", id, method, payload}
	encoded, err := json.Marshal(request)
	if err == nil {
		err = c.conn.Write(ctx, websocket.MessageText, encoded)
	}
	if err != nil {
		c.mu.Lock()
		delete(c.waiting, id)
		c.mu.Unlock()
		return err
	}
	select {
	case <-ctx.Done():
		c.mu.Lock()
		delete(c.waiting, id)
		c.mu.Unlock()
		return ctx.Err()
	case response, ok := <-waiter:
		if !ok {
			return errControlClosed
		}
		if response.Error != nil {
			return fmt.Errorf("%s: %s (%s)", method, response.Error.Message, response.Error.Code)
		}
		if result == nil {
			return nil
		}
		return json.Unmarshal(response.Payload, result)
	}
}

func (c *control) close() {
	_ = c.conn.Close(websocket.StatusNormalClosure, "")
}
