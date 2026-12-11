package automations_test

import (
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

// waiting are the sends a test holds back from their agents.
type waiting map[string]bool

func (w waiting) any(sends []string) bool {
	for _, send := range sends {
		if w[send] {
			return true
		}
	}
	return false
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

// due takes the occurrences due at now and begins each, with held as the
// sends still waiting.
func due(t *testing.T, engine *automations.Engine, now time.Time, held ...waiting) []automations.Run {
	t.Helper()
	occurrences, err := engine.Due(now)
	if err != nil {
		t.Fatal(err)
	}
	runs := make([]automations.Run, 0, len(occurrences))
	for _, occurrence := range occurrences {
		checked := engine.Sends(occurrence.Automation)
		pending := len(held) > 0 && held[0].any(checked)
		_, run, err := engine.Begin(occurrence, checked, pending, now)
		if err != nil {
			t.Fatal(err)
		}
		runs = append(runs, run)
	}
	return runs
}

func finish(t *testing.T, engine *automations.Engine, name string, run automations.Run, outcome automations.Outcome, calls ...automations.Call) automations.Pause {
	t.Helper()
	paused, err := engine.Finish(name, run.ID, outcome, "", calls, run.Started)
	if err != nil {
		t.Fatal(err)
	}
	return paused
}

func TestOnlyThisHostsConfigAutomationsAreDue(t *testing.T) {
	elsewhere := every("deps", time.Hour)
	elsewhere.Host = "mac"
	engine, _ := newEngine(t, every("ci", time.Hour), elsewhere)
	if list := engine.List(); len(list) != 1 || list[0].Name != "ci" {
		t.Fatalf("list=%+v", list)
	}
	if runs := due(t, engine, start.Add(59*time.Minute)); len(runs) != 0 {
		t.Fatalf("early: %+v", runs)
	}
	runs := due(t, engine, start.Add(time.Hour))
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
	runs := due(t, first, start.Add(time.Hour))
	if len(runs) != 1 || !runs[0].Acted {
		t.Fatalf("initial runs=%+v", runs)
	}
	finish(t, first, regular.Name, runs[0], automations.Done)
	resume := start.Add(3*time.Hour + 15*time.Minute)
	saved.DisabledAt = start.Add(90 * time.Minute)
	engine := automations.New("box", *saved, func(s automations.Saved) error { *saved = s; return nil }, resume)
	if _, err := engine.Configure([]automations.Automation{regular, oneOff}, resume); err != nil {
		t.Fatal(err)
	}
	if got := due(t, engine, resume); len(got) != 0 {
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
	if got := due(t, engine, restart); len(got) != 1 || !got[0].Acted || !got[0].Occurrence.Late {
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
	runs := due(t, engine, resumedAt)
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
	runs := due(t, engine, start.Add(time.Hour))
	written := saved.States["config/ci"].Runs
	if len(written) != 1 || written[0].ID != runs[0].ID || !written[0].Ended.IsZero() {
		t.Fatalf("written=%+v", written)
	}
}

func TestAnOccurrenceWhileThePreviousPromptWaitsIsSkipped(t *testing.T) {
	held := waiting{"m1": true}
	engine, _ := newEngine(t, every("ci", time.Hour))
	first := due(t, engine, start.Add(time.Hour), held)[0]
	if err := engine.Sent("ci", first.ID, "m1"); err != nil {
		t.Fatal(err)
	}
	finish(t, engine, "ci", first, automations.Done)
	second := due(t, engine, start.Add(2*time.Hour), held)[0]
	if second.Acted || second.Outcome != automations.Skipped || second.Reason == "" {
		t.Fatalf("second=%+v", second)
	}
	held["m1"] = false
	if third := due(t, engine, start.Add(3*time.Hour), held)[0]; !third.Acted {
		t.Fatalf("third=%+v", third)
	}
}

func TestAnOccurrenceCannotActOnAnOutdatedSendCheck(t *testing.T) {
	engine, _ := newEngine(t, onSettled("review", "impl"))
	ev := automations.Event{Name: "agent.settled", Session: "impl", Outcome: "ok", At: start}
	occurrence := engine.OnEvent(ev)[0]
	_, first, err := engine.Begin(occurrence, nil, false, start)
	if err != nil || !first.Acted {
		t.Fatalf("first=%+v err=%v", first, err)
	}
	held := waiting{"m1": true}
	checked := engine.Sends(occurrence.Automation)
	pending := held.any(checked)
	if err := engine.Sent(occurrence.Automation, first.ID, "m1"); err != nil {
		t.Fatal(err)
	}
	finish(t, engine, occurrence.Automation, first, automations.Done)
	_, second, err := engine.Begin(occurrence, checked, pending, start)
	if err != nil || second.Acted || second.Outcome != automations.Skipped {
		t.Fatalf("second=%+v err=%v, want skipped while its predecessor's Send waits", second, err)
	}
}

func TestAWaitingPromptOutlastsManySkipsAndARestart(t *testing.T) {
	held := waiting{"m1": true}
	engine, saved := newEngine(t, every("ci", time.Minute))
	first := due(t, engine, start.Add(time.Minute), held)[0]
	if err := engine.Sent("ci", first.ID, "m1"); err != nil {
		t.Fatal(err)
	}
	// The daemon stops before the run finishes.
	restarted := automations.New("box", *saved, nil, start.Add(2*time.Minute))
	if _, err := restarted.Configure([]automations.Automation{every("ci", time.Minute)}, start.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	for minute := 2; minute <= 30; minute++ {
		if run := due(t, restarted, start.Add(time.Duration(minute)*time.Minute), held)[0]; run.Acted {
			t.Fatalf("minute %d acted while m1 waits: %+v", minute, run)
		}
	}
}

func TestARunStillRunningHoldsBackTheNext(t *testing.T) {
	engine, _ := newEngine(t, onSettled("review", "impl"))
	ev := automations.Event{Name: "agent.settled", Session: "impl", Outcome: "ok", At: start}
	_, first, _ := engine.Begin(engine.OnEvent(ev)[0], nil, false, start)
	_, second, _ := engine.Begin(engine.OnEvent(ev)[0], nil, false, start)
	if !first.Acted || second.Acted || second.Reason != "the previous run "+first.ID+" is still running" {
		t.Fatalf("first=%+v second=%+v", first, second)
	}
	finish(t, engine, "review", first, automations.Done)
	if _, third, _ := engine.Begin(engine.OnEvent(ev)[0], nil, false, start); !third.Acted {
		t.Fatalf("third=%+v", third)
	}
}

func TestAStillRunningProgramCanFinishAfterItsHistoryFillsWithSkips(t *testing.T) {
	engine, _ := newEngine(t, every("ci", time.Minute))
	first := due(t, engine, start.Add(time.Minute))[0]
	for minute := 2; minute <= 32; minute++ {
		if run := due(t, engine, start.Add(time.Duration(minute)*time.Minute))[0]; run.Acted {
			t.Fatalf("acted during first run: %+v", run)
		}
	}
	finish(t, engine, "ci", first, automations.Done)
	if next := due(t, engine, start.Add(33*time.Minute))[0]; !next.Acted {
		t.Fatalf("could not act after completion: %+v", next)
	}
}

func TestTheCapPausesAnAutomationThatRunsTooOften(t *testing.T) {
	engine, _ := newEngine(t, onSettled("review", "impl"))
	ev := automations.Event{Name: "agent.settled", Session: "impl", Outcome: "ok", At: start}
	for index := range automations.DefaultCap {
		occurrences := engine.OnEvent(ev)
		_, run, _ := engine.Begin(occurrences[0], nil, false, start.Add(time.Duration(index)*time.Minute))
		if !run.Acted {
			t.Fatalf("run %d skipped: %s", index+1, run.Reason)
		}
		finish(t, engine, "review", run, automations.Done)
	}
	_, run, _ := engine.Begin(engine.OnEvent(ev)[0], nil, false, start.Add(30*time.Minute))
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
		{Name: "agent.settled", Session: "other", Outcome: "ok"},
		{Name: "agent.settled", Session: "impl", Outcome: "errored"},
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
	runs := due(t, engine, start.Add(5*time.Hour+30*time.Minute))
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
	runs := due(t, engine, start.Add(2*time.Hour))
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
	due(t, engine, start.Add(time.Hour))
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
		run := due(t, engine, start.Add(time.Duration(index+1)*time.Hour))[0]
		paused := finish(t, engine, "ci", run, outcome)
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
	if _, _, err := engine.Begin(automations.Occurrence{Automation: "gone"}, nil, false, start); !errors.Is(err, automations.ErrNoAutomation) {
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
