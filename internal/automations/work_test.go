package automations

import (
	"testing"
	"time"

	"github.com/napisani/muxsy/internal/agents"
)

func TestWorkFollowsEachSendOnceAcrossRestart(t *testing.T) {
	now := time.Now()
	const key = "config/nightly"
	saved := Saved{States: map[string]State{key: {Runs: []Run{{ID: "r1", Ended: now, Calls: []Call{{Send: "m1"}, {Fn: "alert"}, {Send: "m2"}}}}}}}
	writes := 0
	e := New("box", saved, func(next Saved) error { saved = next; writes++; return nil }, now)
	before := saved.States[key].Runs[0]
	span := agents.Activity{LastStarted: now, LastEnded: now.Add(time.Second), LastUsage: &agents.TurnUsage{Input: 10, Output: 2}}
	if err := e.RecordTurns(map[string]agents.Activity{"m1": span}); err != nil {
		t.Fatal(err)
	}
	if _, ok := saved.States[key].Runs[0].AgentWork(); ok || before.Calls[0].Work != nil {
		t.Fatal("published a partial run or changed an old snapshot")
	}
	span.LastEnded = now.Add(2 * time.Second)
	for range 2 {
		if err := e.RecordTurns(map[string]agents.Activity{"m1": span, "m2": span}); err != nil {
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
