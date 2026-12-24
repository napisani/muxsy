package automations_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/napisani/muxsy/internal/automations"
)

var start = time.Date(2026, 11, 24, 10, 0, 0, 0, time.UTC)

func every(name string, interval time.Duration) automations.Automation {
	return automations.Automation{
		Name: name, Host: "box", Source: automations.Config, Schedule: &automations.Schedule{Every: interval},
		Prompt: "go", Target: automations.Target{Session: "impl"},
		Missed: automations.SkipMissed, Cap: automations.DefaultCap, Timeout: automations.DefaultTimeout,
	}
}

func onSettled(name, session string) automations.Automation {
	automation := every(name, 0)
	automation.Schedule, automation.Event = nil, &automations.EventFilter{On: "agent.settled", Session: session, Outcome: "ok"}
	return automation
}

// host is the actor a test's runs act on: held are the sends still on
// their way; each run queues queue and ends with outcome. asking runs while
// Begin asks whether the previous sends wait, as another run might.
type host struct {
	t       *testing.T
	held    map[string]bool
	queue   []string
	outcome automations.Outcome
	asking  func()
}

func (h *host) Pending(sends []string) bool {
	if h.asking != nil {
		h.asking()
	}
	for _, send := range sends {
		if h.held[send] {
			return true
		}
	}
	return false
}

func (h *host) Act(_ context.Context, _ automations.Automation, _ automations.Run, record func(string) error) (automations.Outcome, string, []automations.Call) {
	for _, send := range h.queue {
		if err := record(send); err != nil {
			h.t.Fatal(err)
		}
	}
	return h.outcome, "", nil
}

func newEngine(t *testing.T, config ...automations.Automation) (*automations.Engine, *automations.Saved) {
	t.Helper()
	var saved automations.Saved
	engine := automations.New("box", automations.Saved{}, func(s automations.Saved) error { saved = s; return nil }, start)
	if _, err := engine.Configure(config, start); err != nil {
		t.Fatal(err)
	}
	return engine, &saved
}

// begun is a run as it began, and what carries it on when it acts.
type begun struct {
	automations.Run
	carry automations.Carry
	host  *host
}

