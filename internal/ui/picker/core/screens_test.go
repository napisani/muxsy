package core_test

import (
	"errors"
	"testing"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/ui/picker/core"
	"github.com/napisani/muxsy/internal/ui/picker/core/coretest"
)

// Each screen keeps its own mode: the sessions' normal mode survives a trip
// to the automations, whose filter mode survives the trip back.
func TestEachScreenKeepsItsModeAcrossSwitches(t *testing.T) {
	c := open(&coretest.Fake{}, local("$1", "web"))
	steps := []struct {
		name string
		do   func()
		want core.Mode
	}{
		{"opened", func() {}, core.ModeInsert},
		{"esc", func() { c.TypeFilter(false) }, core.ModeNormal},
		{"inbox", func() { c.ShowScreen(core.ScreenInbox) }, core.ModeInbox},
		{"a from the inbox", func() { c.ShowScreen(core.ScreenAutomations) }, core.ModeAutomations},
		{"/ over the automations", func() { c.TypeFilter(true) }, core.ModeAutomationFilter},
		{"a again", func() { c.ShowScreen(core.ScreenAutomations) }, core.ModeNormal},
		{"a once more", func() { c.ShowScreen(core.ScreenAutomations) }, core.ModeAutomationFilter},
		{"I from the automations", func() { c.ShowScreen(core.ScreenInbox) }, core.ModeInbox},
		{"I again", func() { c.ShowScreen(core.ScreenInbox) }, core.ModeNormal},
	}
	for _, step := range steps {
		step.do()
		if got := c.Mode(); got != step.want {
			t.Fatalf("%s: mode=%s, want %s", step.name, got, step.want)
		}
	}
}

// Help opens over any dialog and closes back to it; a removal to confirm
// takes the keys before the category chooser.
func TestDialogsTakeTheKeysInOrder(t *testing.T) {
	session := local("$1", "web")
	c := open(&coretest.Fake{}, session)
	c.ChooseCategory(session)
	c.AskRemoveSession(session)
	if c.Mode() != core.ModeConfirm {
		t.Fatalf("mode=%s with a removal and a chooser open", c.Mode())
	}
	c.OpenHelp()
	if c.Mode() != core.ModeHelp {
		t.Fatalf("mode=%s with help open", c.Mode())
	}
	c.CloseHelp()
	c.KeepPending()
	if c.Mode() != core.ModeCategoryChooser {
		t.Fatalf("mode=%s once the removal was kept", c.Mode())
	}
	c.CancelChoice()
	if mode := c.Mode(); !mode.Listing() {
		t.Fatalf("mode=%s once every dialog closed", mode)
	}
}

func TestConfirmingStartsTheRemovalItHeld(t *testing.T) {
	session := local("$1", "web")
	c := open(&coretest.Fake{}, session)
	if c.ConfirmPending() != nil {
		t.Fatal("confirming with nothing held started a removal")
	}
	c.AskRemoveSession(session)
	if pending, ok := c.Pending(); !ok || pending.Session == nil || pending.Session.ID != "$1" {
		t.Fatalf("pending=%+v ok=%v", pending, ok)
	}
	if task := c.ConfirmPending(); task == nil || len(c.Removing()) != 1 || c.Mode() == core.ModeConfirm {
		t.Fatalf("task=%v removing=%v mode=%s", task, c.Removing(), c.Mode())
	}

	fake := &coretest.Fake{}
	c = open(fake, session)
	c.ShowScreen(core.ScreenAutomations)
	c.AskRemoveAutomation(api.Automation{Address: "mbp/nightly"})
	task := c.ConfirmPending()
	if task == nil {
		t.Fatal("confirming an automation's removal started nothing")
	}
	if acted, ok := task().(core.AutomationActed); !ok || acted.Address != "mbp/nightly" || acted.Action != core.AutomationRemove {
		t.Fatalf("event=%#v", acted)
	}
}

// A removal held for a Session that goes is dropped, and said once.
func TestARemovalHeldForASessionThatGoesIsDropped(t *testing.T) {
	web, other := local("$1", "web"), local("$2", "api")
	c := open(&coretest.Fake{}, web, other)
	c.AskRemoveSession(web)
	c.Apply(core.SnapshotChanged{Current: api.SessionList{All: []api.Session{other}}})
	if c.Mode() == core.ModeConfirm {
		t.Fatal("the removal of a session that went is still held")
	}
	if gone, ok := c.TakeGone(); !ok || gone.Name != "web" {
		t.Fatalf("gone=%+v ok=%v", gone, ok)
	}
	if _, again := c.TakeGone(); again {
		t.Fatal("the dropped removal was said twice")
	}
}

func TestTheChooserStartsAtTheSessionsCategoryAndWraps(t *testing.T) {
	session := api.Session{Host: api.LocalHost, ID: "$1", Name: "web", Category: "PR"}
	c := open(&coretest.Fake{}, session)
	c.ChooseCategory(c.Rows()[0])
	if choice, _ := c.Choice(); choice.Index != 1 {
		t.Fatalf("chooser opened at %d, want PR", choice.Index)
	}
	c.MoveChoice(-2)
	if choice, _ := c.Choice(); choice.Index != 2 {
		t.Fatalf("choice=%d, want Parked after wrapping", choice.Index)
	}
	task := c.AssignChoice()
	if _, open := c.Choice(); task == nil || open || !c.Busy() {
		t.Fatalf("task=%v open=%v busy=%v", task, open, c.Busy())
	}
	if moved, ok := task().(core.CategoryMoved); !ok || moved.Category != "Parked" {
		t.Fatalf("event=%#v", moved)
	}
}

// An automation notice lists them again only while their screen shows, and
// a refused pause is shown undone by listing again.
func TestAutomationEventsFollowUpOnlyWhereTheyShow(t *testing.T) {
	c := open(&coretest.Fake{})
	if c.FollowUp(core.AutomationsChanged{}) != nil {
		t.Fatal("a notice off the automations screen listed them")
	}
	c.ShowScreen(core.ScreenAutomations)
	if c.FollowUp(core.AutomationsChanged{}) == nil {
		t.Fatal("a notice on the automations screen did not list them")
	}
	c = open(&coretest.Fake{})
	refused := core.AutomationActed{Address: "mbp/a", Action: core.AutomationPause, Err: errors.New("refused")}
	if c.FollowUp(refused) == nil {
		t.Fatal("a refused pause was not listed again")
	}
	if c.FollowUp(core.AutomationActed{Address: "mbp/a", Action: core.AutomationRun}) != nil {
		t.Fatal("a run listed the automations again")
	}
}
