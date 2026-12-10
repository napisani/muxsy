package agents

import (
	"bytes"
	"io"
	"strings"
	"time"
	"unicode/utf8"
)

// key is one key, or one paste, read from the terminal.
type key struct {
	// name is enter, backspace, escape, ctrl+c, ctrl+u, a digit, or text;
	// text is what text and a paste insert.
	name string
	text string
}

// escapeWait is how long an Escape waits for the rest of a sequence; tmux
// sends a sequence's bytes together.
const escapeWait = 30 * time.Millisecond

const (
	pasteStart = "\x1b[200~"
	pasteEnd   = "\x1b[201~"
)

// readKeys decodes the terminal's input into keys until it closes.
func readKeys(input io.Reader, keys chan<- key) {
	defer close(keys)
	chunks := make(chan []byte)
	go func() {
		defer close(chunks)
		buffer := make([]byte, 4096)
		for {
			n, err := input.Read(buffer)
			if n > 0 {
				chunks <- append([]byte(nil), buffer[:n]...)
			}
			if err != nil {
				return
			}
		}
	}()
	var pending []byte
	for {
		if len(pending) == 0 {
			chunk, ok := <-chunks
			if !ok {
				return
			}
			pending = chunk
		}
		// An Escape alone, or the start of a sequence still arriving.
		if pending[0] == 0x1b && len(pending) < len(pasteStart) && !bytes.HasPrefix(pending, []byte("\x1b[")) {
			select {
			case chunk, ok := <-chunks:
				if !ok {
					return
				}
				pending = append(pending, chunk...)
				continue
			case <-time.After(escapeWait):
				if len(pending) == 1 {
					keys <- key{name: "escape"}
					pending = nil
					continue
				}
			}
		}
		// A paste runs to its end marker, which may arrive later.
		if bytes.HasPrefix(pending, []byte(pasteStart)) {
			end := bytes.Index(pending, []byte(pasteEnd))
			for end < 0 {
				chunk, ok := <-chunks
				if !ok {
					return
				}
				pending = append(pending, chunk...)
				end = bytes.Index(pending, []byte(pasteEnd))
			}
			keys <- key{name: "text", text: strings.ReplaceAll(string(pending[len(pasteStart):end]), "\r", "\n")}
			pending = pending[end+len(pasteEnd):]
			continue
		}
		var k key
		k, pending = decode(pending)
		if k.name != "" {
			keys <- k
		}
	}
}

// decode reads one key from the front of input, returning the rest.
func decode(input []byte) (key, []byte) {
	switch input[0] {
	case '\r', '\n':
		return key{name: "enter"}, input[1:]
	case 0x7f, 0x08:
		return key{name: "backspace"}, input[1:]
	case 0x03:
		return key{name: "ctrl+c"}, input[1:]
	case 0x04:
		return key{name: "ctrl+d"}, input[1:]
	case 0x15:
		return key{name: "ctrl+u"}, input[1:]
	case 0x1b:
		// Up and Down, which a dialog reads, as CSI or, in a terminal's
		// application mode, SS3; any other sequence is ignored: CSI to its
		// final byte, or an Alt-modified key.
		if len(input) > 2 && (input[1] == '[' || input[1] == 'O') {
			switch input[2] {
			case 'A':
				return key{name: "up"}, input[3:]
			case 'B':
				return key{name: "down"}, input[3:]
			}
		}
		if len(input) > 1 && input[1] == '[' {
			for index := 2; index < len(input); index++ {
				if input[index] >= 0x40 && input[index] <= 0x7e {
					return key{}, input[index+1:]
				}
			}
			return key{}, nil
		}
		if len(input) > 1 {
			return key{}, input[2:]
		}
		return key{name: "escape"}, nil
	}
	if input[0] < 0x20 {
		return key{}, input[1:]
	}
	r, size := utf8.DecodeRune(input)
	if r >= '0' && r <= '9' {
		return key{name: string(r), text: string(r)}, input[size:]
	}
	return key{name: "text", text: string(r)}, input[size:]
}
