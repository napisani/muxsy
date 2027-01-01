package daemon

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
)

const shownFrame = "frame0001"

var (
	shownIn = widgetSession{Instance: "one", ID: "$1", Short: "s1"}
	shown   = widgetEntry{Widget: api.Widget{WidgetRef: api.WidgetRef{ID: "W", Revision: 1}}, Session: shownIn}
)

func attendParams(frame string) api.WidgetAttendParams {
	return api.WidgetAttendParams{WidgetRef: shown.WidgetRef, Frame: frame}
}

// attending holds an attend for the shown frame, and returns once it is listed.
func attending(t *testing.T, frames *frameSet) <-chan api.WidgetAttention {
	t.Helper()
	work := make(chan api.WidgetAttention, 1)
	go func() { work <- frames.attend(t.Context(), attendParams(shownFrame), shown, "browser") }()
	for deadline := time.Now().Add(5 * time.Second); len(frames.open(shownIn, "W")) == 0; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the frame was never listed")
		}
	}
	return work
}

type ranResult struct {
	ran api.WidgetRan
	err error
}

func runningIn(ctx context.Context, frames *frameSet, wait time.Duration) <-chan ranResult {
	done := make(chan ranResult, 1)
	go func() {
		ran, err := frames.run(ctx, shownIn, "W", shownFrame, "return 1", wait)
		done <- ranResult{ran, err}
	}()
	return done
}

func TestAnAnswerReachesTheRunThatAskedAndNoOther(t *testing.T) {
	var frames frameSet
	work := attending(t, &frames)
	done := runningIn(t.Context(), &frames, time.Minute)
	handed := <-work
	if handed.Code != "return 1" || !frames.answer(handed.Call, api.WidgetRan{OK: true}) {
		t.Fatalf("handed %+v", handed)
	}
	if got := <-done; got.err != nil || !got.ran.OK {
		t.Fatalf("ran: %+v", got)
	}
	if frames.answer(handed.Call, api.WidgetRan{OK: true}) {
		t.Fatal("a second answer was taken")
	}
}

func TestAnAnswerAfterTheDeadlineIsRefused(t *testing.T) {
	var frames frameSet
	work := attending(t, &frames)
	done := runningIn(t.Context(), &frames, 30*time.Millisecond)
	handed := <-work
	if got := <-done; got.err != nil || !strings.Contains(got.ran.Error, "no answer") {
		t.Fatalf("ran: %+v", got)
	}
	if frames.answer(handed.Call, api.WidgetRan{OK: true}) {
		t.Fatal("a late answer was taken")
	}
}

func TestAFrameThatClosesEndsWhatWaitsOnIt(t *testing.T) {
	var frames frameSet
	work := attending(t, &frames)
	done := runningIn(t.Context(), &frames, time.Minute)
	<-work
	frames.drop(shownFrame)
	if got := <-done; got.err != nil || got.ran.Error != "the frame closed" {
		t.Fatalf("ran: %+v", got)
	}
	if len(frames.open(shownIn, "W")) != 0 {
		t.Fatal("a closed frame is still listed")
	}
	// An attend sent before the close may arrive after it: it must not wait.
	if late := frames.attend(t.Context(), attendParams(shownFrame), shown, "browser"); late.Code != "" {
		t.Fatalf("late: %+v", late)
	}
}

func TestAFrameThatAnswersAndClosesHasAnswered(t *testing.T) {
	for range 50 {
		var frames frameSet
		work := attending(t, &frames)
		done := runningIn(t.Context(), &frames, time.Minute)
		frames.answer((<-work).Call, api.WidgetRan{OK: true})
		frames.drop(shownFrame)
		if got := <-done; !got.ran.OK {
			t.Fatalf("the answer was lost: %+v", got)
		}
	}
}

func TestACanceledRunAndAStoppingDaemonLetGo(t *testing.T) {
	var frames frameSet
	work := attending(t, &frames)
	ctx, cancel := context.WithCancel(t.Context())
	done := runningIn(ctx, &frames, time.Minute)
	<-work
	cancel()
	if got := <-done; !errors.Is(got.err, context.Canceled) {
		t.Fatalf("ran: %+v", got)
	}
	held := attending(t, &frames)
	frames.close()
	if got := <-held; got.Code != "" {
		t.Fatalf("handed %+v by a stopping daemon", got)
	}
}
