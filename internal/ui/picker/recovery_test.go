package picker

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/ui/picker/core"
)

func TestTheOpenRecoveryMenuGainsAPromptFoundUnsent(t *testing.T) {
	failed := func(resend bool) api.SessionList {
		return api.SessionList{Categories: defaultCategories, All: []Row{{Host: api.LocalHost, ID: "$1", Name: "app", Windows: []api.Window{{
			ID: "@1", Panes: []api.Pane{{ID: "%1", Dead: true, Failure: &api.LaunchFailure{Run: "a1", Kind: "pi", Startup: true, Retry: true, Resend: resend}}},
		}}}}}
	}
	model := newModelFromSnapshot(failed(false), &fakeActions{})
	model, cmd := keys(t, model, key("u"))
	model = settle(t, model, cmd)
	model, _ = keys(t, model, special(tea.KeyDown))
	if model.recovery == nil || len(model.recovery.choices) != 3 {
		t.Fatalf("menu: %+v", model.recovery)
	}
	chosen := model.recovery.choices[model.recovery.index]
	updated, _ := model.Update(core.SnapshotChanged{Current: failed(true)})
	model = asModel(t, updated)
	if menu := model.recovery; len(menu.choices) != 4 || !menu.choices[1].params.Resend {
		t.Fatalf("the unsent prompt is not offered: %+v", menu)
	}
	if got := model.recovery.choices[model.recovery.index]; got != chosen {
		t.Fatalf("the choice moved from %q to %q", chosen.label, got.label)
	}
}
