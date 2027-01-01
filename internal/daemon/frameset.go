package daemon

import (
	"context"
	"crypto/rand"
	"slices"
	"sync"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/pace"
)

var (
	// frameHold is how long a browser's attend waits for something to do.
	frameHold = pace.Of(20 * time.Second)
	// frameGrace keeps a frame listed between two attends, and no longer once
	// its browser is gone.
	frameGrace = pace.Of(3 * time.Second)
)

// widgetFrame is one browser frame showing a widget. A browser holds an
// attend for it, which is both how the daemon knows the frame is open and
// how it hands the frame code to run.
type widgetFrame struct {
	api.WidgetFrame
	widget  string
	session widgetSession
	held    int
	left    time.Time
	work    chan api.WidgetAttention
	// gone is closed when its browser says the frame was closed.
	gone chan struct{}
}

// frameSet is the frames browsers have open, and what brings code to one and
// its answer back: a browser attends for each frame it shows, an agent's code
// is run in one, and the browser answers. None of it is saved: a browser that
// is still there attends again. The zero value is ready to use.
type frameSet struct {
	mu     sync.Mutex
	frames map[string]*widgetFrame
	calls  map[string]chan api.WidgetRan
	// dropped are frames their browsers closed, kept for a while because an
	// attend sent just before may arrive after.
	dropped map[string]time.Time
	closed  chan struct{}
}

// readyLocked makes the zero frameSet usable.
func (f *frameSet) readyLocked() {
	if f.closed == nil {
		f.frames, f.calls, f.dropped, f.closed = map[string]*widgetFrame{}, map[string]chan api.WidgetRan{}, map[string]time.Time{}, make(chan struct{})
	}
}

// close ends every attend, so a stopping daemon does not wait for them.
func (f *frameSet) close() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.readyLocked()
	select {
	case <-f.closed:
	default:
		close(f.closed)
	}
}

// enter counts one attend for the frame p names, and answers the frame with
// the channel that closes when the daemon stops. A frame its browser closed
// has none.
func (f *frameSet) enter(p api.WidgetAttendParams, e widgetEntry, by string) (*widgetFrame, <-chan struct{}) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.readyLocked()
	if _, gone := f.dropped[p.Frame]; gone {
		return nil, nil
	}
	frame, ok := f.frames[p.Frame]
	if !ok || frame.widget != e.ID || frame.session != e.Session {
		frame = &widgetFrame{widget: e.ID, session: e.Session, work: make(chan api.WidgetAttention), gone: make(chan struct{}), WidgetFrame: api.WidgetFrame{Frame: p.Frame, Since: time.Now()}}
		f.frames[p.Frame] = frame
	}
	frame.By, frame.Revision, frame.Width, frame.Height, frame.Visible = by, p.Revision, p.Width, p.Height, p.Visible
	frame.held++
	return frame, f.closed
}

// drop forgets the frame a browser closed, and ends the attend held for it.
func (f *frameSet) drop(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.readyLocked()
	for dropped, at := range f.dropped {
		if time.Since(at) > 2*frameHold {
			delete(f.dropped, dropped)
		}
	}
	f.dropped[id] = time.Now()
	if frame, ok := f.frames[id]; ok {
		close(frame.gone)
		delete(f.frames, id)
	}
}

func (f *frameSet) leave(frame *widgetFrame) {
	f.mu.Lock()
	defer f.mu.Unlock()
	frame.held--
	frame.left = time.Now()
}

// attend waits for code to run in the frame p names, which shows e, and
// answers with none once the wait is over: held long enough, the frame closed,
// or the daemon stopping.
func (f *frameSet) attend(ctx context.Context, p api.WidgetAttendParams, e widgetEntry, by string) api.WidgetAttention {
	frame, stopped := f.enter(p, e, by)
	if frame == nil {
		return api.WidgetAttention{}
	}
	defer f.leave(frame)
	hold := time.NewTimer(frameHold)
	defer hold.Stop()
	select {
	case work := <-frame.work:
		return work
	case <-hold.C:
	case <-frame.gone:
	case <-ctx.Done():
	case <-stopped:
	}
	return api.WidgetAttention{}
}

// run hands code to one open frame of widget id and waits for its answer. Every
// way of getting none is an answer too, so an agent reads one result.
func (f *frameSet) run(ctx context.Context, session widgetSession, id, name, code string, wait time.Duration) (api.WidgetRan, error) {
	found := f.showing(session, id)
	at := slices.IndexFunc(found, func(open *widgetFrame) bool { return open.Frame == name })
	if at < 0 {
		return api.WidgetRan{Error: "no such frame is open; widget_frames lists the ones that are"}, nil
	}
	frame := found[at]
	call, answered := f.expect()
	defer f.settle(call)
	deadline := time.NewTimer(wait)
	defer deadline.Stop()
	select {
	case frame.work <- api.WidgetAttention{Call: call, Code: code}:
	case <-frame.gone:
		return api.WidgetRan{Error: "the frame closed"}, nil
	case <-deadline.C:
		return api.WidgetRan{Error: "the frame took no code within " + wait.String() + "; it may have closed"}, nil
	case <-ctx.Done():
		return api.WidgetRan{}, ctx.Err()
	}
	select {
	case ran := <-answered:
		return ran, nil
	case <-frame.gone:
		// It can answer and close at once.
		select {
		case ran := <-answered:
			return ran, nil
		default:
		}
		return api.WidgetRan{Error: "the frame closed"}, nil
	case <-deadline.C:
		return api.WidgetRan{Error: "no answer within " + wait.String()}, nil
	case <-ctx.Done():
		return api.WidgetRan{}, ctx.Err()
	}
}

// answer gives ran to the run that made call, and reports whether one waits.
func (f *frameSet) answer(call string, ran api.WidgetRan) bool {
	waiting, ok := f.settle(call)
	if ok {
		waiting <- ran
	}
	return ok
}

// expect names a call and makes the channel its one answer comes on, which
// never blocks the browser that sends it.
func (f *frameSet) expect() (string, <-chan api.WidgetRan) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.readyLocked()
	call, answered := rand.Text(), make(chan api.WidgetRan, 1)
	f.calls[call] = answered
	return call, answered
}

// settle forgets a call, which takes its answer from then on from no one.
func (f *frameSet) settle(call string) (chan<- api.WidgetRan, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	answered, ok := f.calls[call]
	delete(f.calls, call)
	return answered, ok
}

// open are the frames showing widget id of session now, oldest first.
func (f *frameSet) open(session widgetSession, id string) []api.WidgetFrame {
	frames := []api.WidgetFrame{}
	for _, frame := range f.showing(session, id) {
		frames = append(frames, frame.WidgetFrame)
	}
	return frames
}

func (f *frameSet) showing(session widgetSession, id string) []*widgetFrame {
	f.mu.Lock()
	defer f.mu.Unlock()
	var found []*widgetFrame
	for key, frame := range f.frames {
		if frame.held == 0 && time.Since(frame.left) > frameGrace {
			delete(f.frames, key)
			continue
		}
		if frame.widget == id && frame.session == session {
			// The next attend can update dimensions while a caller reads them.
			current := *frame
			found = append(found, &current)
		}
	}
	slices.SortFunc(found, func(a, b *widgetFrame) int { return a.Since.Compare(b.Since) })
	return found
}
