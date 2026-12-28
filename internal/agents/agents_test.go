package agents

import (
	"testing"
	"time"
)

var at = time.Date(2026, 11, 19, 10, 0, 0, 0, time.UTC)

// toolReporter works on "tool" reports and settles on "done" ones.
type toolReporter struct{}

func (toolReporter) Report(a *Agent, event Event) {
	switch event.Event {
	case "tool":
		a.Tool = event.Tool
		a.Set(Working, "")
	case "done":
		a.End("", OK)
	}
}

func TestOnlyAChangedSelectionMovesItsTimestamp(t *testing.T) {
	var agent Agent
	first := Event{Event: SelectionEvent, Selection: Tuning{Model: "model", Effort: "high"}}
	agent.Apply(toolReporter{}, first, at)
	later := at.Add(time.Minute)
	for _, selection := range []Tuning{first.Selection, {Model: "model"}, {Model: "bad\nname"}, {Effort: "hi\x1bgh"}} {
		if agent.Apply(toolReporter{}, Event{Event: SelectionEvent, Selection: selection}, later) ||
			agent.Selection != first.Selection || agent.SelectionSince != at {
			t.Fatalf("selection %+v disturbed the observation: %+v", selection, agent)
		}
	}
	agent.Apply(toolReporter{}, Event{Event: SelectionEvent, Selection: Tuning{Effort: "off"}}, later)
	if agent.SelectionSince != later || agent.Selection.Model != "model" || agent.Selection.Effort != "off" {
		t.Fatalf("effort change: %+v", agent)
	}
}

func TestApplyReportsOnlyChangesAndMarksTheSource(t *testing.T) {
	agent := &Agent{Restored: true, State: Working, Source: Liveness}
	if !agent.Apply(toolReporter{}, Event{Event: "tool", Tool: "Bash"}, at) || agent.Restored {
		t.Fatalf("confirming a restored agent: restored=%v", agent.Restored)
	}
	if !agent.Apply(toolReporter{}, Event{Event: "tool", Tool: "Read"}, at) || agent.Activity.LastTool != "Read" {
		t.Fatal("a different tool must update visible activity")
	}
	if !agent.Apply(toolReporter{}, Event{Event: "done", Transcript: "/t", PID: 7}, at) || agent.Source != Hook || !agent.Since.Equal(at) {
		t.Fatalf("agent=%+v", agent)
	}
	if agent.Transcript != "/t" || agent.PID != 7 || agent.Settles != 1 {
		t.Fatalf("agent=%+v", agent)
	}
	if !agent.Exit(at) || agent.Exit(at) || agent.Source != Liveness {
		t.Fatalf("exit=%+v", agent)
	}
}

func TestTurnUsageBelongsOnlyToTheCompletedTurn(t *testing.T) {
	var a Agent
	for i, u := range []*TurnUsage{{Input: 13, Output: 2}, nil, {Input: -1}, {}} {
		a.Apply(replier{}, Event{Event: "start"}, at)
		a.Apply(replier{}, Event{Event: "stop", Resources: ResourceReport{TurnUsage: u}}, at.Add(time.Second))
		if u != nil && u.Input < 0 {
			u = nil
		}
		if a.Activity.LastUsage != u || a.Activity.LastStarts != uint64(i+1) {
			t.Fatalf("turn %d: %+v", i, a.Activity)
		}
	}
}

func TestTimingSpansToolsAndQuestionsButNotMissingStarts(t *testing.T) {
	var a Agent
	a.Apply(replier{}, Event{Event: "start", Turn: "one"}, at)
	a.Apply(toolReporter{}, Event{Event: "tool", Tool: "read"}, at.Add(time.Second))
	a.Set(AwaitingInput, "")
	a.Apply(replier{}, Event{Event: SelectionEvent, Selection: Tuning{Model: "test"}}, at.Add(2*time.Second))
	if a.Activity.TurnStarted != at || a.Activity.LastActivity != at.Add(time.Second) || a.Activity.ToolAt != a.Activity.LastActivity {
		t.Fatalf("mid-turn %+v", a.Activity)
	}
	a.Apply(replier{}, Event{Event: "stop"}, at.Add(time.Minute))
	if !a.Activity.TurnStarted.IsZero() || a.Activity.LastStarted != at || a.Activity.LastEnded != at.Add(time.Minute) {
		t.Fatalf("settled %+v", a.Activity)
	}
	a.Set(Working, "")
	a.Apply(replier{}, Event{Event: "stop"}, at.Add(2*time.Minute))
	if !a.Activity.LastStarted.IsZero() || a.Activity.LastEnded != at.Add(2*time.Minute) {
		t.Fatalf("invented start %+v", a.Activity)
	}
}

// replier starts a turn on "start", and reports the answer on "stop".
type replier struct{}

func (replier) Report(a *Agent, event Event) {
	switch event.Event {
	case "start":
		a.Start(event.Turn)
	case "stop", "interrupt":
		a.End("", OK)
	}
}

func TestATurnThatReportsNoAnswerDoesNotShowTheLastOnes(t *testing.T) {
	agent := &Agent{}
	agent.Apply(replier{}, Event{Event: "start", Turn: "t1"}, at)
	agent.Apply(replier{}, Event{Event: "stop", Reply: "first"}, at)
	if agent.Reply != "first" {
		t.Fatalf("reply=%q", agent.Reply)
	}
	agent.Apply(replier{}, Event{Event: "start", Turn: "t2"}, at)
	agent.Apply(replier{}, Event{Event: "interrupt"}, at)
	if agent.Reply != "" {
		t.Fatalf("an interrupted turn shows the previous answer %q", agent.Reply)
	}
}
