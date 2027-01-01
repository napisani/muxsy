package automations_test

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/delivery"
	"github.com/napisani/muxsy/internal/automations"
)

func TestWorkSurvivesSkippedPollsRestartAndEdits(t *testing.T) {
	for _, source := range []automations.Source{automations.Config, automations.Runtime} {
		t.Run(string(source), func(t *testing.T) {
			job := every("digest", time.Minute)
			job.Expect = "delivered"
			e, saved := newEngine(t)
			if source == automations.Runtime {
				if _, err := e.Add(job, start); err != nil {
					t.Fatal(err)
				}
			} else if _, err := e.Configure([]automations.Automation{job}, start); err != nil {
				t.Fatal(err)
			}
			occ := automations.Occurrence{Automation: job.Name, Host: "box", Trigger: automations.ByHand}
			first := begin(t, e, occ, start, nil)
			finish(t, first, automations.Done, "m1")
			turns := map[string]delivery.TurnObservation{"m1": {Agent: "a1", Phase: "waiting_input", Activity: agents.Activity{TurnStarted: start}}}
			if err := e.RecordTurns(turns); err != nil {
				t.Fatal(err)
			}
			for i := 1; i <= 25; i++ {
				poll := begin(t, e, occ, start.Add(time.Duration(i)*time.Minute), &host{held: map[string]bool{"m1": true}})
				if poll.Outcome != automations.Skipped {
					t.Fatal("expected policy skip")
				}
			}
			e = automations.New("box", *saved, nil, start.Add(time.Hour))
			replacement := "new expectation"
			if source == automations.Config {
				job.Expect = replacement
				if _, err := e.Configure([]automations.Automation{job}, start); err != nil {
					t.Fatal(err)
				}
			} else if _, err := e.Update(job.Name, first.Revision, automations.Changes{Expect: &replacement}, automations.Creator{Kind: "person"}); err != nil {
				t.Fatal(err)
			}
			v, _ := e.Get(job.Name)
			work := v.History(true)
			if len(v.History(false)) != 20 || len(work) != 1 || work[0].ID != first.ID || work[0].Expect != "delivered" || work[0].Revision != first.Revision || work[0].Calls[0].Progress.Phase != "waiting_input" {
				t.Fatalf("work: %+v", work)
			}
			result := automations.Report{Agent: "a1", At: start, State: "blocked", Summary: "needs login"}
			if _, err := e.RecordReport(turns, result); err != nil {
				t.Fatal(err)
			}
			result.State, result.Summary = "done", "sent"
			if _, err := e.RecordReport(turns, result); err != nil {
				t.Fatal(err)
			}
			result.At = start.Add(time.Minute)
			if got, err := e.RecordReport(turns, result); err != nil || !got.At.Equal(start) {
				t.Fatalf("repeat: %+v %v", got, err)
			}
			result.Summary = "different"
			if _, err := e.RecordReport(turns, result); err == nil {
				t.Fatal("changed a final report")
			}
			turns["m1"] = delivery.TurnObservation{Agent: "a1", Phase: "ended", Activity: agents.Activity{LastStarted: start, LastEnded: start.Add(time.Hour)}}
			if err := e.RecordTurns(turns); err != nil {
				t.Fatal(err)
			}
			if _, err := e.RecordReport(turns, result); !errors.Is(err, automations.ErrNotTurn) {
				t.Fatalf("late report: %v", err)
			}
			v, _ = e.Get(job.Name)
			call := v.History(true)[0].Calls[0]
			if call.Work == nil || call.Report == nil || call.Report.State != "done" || !call.Progress.ObservedWait || call.Progress.Phase != "ended" {
				t.Fatalf("call: %+v", call)
			}
			if work[0].Calls[0].Report != nil {
				t.Fatal("mutated previously published view")
			}
		})
	}
}

func TestEditPreservesRuntimeStateAndRejectsStaleWriters(t *testing.T) {
	job := every("review", time.Hour)
	e, _ := newEngine(t)
	created, err := e.Add(job, start)
	if err != nil {
		t.Fatal(err)
	}
	run := begin(t, e, automations.Occurrence{Automation: job.Name}, start, nil)
	if _, err := e.SetPaused(job.Name, true); err != nil {
		t.Fatal(err)
	}
	text := "review carefully"
	changes := automations.Changes{Prompt: &text}
	writer := automations.Creator{Kind: "agent", Agent: "a3"}
	updated, err := e.Update(job.Name, created.Revision, changes, writer)
	if err != nil || updated.Prompt != text || updated.Revision == created.Revision || updated.Editor != writer || updated.Creator != created.Creator || updated.Pause != automations.PausedByUser || len(updated.Acted) != 1 || updated.Running != run.ID {
		t.Fatalf("edit %+v: %v", updated, err)
	}
	finish(t, run, automations.Done)
	if _, err := e.Update(job.Name, created.Revision, changes, writer); !errors.Is(err, automations.ErrStale) {
		t.Fatalf("stale: %v", err)
	}
	if _, err := e.Configure([]automations.Automation{job}, start); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Update(job.Name, updated.Revision, changes, writer); !errors.Is(err, automations.ErrShadowed) {
		t.Fatalf("shadow: %v", err)
	}
	if _, err := e.Configure(nil, start); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Remove(job.Name, start); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Add(job, start); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Update(job.Name, updated.Revision, changes, writer); !errors.Is(err, automations.ErrStale) {
		t.Fatalf("replacement: %v", err)
	}
}

func TestWorkOverflowAndCompletedRunsHaveSeparateLimits(t *testing.T) {
	job := every("poll", time.Hour)
	e, _ := newEngine(t, job)
	occ := automations.Occurrence{Automation: job.Name}
	for i := range 21 {
		run := begin(t, e, occ, start.Add(time.Duration(i)*time.Hour), nil)
		finish(t, run, automations.Done, fmt.Sprintf("m%d", i))
	}
	for i := range 21 {
		run := begin(t, e, occ, start.Add(time.Duration(i+21)*time.Hour), nil)
		finish(t, run, automations.Done)
	}
	for i := range 25 {
		run := begin(t, e, occ, start.Add(time.Duration(i+42)*time.Hour), nil)
		finish(t, run, automations.Skipped)
	}
	v, _ := e.Get(job.Name)
	history := v.History(true)
	if !v.WorkOverflow || len(history) != 40 || len(v.History(false)) != 20 || len(v.Runs) != 60 || history[0].Calls[0].Send != "m1" {
		t.Fatalf("overflow %v; work %d, total %d", v.WorkOverflow, len(history), len(v.Runs))
	}
}

func TestARejectedSaveDoesNotPublishAnEdit(t *testing.T) {
	fail := false
	e := automations.New("box", automations.Saved{}, func(automations.Saved) error {
		if fail {
			return errors.New("disk full")
		}
		return nil
	}, start)
	a, err := e.Add(every("review", time.Hour), start)
	if err != nil {
		t.Fatal(err)
	}
	fail = true
	replacement := "a different instruction"
	if _, err := e.Update(a.Name, a.Revision, automations.Changes{Prompt: &replacement}, automations.Creator{}); err == nil {
		t.Fatal("saved despite failure")
	}
	if got, _ := e.Get(a.Name); got.Prompt != a.Prompt || got.Revision != a.Revision {
		t.Fatalf("published %+v", got)
	}
}
