package daemon

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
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

const (
	runWait       = 10 * time.Second
	runWaitLimit  = 60 * time.Second
	runCodeLimit  = 64 << 10
	runValueLimit = 1 << 20
)

var frameID = regexp.MustCompile(`^[a-z0-9]{8,40}$`)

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

// frameSet is the frames browsers have open, and the code sent to them that
// has not been answered. None of it is saved: a browser that is still there
// attends again.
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

// open are the frames showing widget id of session now, oldest first.
func (f *frameSet) open(session widgetSession, id string) []*widgetFrame {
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

func (s *Server) attendWidget(ctx context.Context, p api.WidgetAttendParams) (api.WidgetAttention, error) {
	if !frameID.MatchString(p.Frame) || p.Width < 0 || p.Height < 0 {
		return api.WidgetAttention{}, invalidParams(errors.New("a frame has an id of 8 to 40 lowercase letters and digits and a size of zero or more"))
	}
	if p.Closed {
		s.frames.drop(p.Frame)
		return api.WidgetAttention{}, nil
	}
	e, err := s.findWidget(p.WidgetRef)
	if err != nil {
		pinned, ok := s.pinned(ctx, p.ID)
		if !ok || p.Revision != pinned.Revision {
			return api.WidgetAttention{}, err
		}
		e = widgetEntry{Widget: wirePinned(pinned)}
	}
	frame, stopped := s.frames.enter(p, e, s.pairedHost(ctx))
	if frame == nil {
		return api.WidgetAttention{}, nil
	}
	defer s.frames.leave(frame)
	hold := time.NewTimer(frameHold)
	defer hold.Stop()
	select {
	case work := <-frame.work:
		return work, nil
	case <-hold.C:
	case <-frame.gone:
	case <-ctx.Done():
	case <-stopped:
	}
	return api.WidgetAttention{}, nil
}

func (s *Server) answerWidget(_ context.Context, p api.WidgetAnswerParams) error {
	if len(p.Value) > runValueLimit {
		p.WidgetRan = api.WidgetRan{Error: "the value is larger than 1 MiB"}
	}
	p.Error = printableLines(p.Error)
	if len(p.Error) > 2000 {
		p.Error = p.Error[:2000]
	}
	s.frames.mu.Lock()
	answer, ok := s.frames.calls[p.Call]
	delete(s.frames.calls, p.Call)
	s.frames.mu.Unlock()
	if !ok {
		return invalidParams(errors.New("nothing waits for this answer"))
	}
	answer <- p.WidgetRan
	return nil
}

// printableLines is text without control characters other than its line
// breaks, which a stack trace needs.
func printableLines(text string) string {
	return strings.Map(func(r rune) rune {
		if r != '\n' && (r < 0x20 || r == 0x7f || r >= 0x80 && r <= 0x9f) {
			return -1
		}
		return r
	}, text)
}

func (s *Server) widgetFrames(ctx context.Context, p api.WidgetFramesParams) (api.WidgetFrames, error) {
	session, err := s.sessionWidget(ctx, p.Run, p.ID)
	if err != nil {
		return api.WidgetFrames{}, err
	}
	out := api.WidgetFrames{Frames: []api.WidgetFrame{}}
	for _, frame := range s.frames.open(session, p.ID) {
		out.Frames = append(out.Frames, frame.WidgetFrame)
	}
	return out, nil
}

// sessionWidget is the Session of the calling agent, which must hold widget
// id.
func (s *Server) sessionWidget(ctx context.Context, run, id string) (widgetSession, error) {
	agent, session, err := s.widgetOwner(ctx, run)
	if err != nil {
		return widgetSession{}, err
	}
	if pinned, ok := s.pinned(ctx, id); ok && agent.Identity != "" && agent.Identity == pinned.Identity {
		return widgetSession{}, nil
	}
	w := &s.widgets
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, e := range w.entries {
		if e.ID == id && e.Session == session {
			return session, nil
		}
	}
	return widgetSession{}, errWidgetChanged
}

// runInWidget hands code to one open frame and waits for its answer. Every
// way of getting none is an answer too, so an agent reads one result.
func (s *Server) runInWidget(ctx context.Context, p api.WidgetRunParams) (api.WidgetRan, error) {
	wait := time.Duration(p.WaitMS) * time.Millisecond
	if p.WaitMS == 0 {
		wait = runWait
	}
	if strings.TrimSpace(p.Code) == "" || len(p.Code) > runCodeLimit || wait < 0 || wait > runWaitLimit {
		return api.WidgetRan{}, invalidParams(errors.New("supply code of up to 64 KiB and wait_ms of at most 60000"))
	}
	session, err := s.sessionWidget(ctx, p.Run, p.ID)
	if err != nil {
		return api.WidgetRan{}, err
	}
	var frame *widgetFrame
	for _, open := range s.frames.open(session, p.ID) {
		if open.Frame == p.Frame {
			frame = open
		}
	}
	if frame == nil {
		return api.WidgetRan{Error: "no such frame is open; widget_frames lists the ones that are"}, nil
	}
	call, answer := rand.Text(), make(chan api.WidgetRan, 1)
	s.frames.mu.Lock()
	s.frames.readyLocked()
	s.frames.calls[call] = answer
	s.frames.mu.Unlock()
	defer func() {
		s.frames.mu.Lock()
		delete(s.frames.calls, call)
		s.frames.mu.Unlock()
	}()
	deadline := time.NewTimer(wait)
	defer deadline.Stop()
	select {
	case frame.work <- api.WidgetAttention{Call: call, Code: p.Code}:
	case <-frame.gone:
		return api.WidgetRan{Error: "the frame closed"}, nil
	case <-deadline.C:
		return api.WidgetRan{Error: "the frame took no code within " + wait.String() + "; it may have closed"}, nil
	case <-ctx.Done():
		return api.WidgetRan{}, ctx.Err()
	}
	select {
	case ran := <-answer:
		if ran.OK && len(ran.Value) == 0 {
			ran.Value = json.RawMessage("null")
		}
		return ran, nil
	case <-frame.gone:
		return api.WidgetRan{Error: "the frame closed"}, nil
	case <-deadline.C:
		return api.WidgetRan{Error: "no answer within " + wait.String()}, nil
	case <-ctx.Done():
		return api.WidgetRan{}, ctx.Err()
	}
}
