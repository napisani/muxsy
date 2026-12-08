package rex

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/napisani/muxsy/internal/command"
	"github.com/napisani/muxsy/internal/mux"
)

// changes are the events that change what a snapshot reads, whether the
// server sends one by itself or wrapped as a session's. A snapshot attaching
// to each session raises client events, so those are left out, or each
// refresh would set off the next.
var changes = map[string]bool{
	"session_created": true, "session_destroyed": true, "session_label_changed": true,
	"window_created": true, "window_closed": true, "window_label_changed": true, "active_window_changed": true,
	"block_created": true, "block_closed": true, "session_view_changed": true,
}

// terminalChanges are a terminal's events that change what a snapshot reads:
// the program running, its directory, and its exit.
var terminalChanges = map[string]bool{"child_exited": true, "pwd_changed": true, "process_changed": true}

// event is one line of rex events --json, with a session's event and a
// block's event inside it.
type event struct {
	Type    string `json:"type"`
	Payload struct {
		Event *struct {
			Type    string `json:"type"`
			Payload struct {
				CreatorName string `json:"creator_name"`
				Name        string `json:"name"`
			} `json:"payload"`
		} `json:"event"`
	} `json:"payload"`
}

func (e event) changes() bool {
	inner := e.Payload.Event
	switch {
	case e.Type != "session_event":
		return changes[e.Type]
	case inner == nil:
		return false
	case inner.Type == "block_event":
		return inner.Payload.CreatorName == terminal && terminalChanges[inner.Payload.Name]
	}
	return changes[inner.Type]
}

// reconnectPause is how long Notify waits to follow the server's events again
// after the stream ends while the server may still run.
const reconnectPause = 2 * time.Second

// Notify follows the server's events and calls change's Func after each that
// changes a snapshot, and each time it starts following, since a change may
// have gone unseen while it did not. A stream that ends is followed again
// until remove.
func (b *Backend) Notify(ctx context.Context, change mux.Change) (func(context.Context) error, error) {
	if change.Func == nil {
		return nil, errors.New("notify: rex calls back, and change has no Func")
	}
	args := []string{"--autostart=false"}
	if b.server != "" {
		args = append(args, "-S", b.server)
	}
	args = append(args, "events", "--all", "--json")
	onLine := func(line []byte) {
		var read event
		if json.Unmarshal(line, &read) == nil && read.changes() {
			change.Func()
		}
	}
	// The stream outlives the call that starts it, until remove.
	streaming, stop := context.WithCancel(context.WithoutCancel(ctx))
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			change.Func()
			if exited, err := command.Lines(streaming, onLine, b.rex, args...); err == nil {
				<-exited
			}
			select {
			case <-streaming.Done():
				return
			case <-time.After(reconnectPause):
			}
		}
	}()
	return func(ctx context.Context) error {
		stop()
		select {
		case <-done:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}, nil
}