// begin begins one occurrence at now, acting on h.
func begin(t *testing.T, engine *automations.Engine, occurrence automations.Occurrence, now time.Time, h *host) begun {
	t.Helper()
	if h == nil {
		h = &host{}
	}
	h.t = t
	run, carry, err := engine.Begin(occurrence, h, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	if run.Acted != (carry != nil) {
		t.Fatalf("run %+v acted=%t with carry=%t", run, run.Acted, carry != nil)
	}
	return begun{Run: run, carry: carry, host: h}
}

// due begins each occurrence due at now, acting on h.
func due(t *testing.T, engine *automations.Engine, now time.Time, h *host) []begun {
	t.Helper()
	occurrences, err := engine.Due(now)
	if err != nil {
		t.Fatal(err)
	}
	runs := make([]begun, 0, len(occurrences))
	for _, occurrence := range occurrences {
		runs = append(runs, begin(t, engine, occurrence, now, h))
	}
	return runs
}

// finish carries the run on: it queues sends and ends with outcome.
func finish(t *testing.T, run begun, outcome automations.Outcome, sends ...string) automations.Pause {
	t.Helper()
	run.host.outcome, run.host.queue = outcome, sends
	ending := run.carry(context.Background())
	if ending.Err != nil || ending.Stopped || ending.Run.Outcome != outcome {
		t.Fatalf("ending=%+v", ending)
	}
	return ending.Pause
}

func TestOnlyThisHostsConfigAutomationsAreDue(t *testing.T) {
	elsewhere := every("deps", time.Hour)
	elsewhere.Host = "mac"
	engine, _ := newEngine(t, every("ci", time.Hour), elsewhere)
	if list := engine.List(); len(list) != 1 || list[0].Name != "ci" {
		t.Fatalf("list=%+v", list)
	}
	if runs := due(t, engine, start.Add(59*time.Minute), nil); len(runs) != 0 {
		t.Fatalf("early: %+v", runs)
	}
	runs := due(t, engine, start.Add(time.Hour), nil)
	if len(runs) != 1 || !runs[0].Acted || runs[0].Occurrence.Automation != "ci" {
		t.Fatalf("runs=%+v", runs)
	}
	if next, _ := engine.Next(); !next.Equal(start.Add(2 * time.Hour)) {
		t.Fatalf("next=%v", next)
	}
}

func TestReenablingSkipsMissedSchedulesWithoutDroppingHistory(t *testing.T) {
	regular := every("regular", time.Hour)
	regular.Missed = automations.RunMissedOnce
	oneOff := every("one-off", time.Hour)
	oneOff.Schedule = &automations.Schedule{At: start.Add(3 * time.Hour)}
	oneOff.Missed = automations.RunMissedOnce

	first, saved := newEngine(t, regular, oneOff)
	runs := due(t, first, start.Add(time.Hour), nil)
	if len(runs) != 1 || !runs[0].Acted {
		t.Fatalf("initial runs=%+v", runs)
	}
	finish(t, runs[0], automations.Done)
	resume := start.Add(3*time.Hour + 15*time.Minute)
	saved.DisabledAt = start.Add(90 * time.Minute)
	engine := automations.New("box", *saved, func(s automations.Saved) error { *saved = s; return nil }, resume)
	if _, err := engine.Configure([]automations.Automation{regular, oneOff}, resume); err != nil {
		t.Fatal(err)
	}
	if got := due(t, engine, resume, nil); len(got) != 0 {
		t.Fatalf("caught up runs while disabled: %+v", got)
	}
	next, ok := engine.Next()
	if !ok || !next.Equal(start.Add(4*time.Hour)) || !saved.DisabledAt.IsZero() {
		t.Fatalf("next=%v ok=%t disabled_at=%v", next, ok, saved.DisabledAt)
	}
	if history := saved.States["config/regular"].Runs; len(history) != 1 || history[0].ID != runs[0].ID {
		t.Fatalf("history=%+v", history)
	}

	restart := start.Add(4*time.Hour + 15*time.Minute)
	engine = automations.New("box", *saved, func(s automations.Saved) error { *saved = s; return nil }, restart)
	if _, err := engine.Configure([]automations.Automation{regular, oneOff}, restart); err != nil {
		t.Fatal(err)
	}
	if got := due(t, engine, restart, nil); len(got) != 1 || !got[0].Acted || !got[0].Occurrence.Late {
		t.Fatalf("ordinary downtime did not honor the missed-run policy: %+v", got)
	}
}

func TestReenablingHonorsAMissedOccurrenceFromBeforeSuspension(t *testing.T) {
	offline := every("offline", time.Hour)
	offline.Missed = automations.RunMissedOnce
	disabledAt := start.Add(2 * time.Hour)
	atSuspension := every("at-suspension", time.Hour)
	atSuspension.Schedule = &automations.Schedule{At: disabledAt}
	atSuspension.Missed = automations.RunMissedOnce

	_, saved := newEngine(t, offline, atSuspension)
	resumedAt := start.Add(4*time.Hour + 15*time.Minute)
	saved.DisabledAt = disabledAt
	engine := automations.New("box", *saved, func(s automations.Saved) error { *saved = s; return nil }, resumedAt)
	if _, err := engine.Configure([]automations.Automation{offline, atSuspension}, resumedAt); err != nil {
		t.Fatal(err)
	}
	runs := due(t, engine, resumedAt, nil)
	if len(runs) != 1 || runs[0].Occurrence.Automation != offline.Name || !runs[0].Occurrence.Due.Equal(start.Add(time.Hour)) ||
		!runs[0].Occurrence.Late || !runs[0].Acted {
		t.Fatalf("expected only the occurrence missed before suspension: %+v", runs)
	}
	if next, ok := engine.Next(); !ok || !next.Equal(start.Add(5*time.Hour)) {
		t.Fatalf("next=%v ok=%t, want next regular occurrence after resume", next, ok)
	}
}

func TestARunIsWrittenBeforeItsProgramRuns(t *testing.T) {
	engine, saved := newEngine(t, every("ci", time.Hour))
	runs := due(t, engine, start.Add(time.Hour), nil)
	written := saved.States["config/ci"].Runs
	if len(written) != 1 || written[0].ID != runs[0].ID || !written[0].Ended.IsZero() {
		t.Fatalf("written=%+v", written)
	}
}

func TestAnOccurrenceWhileThePreviousPromptWaitsIsSkipped(t *testing.T) {
	h := &host{held: map[string]bool{"m1": true}}
	engine, _ := newEngine(t, every("ci", time.Hour))
	first := due(t, engine, start.Add(time.Hour), h)[0]
	finish(t, first, automations.Done, "m1")
	second := due(t, engine, start.Add(2*time.Hour), h)[0]
	if second.Acted || second.Outcome != automations.Skipped || second.Reason == "" {
		t.Fatalf("second=%+v", second)
	}
	h.held["m1"] = false
	if third := due(t, engine, start.Add(3*time.Hour), h)[0]; !third.Acted {
		t.Fatalf("third=%+v", third)
	}
}

func TestAnOccurrenceCannotActOnAnOutdatedSendCheck(t *testing.T) {
	engine, _ := newEngine(t, onSettled("review", "impl"))
	ev := automations.Event{Name: "agent.settled", Session: "impl", Outcome: "ok", At: start}
	occurrence := engine.OnEvent(ev)[0]
	first := begin(t, engine, occurrence, start, nil)
	if !first.Acted {
		t.Fatalf("first=%+v", first)
	}
	// While the next occurrence asks about the sends it saw (none), the first
	// run queues one and finishes; that answer no longer describes them.
	h := &host{held: map[string]bool{"m1": true}}
	h.asking = func() { finish(t, first, automations.Done, "m1") }
	second := begin(t, engine, occurrence, start, h)
	if second.Acted || second.Outcome != automations.Skipped || second.Reason != "the previous occurrence's sends changed during the delivery check" {
		t.Fatalf("second=%+v, want skipped while its predecessor's Send waits", second)
	}
}

func TestAWaitingPromptOutlastsManySkipsAndARestart(t *testing.T) {
	h := &host{held: map[string]bool{"m1": true}, queue: []string{"m1"}}
	engine, saved := newEngine(t, every("ci", time.Minute))
	first := due(t, engine, start.Add(time.Minute), h)[0]
	// The daemon stops while the run acts, after it queued m1.
	stopping, stop := context.WithCancel(context.Background())
	stop()
	if ending := first.carry(stopping); !ending.Stopped {
		t.Fatalf("a run cut off was finished: %+v", ending)
	}
	restarted := automations.New("box", *saved, nil, start.Add(2*time.Minute))
	if _, err := restarted.Configure([]automations.Automation{every("ci", time.Minute)}, start.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	for minute := 2; minute <= 30; minute++ {
		if run := due(t, restarted, start.Add(time.Duration(minute)*time.Minute), h)[0]; run.Acted {
			t.Fatalf("minute %d acted while m1 waits: %+v", minute, run)
		}
	}
}

func TestARunStillRunningHoldsBackTheNext(t *testing.T) {
	engine, _ := newEngine(t, onSettled("review", "impl"))
	ev := automations.Event{Name: "agent.settled", Session: "impl", Outcome: "ok", At: start}
	first := begin(t, engine, engine.OnEvent(ev)[0], start, nil)
	second := begin(t, engine, engine.OnEvent(ev)[0], start, nil)
	if !first.Acted || second.Acted || second.Reason != "the previous run "+first.ID+" is still running" {
		t.Fatalf("first=%+v second=%+v", first, second)
	}
	finish(t, first, automations.Done)
	if third := begin(t, engine, engine.OnEvent(ev)[0], start, nil); !third.Acted {
		t.Fatalf("third=%+v", third)
	}
}

func TestAStillRunningProgramCanFinishAfterItsHistoryFillsWithSkips(t *testing.T) {
	engine, _ := newEngine(t, every("ci", time.Minute))
	first := due(t, engine, start.Add(time.Minute), nil)[0]
	for minute := 2; minute <= 32; minute++ {
		if run := due(t, engine, start.Add(time.Duration(minute)*time.Minute), nil)[0]; run.Acted {
			t.Fatalf("acted during first run: %+v", run)
		}
	}
	finish(t, first, automations.Done)
	if next := due(t, engine, start.Add(33*time.Minute), nil)[0]; !next.Acted {
		t.Fatalf("could not act after completion: %+v", next)
	}
}

func TestTheCapPausesAnAutomationThatRunsTooOften(t *testing.T) {
	engine, _ := newEngine(t, onSettled("review", "impl"))
	ev := automations.Event{Name: "agent.settled", Session: "impl", Outcome: "ok", At: start}
	for index := range automations.DefaultCap {
		occurrences := engine.OnEvent(ev)
		run := begin(t, engine, occurrences[0], start.Add(time.Duration(index)*time.Minute), nil)
		if !run.Acted {
			t.Fatalf("run %d skipped: %s", index+1, run.Reason)
		}
		finish(t, run, automations.Done)
	}
	run := begin(t, engine, engine.OnEvent(ev)[0], start.Add(30*time.Minute), nil)
	if run.Acted || engine.List()[0].Paused() != automations.PausedAtCap {
		t.Fatalf("run=%+v list=%+v", run, engine.List())
	}
	if again := engine.OnEvent(ev); len(again) != 0 {
		t.Fatalf("a paused automation was triggered: %+v", again)
	}
}

func TestAnEventItsOwnPromptCausedDoesNotTriggerTheAutomation(t *testing.T) {
	engine, _ := newEngine(t, onSettled("review", "impl"), onSettled("notify", "impl"))
	occurrences := engine.OnEvent(automations.Event{Name: "agent.settled", Session: "impl", Outcome: "ok", Cause: "review", At: start})
	if len(occurrences) != 1 || occurrences[0].Automation != "notify" || occurrences[0].Event.Cause != "review" {
		t.Fatalf("occurrences=%+v", occurrences)
	}
}

func TestEveryFilterOfAnEventTriggerMustMatch(t *testing.T) {
	engine, _ := newEngine(t, onSettled("review", "impl"))
	for _, ev := range []automations.Event{
		{Name: "agent.asked", Session: "impl"},
		{
			Name:    "agent.settled",
			Session: "other",
			Outcome: "ok",
		},
		{
			Name:    "agent.settled",
			Session: "impl",
			Outcome: "errored",
		},
	} {
		if occurrences := engine.OnEvent(ev); len(occurrences) != 0 {
			t.Errorf("%+v triggered it", ev)
		}
	}
}

func TestAnOccurrenceMissedWhileTheHostWasDown(t *testing.T) {
	skip, once := every("skip", time.Hour), every("once", time.Hour)
	once.Missed = automations.RunMissedOnce
	engine, _ := newEngine(t, skip, once)
	runs := due(t, engine, start.Add(5*time.Hour+30*time.Minute), nil)
	if len(runs) != 2 || !runs[0].Acted || runs[1].Acted || runs[1].Reason != "missed while the host was down" {
		t.Fatalf("runs=%+v", runs)
	}
	if next, _ := engine.Next(); !next.Equal(start.Add(6 * time.Hour)) {
		t.Fatalf("next=%v", next)
	}
}

func TestAConfigNameShadowsARuntimeAutomation(t *testing.T) {
	runtime := every("ci", time.Hour)
	runtime.Source = automations.Runtime
	saved := automations.Saved{Runtime: map[string]automations.Automation{"ci": runtime}}
	engine := automations.New("box", saved, nil, start)
	warnings, _ := engine.Configure([]automations.Automation{every("ci", 2*time.Hour)}, start)
	list := engine.List()
	if len(warnings) != 1 || len(list) != 2 || list[0].Source != automations.Config || list[1].Paused() != automations.Shadowed || list[0].Paused() != "" {
		t.Fatalf("warnings=%v list=%+v", warnings, list)
	}
	runs := due(t, engine, start.Add(2*time.Hour), nil)
	if len(runs) != 1 || runs[0].Occurrence.Due != start.Add(2*time.Hour) {
		t.Fatalf("the shadowed one ran: %+v", runs)
	}
	if warnings, _ := engine.Configure(nil, start.Add(2*time.Hour)); len(warnings) != 0 || engine.List()[0].Paused() != "" {
		t.Fatalf("not released: %+v", engine.List())
	}
}

func TestAPauseOutlastsAShadow(t *testing.T) {
	runtime := every("ci", time.Hour)
	runtime.Source = automations.Runtime
	engine := automations.New("box", automations.Saved{Runtime: map[string]automations.Automation{"ci": runtime}}, nil, start)
	if _, err := engine.Configure(nil, start); err != nil {
		t.Fatal(err)
	}
	if _, err := engine.SetPaused("ci", true); err != nil {
		t.Fatal(err)
	}
	if _, err := engine.Configure([]automations.Automation{every("ci", 2*time.Hour)}, start); err != nil {
		t.Fatal(err)
	}
	if _, err := engine.Configure(nil, start); err != nil {
		t.Fatal(err)
	}
	if paused := engine.List()[0].Paused(); paused != automations.PausedByUser {
		t.Fatalf("paused=%q", paused)
	}
}

func TestARunTheDaemonStoppedDuringIsInterrupted(t *testing.T) {
	engine, saved := newEngine(t, every("ci", time.Hour))
	due(t, engine, start.Add(time.Hour), nil)
	restarted := automations.New("box", *saved, nil, start.Add(time.Hour+time.Minute))
	if _, err := restarted.Configure([]automations.Automation{every("ci", time.Hour)}, start.Add(time.Hour+time.Minute)); err != nil {
		t.Fatal(err)
	}
	runs := restarted.List()[0].Runs
	if len(runs) != 1 || runs[0].Outcome != automations.Interrupted {
		t.Fatalf("runs=%+v", runs)
	}
	if next, _ := restarted.Next(); !next.Equal(start.Add(2 * time.Hour)) {
		t.Fatalf("the interrupted run moved the schedule: %v", next)
	}
}

func TestThreeFailuresInARowPauseAndASuccessResetsTheCount(t *testing.T) {
	engine, _ := newEngine(t, every("ci", time.Hour))
	outcomes := []automations.Outcome{automations.Failed, automations.Failed, automations.Done, automations.Failed, automations.Failed, automations.Failed}
	for index, outcome := range outcomes {
		run := due(t, engine, start.Add(time.Duration(index+1)*time.Hour), nil)[0]
		paused := finish(t, run, outcome)
		if want := index == len(outcomes)-1; (paused == automations.Failing) != want {
			t.Fatalf("run %d paused=%q", index+1, paused)
		}
	}
	if !engine.Paused("ci") {
		t.Fatal("not paused")
	}
}

func TestBeginRefusesAnAutomationThatIsGone(t *testing.T) {
	engine, _ := newEngine(t)
	if _, _, err := engine.Begin(automations.Occurrence{Automation: "gone"}, &host{t: t}, func() time.Time { return start }); !errors.Is(err, automations.ErrNoAutomation) {
		t.Fatalf("err=%v", err)
	}
}

func TestAnEventFromBeforeTheAutomationWasSetUpDoesNotTriggerIt(t *testing.T) {
	engine, _ := newEngine(t, onSettled("review", "impl"))
	before := automations.Event{Name: "agent.settled", Session: "impl", Outcome: "ok", At: start.Add(-time.Second)}
	if occurrences := engine.OnEvent(before); len(occurrences) != 0 {
		t.Fatalf("an earlier event triggered it: %+v", occurrences)
	}
	after := before
	after.At = start.Add(time.Second)
	if occurrences := engine.OnEvent(after); len(occurrences) != 1 {
		t.Fatalf("occurrences=%+v", occurrences)
	}
}
