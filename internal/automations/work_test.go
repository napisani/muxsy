package automations

import (
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/delivery"
)

func TestCompletedTurnRetriesAfterStorageFailure(t *testing.T) {
	now := time.Now()
	const key = "config/digest"
	saved := Saved{States: map[string]State{key: {Runs: []Run{{ID: "r1", Ended: now, Calls: []Call{{Send: "m1"}}}}}}}
	writes := 0
	e := New("box", saved, func(next Saved) error {
		writes++
		if writes == 1 {
			return errors.New("disk full")
		}
		saved = next
		return nil
	}, now)
	span := agents.Activity{LastStarted: now, LastEnded: now.Add(time.Second)}
	if err := e.RecordTurns(map[string]delivery.TurnObservation{"m1": {Phase: delivery.TurnEnded, Activity: span}}); !errors.Is(err, ErrSave) {
		t.Fatalf("save: %v", err)
	}
	for range 2 {
		if err := e.RecordTurns(nil); err != nil {
			t.Fatal(err)
		}
	}
	run := New("box", saved, nil, now).saved.States[key].Runs[0]
	if w, ok := run.AgentWork(); !ok || w.DurationMS != 1000 || writes != 2 {
		t.Fatalf("writes=%d work=%+v", writes, w)
	}
	run.Ended = time.Time{}
	if _, ok := run.AgentWork(); ok {
		t.Fatal("program can still send more prompts")
	}
}

func TestInterruptedProgramUsesAFinishedSlot(t *testing.T) {
	now := time.Now()
	state := State{Running: "active"}
	for i := range runsKept {
		state.Runs = append(state.Runs, Run{ID: "r" + strconv.Itoa(i), Outcome: Done, Ended: now})
	}
	state.Runs = append(state.Runs, Run{ID: state.Running})
	e := New("box", Saved{States: map[string]State{"config/a": state}}, nil, now)
	if got := e.saved.States["config/a"].History(true); len(got) != runsKept || got[len(got)-1].Outcome != Interrupted {
		t.Fatalf("history: %+v", got)
	}
}

func TestWorkFollowsEachSendOnceAcrossRestart(t *testing.T) {
	now := time.Now()
	const key = "config/nightly"
	saved := Saved{States: map[string]State{key: {Runs: []Run{{ID: "r1", Ended: now, Calls: []Call{{Send: "m1"}, {Fn: "alert"}, {Send: "m2"}}}}}}}
	writes := 0
	e := New("box", saved, func(next Saved) error { saved = next; writes++; return nil }, now)
	before := saved.States[key].Runs[0]
	span := agents.Activity{LastStarted: now, LastEnded: now.Add(time.Second), LastUsage: &agents.TurnUsage{Input: 10, Output: 2}}
	if err := e.RecordTurns(map[string]delivery.TurnObservation{"m1": {Activity: span, Phase: "ended"}}); err != nil {
		t.Fatal(err)
	}
	if _, ok := saved.States[key].Runs[0].AgentWork(); ok || before.Calls[0].Work != nil {
		t.Fatal("published a partial run or changed an old snapshot")
	}
	span.LastEnded = now.Add(2 * time.Second)
	for range 2 {
		if err := e.RecordTurns(map[string]delivery.TurnObservation{"m1": {Activity: span, Phase: "ended"}, "m2": {Activity: span, Phase: "ended"}}); err != nil {
			t.Fatal(err)
		}
	}
	restored := New("box", saved, nil, now)
	run := restored.saved.States[key].Runs[0]
	work, ok := run.AgentWork()
	if !ok || writes != 2 || work.DurationMS != 3000 || work.Tokens == nil || work.Tokens.Input != 20 || work.Tokens.Output != 4 {
		t.Fatalf("writes %d, work %+v", writes, work)
	}
	run.Calls = []Call{{Work: &work, Send: "m1"}, {Work: &Work{DurationMS: 200}, Send: "m2"}}
	if w, ok := run.AgentWork(); !ok || w.DurationMS != 3200 || w.Tokens != nil {
		t.Fatalf("partial usage: %+v", w)
	}
}
