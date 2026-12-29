package daemon

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"sync"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/pace"
)

const (
	// ringSize is how many events a subscriber can resume across; past it,
	// it gets a fresh snapshot.
	ringSize = 1024
	// subscriberBuffer is how far one subscriber may fall behind before it is
	// dropped and must resume.
	subscriberBuffer = 256
	// debounce gathers the burst of hooks one change fires into one refresh.
	debounce = 50 * time.Millisecond
)

// DefaultPollInterval catches what no hook reports, such as a pane's
// directory or command.
var DefaultPollInterval = pace.Of(5 * time.Second)

// hub numbers the changes between the SessionLists the daemon publishes and
// hands them to subscribers.
type hub struct {
	// generation tells this daemon's numbering from an earlier daemon's,
	// which also started at one.
	generation  string
	mu          sync.Mutex
	seq         uint64
	ring        []api.Event
	current     api.SessionList
	subscribers map[chan api.Event]struct{}
}

func newHub() *hub {
	return &hub{generation: newGeneration(), subscribers: make(map[chan api.Event]struct{})}
}

func newGeneration() string {
	random := make([]byte, 8)
	_, _ = rand.Read(random)
	return hex.EncodeToString(random)
}

// publish makes list current and numbers and sends the events that led to
// it. A subscriber too far behind to take one is dropped.
func (h *hub) publish(list api.SessionList, events []api.Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.current = list
	h.append(events)
}

// holding is the local session last published that shows pane, and that pane.
func (h *hub) holding(pane string) (api.Session, api.Pane, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, session := range h.current.All {
		if session.Host != api.LocalHost {
			continue
		}
		for _, window := range session.Windows {
			for _, held := range window.Panes {
				if held.ID == pane {
					return session, held, true
				}
			}
		}
	}
	return api.Session{}, api.Pane{}, false
}

// append numbers events, keeps them for resuming and sends them; the caller
// holds mu.
func (h *hub) append(events []api.Event) {
	for _, event := range events {
		h.seq++
		event.Seq = h.seq
		h.ring = append(h.ring, event)
		if len(h.ring) > ringSize {
			h.ring = h.ring[len(h.ring)-ringSize:]
		}
		for subscriber := range h.subscribers {
			select {
			case subscriber <- event:
			default:
				delete(h.subscribers, subscriber)
				close(subscriber)
			}
		}
	}
}

// notify numbers and sends events that change nothing in this host's own
// list: other hosts', and notices such as automation.changed.
func (h *hub) notify(events []api.Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.append(events)
}

// subscribe registers a subscriber before reading the state it reports, so
// no event falls between the two; events up to the result's Seq are also
// sent on the channel, for the caller to skip.
func (h *hub) subscribe(after uint64, generation string) (api.SubscribeResult, chan api.Event) {
	h.mu.Lock()
	events := make(chan api.Event, subscriberBuffer)
	h.subscribers[events] = struct{}{}
	result := api.SubscribeResult{Seq: h.seq, Generation: h.generation}
	list := h.current
	oldest := h.seq - uint64(len(h.ring)) + 1
	if generation == h.generation && after > 0 && after <= h.seq && after+1 >= oldest {
		result.Events = append([]api.Event{}, h.ring[after+1-oldest:]...)
	}
	h.mu.Unlock()

	if result.Events == nil || !replayFits(result.Events) {
		result.Events = nil
		result.List = &list
	}
	return result, events
}

// The response must fit in a single message, including its JSON-RPC envelope.
// Measure outside the hub lock and stop before building an oversized reply.
func replayFits(events []api.Event) bool {
	remaining := api.MaxMessageBytes - 1024
	for _, event := range events {
		encoded, err := json.Marshal(event)
		remaining -= len(encoded) + 1
		if err != nil || remaining < 0 {
			return false
		}
	}
	return true
}

func (h *hub) unsubscribe(events chan api.Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, ok := h.subscribers[events]; ok {
		delete(h.subscribers, events)
		close(events)
	}
}

// refresher keeps the published SessionList current: at once when told of a
// change, and on a poll for changes nothing reports.
type refresher struct {
	trigger  chan struct{}
	interval func() time.Duration
	refresh  func()
	// poll runs before each polled refresh.
	poll func(context.Context)
}

// Trigger asks for a refresh soon; triggers that arrive together share one.
func (r *refresher) Trigger() {
	select {
	case r.trigger <- struct{}{}:
	default:
	}
}

func (r *refresher) run(ctx context.Context) {
	poll := time.NewTimer(r.interval())
	defer poll.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-r.trigger:
			select {
			case <-ctx.Done():
				return
			case <-time.After(debounce):
			}
			select {
			case <-r.trigger:
			default:
			}
		case <-poll.C:
			r.poll(ctx)
		}
		r.refresh()
		poll.Reset(r.interval())
	}
}
