package agents

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

// ErrNoTranscript reports an agent whose session file muxsy does not know or
// cannot read.
var ErrNoTranscript = errors.New("the agent's session file is unknown")

// ReadTranscript calls line with each line of the session file at path.
func ReadTranscript(path string, line func([]byte)) error {
	if path == "" {
		return ErrNoTranscript
	}
	file, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrNoTranscript, err)
	}
	defer file.Close()
	return ScanTranscript(file, line)
}

// ScanTranscript calls line for each record in an already opened transcript.
func ScanTranscript(input io.Reader, line func([]byte)) error {
	lines := bufio.NewScanner(input)
	lines.Buffer(make([]byte, 1<<20), 64<<20)
	for lines.Scan() {
		line(lines.Bytes())
	}
	return lines.Err()
}

// messageLine is a session file line holding a message of content blocks.
type messageLine struct {
	Type      string `json:"type"`
	Sidechain bool   `json:"isSidechain"`
	Message   struct {
		Role    string          `json:"role"`
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

type block struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// MessageReply is the latest turn's answer from a session file of messages
// made of content blocks, as Claude's and Pi's are: the text the assistant
// wrote after its last tool call or prompt. holdsMessage says which line
// types carry a message.
func MessageReply(path string, holdsMessage func(lineType string) bool) (string, error) {
	var reply []string
	err := ReadTranscript(path, func(data []byte) {
		var line messageLine
		if json.Unmarshal(data, &line) != nil || line.Sidechain || !holdsMessage(line.Type) {
			return
		}
		var blocks []block
		if json.Unmarshal(line.Message.Content, &blocks) != nil || line.Message.Role != "assistant" {
			// A plain string is a prompt typed by a person.
			reply = nil
			return
		}
		for _, content := range blocks {
			switch content.Type {
			case "text":
				if text := strings.TrimSpace(content.Text); text != "" {
					reply = append(reply, text)
				}
			case "tool_use", "toolCall":
				reply = nil
			}
		}
	})
	if err != nil {
		return "", err
	}
	return strings.Join(reply, "\n\n"), nil
}
