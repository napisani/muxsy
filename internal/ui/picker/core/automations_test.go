package core_test

import (
	"testing"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/ui/picker/core/coretest"
)

func TestHistoryStripsTerminalControlsFromExpectations(t *testing.T) {
	const address = "mbp/review"
	fake := &coretest.Fake{RunsOf: map[string][]api.AutomationRun{address: {{ID: "r1", Expect: "\x1b[8mhidden\x1b[0m"}}}}
	c := fake.NewCore(api.SessionList{})
	c.Apply(c.LoadRuns(address, "work")())
	if runs, _, err := c.Runs(address); err != nil || len(runs) != 1 || runs[0].Expect != "[8mhidden[0m" {
		t.Fatalf("runs=%v err=%v", runs, err)
	}
}

func TestLateHistoryCannotReplaceAFinishedRun(t *testing.T) {
	const address = "mbp/review"
	fake := &coretest.Fake{RunsOf: map[string][]api.AutomationRun{address: {{ID: "r1"}}}}
	c := fake.NewCore(api.SessionList{})
	before := c.LoadRuns(address, "")()
	fake.RunsOf[address] = []api.AutomationRun{{ID: "r1", Outcome: api.RunDone}}
	c.Apply(c.LoadRuns(address, "")())
	if c.Apply(before) {
		t.Fatal("accepted a stale read after the run finished")
	}
	if runs, _, err := c.Runs(address); err != nil || len(runs) != 1 || runs[0].Outcome != api.RunDone {
		t.Fatalf("runs=%v err=%v", runs, err)
	}
}

// One listing is in flight at a time; a notice during it asks for one more.
func TestNoticesDuringAListingAskForOneMore(t *testing.T) {
	fake := &coretest.Fake{AutomationsListed: api.AutomationList{Automations: []api.Automation{{Address: "mbp/a"}}}}
	c := fake.NewCore(api.SessionList{})
	first := c.LoadAutomations()
	if first == nil || c.LoadAutomations() != nil || c.LoadAutomations() != nil || !c.ListAgain() {
		t.Fatal("a second listing started while the first was in flight")
	}
	c.Apply(first())
	if loaded, err := c.AutomationsLoadedOnce(); !loaded || err != nil || len(c.AutomationList("")) != 1 {
		t.Fatalf("loaded=%v err=%v", loaded, err)
	}
	if again := c.LoadAutomations(); again == nil || c.ListAgain() {
		t.Fatal("the listing asked for after the first did not start")
	}
}
