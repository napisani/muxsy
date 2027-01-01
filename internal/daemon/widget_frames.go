package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/napisani/muxsy/api"
)

const (
	runWait       = 10 * time.Second
	runWaitLimit  = 60 * time.Second
	runCodeLimit  = 64 << 10
	runValueLimit = 1 << 20
)

var frameID = regexp.MustCompile(`^[a-z0-9]{8,40}$`)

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
	return s.frames.attend(ctx, p, e, s.pairedHost(ctx)), nil
}

func (s *Server) answerWidget(_ context.Context, p api.WidgetAnswerParams) error {
	if len(p.Value) > runValueLimit {
		p.WidgetRan = api.WidgetRan{Error: "the value is larger than 1 MiB"}
	}
	p.Error = printableLines(p.Error)
	if len(p.Error) > 2000 {
		p.Error = p.Error[:2000]
	}
	if !s.frames.answer(p.Call, p.WidgetRan) {
		return invalidParams(errors.New("nothing waits for this answer"))
	}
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
	return api.WidgetFrames{Frames: s.frames.open(session, p.ID)}, nil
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

// runInWidget runs an agent's code in one open frame of a widget it holds.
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
	ran, err := s.frames.run(ctx, session, p.ID, p.Frame, p.Code, wait)
	if ran.OK && len(ran.Value) == 0 {
		ran.Value = json.RawMessage("null")
	}
	return ran, err
}
