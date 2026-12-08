package core_test

import (
	"testing"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/ui/picker/core/coretest"
)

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
