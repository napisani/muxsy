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

func TestApplyReportsOnlyChangesAndMarksTheSource(t *testing.T) {
	agent := &Agent{Restored: true, State: Working, Source: Liveness}
	if !agent.Apply(toolReporter{}, Event{Event: "tool", Tool: "Bash"}, at) || agent.Restored {
		t.Fatalf("confirming a restored agent: restored=%v", agent.Restored)
	}
	if agent.Apply(toolReporter{}, Event{Event: "tool", Tool: "Read"}, at) {
		t.Fatal("a tool call changed nothing visible")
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
