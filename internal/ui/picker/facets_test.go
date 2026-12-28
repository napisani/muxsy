package picker

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/facets/facetstest"
	"github.com/napisani/muxsy/internal/ui/picker/core"
)

// facetRows are two sessions on two hosts, one labelled twice over: by the
// session and, with another value, by its agent.
func facetRows() api.SessionList {
	web, agent := withAgent(Row{Host: api.LocalHost, ID: "$1", Name: "web", Labels: map[string]string{"area": "ui"}}, "%1", api.AgentWorking, "")
	agent.Labels = map[string]string{"area": "api"}
	return facetstest.List(api.SessionList{
		All:    []Row{web, {Host: "beta", ID: "$2", Name: "db"}},
		Agents: []api.Agent{agent},
	})
}

func TestTheFilterMenuNarrowsTheSessionsAndSaysSo(t *testing.T) {
	fake := &fakeActions{}
	model := newModelFromSnapshot(facetRows(), fake)
	model.width, model.height = 120, 30
	model, _ = keys(t, model, key("f"))
	menu := plain(model.View().Content)
	for _, want := range []string{"Filter · group by: none", "Host", "[ ] beta  1", "[ ] local  1", "area", "[ ] api  1", "[ ] ui  1", "No area"} {
		if !strings.Contains(menu, want) {
			t.Fatalf("the menu misses %q:\n%s", want, menu)
		}
	}
	if strings.Contains(menu, "Category") {
		t.Fatalf("the tabs already choose a category:\n%s", menu)
	}
	// The first choice is beta.
	model, cmd := keys(t, model, key("space"))
	model = settle(t, model, cmd)
	model, _ = keys(t, model, special(tea.KeyEscape))
	content := plain(model.View().Content)
	if !strings.Contains(content, "host=beta") || !strings.Contains(content, "db") || strings.Contains(content, "web") {
		t.Fatalf("the list is not narrowed to beta:\n%s", content)
	}
	if writes := fake.Writes(core.SettingSessionsFilter); !slices.Equal(writes, []string{`{"host":["beta"]}`}) {
		t.Fatalf("the choice was not remembered: %q", writes)
	}
	model, cmd = keys(t, model, key("f"), key("X"))
	model = settle(t, model, cmd)
	model, _ = keys(t, model, special(tea.KeyEscape))
	if content := plain(model.View().Content); !strings.Contains(content, "web") {
		t.Fatalf("clearing did not bring web back:\n%s", content)
	}
}

func TestASessionWithTwoValuesIsListedUnderEach(t *testing.T) {
	model := newModelFromSnapshot(facetRows(), &fakeActions{})
	model.width, model.height = 120, 30
	// host, state, then the label: nothing has a repo or names its kind.
	for range 3 {
		var cmd tea.Cmd
		model, cmd = keys(t, model, key("b"))
		model = settle(t, model, cmd)
	}
	content := plain(model.View().Content)
	for _, want := range []string{"by area", "api (1)", "ui (1)", "No area (1)"} {
		if !strings.Contains(content, want) {
			t.Fatalf("grouping misses %q:\n%s", want, content)
		}
	}
	if strings.Count(content, "web") != 2 {
		t.Fatalf("web is not under both values:\n%s", content)
	}
	// The selection stays on the group it moved to.
	model, _ = keys(t, model, key("j"))
	if model.cursor != 1 || model.selectedGroup != "ui" {
		t.Fatalf("cursor=%d group=%q", model.cursor, model.selectedGroup)
	}
}

func TestLSetsALabelOnTheSelectedSession(t *testing.T) {
	fake := &fakeActions{}
	model := newModelFromSnapshot(facetRows(), fake)
	model.width, model.height = 120, 30
	model, _ = keys(t, model, key("L"))
	if content := plain(model.View().Content); !strings.Contains(content, "Label web [area=ui]") {
		t.Fatalf("no prompt with the labels held:\n%s", content)
	}
	model, cmd := keys(t, model, key("j"), key("="), key("x"), special(tea.KeyEnter))
	model = settle(t, model, cmd)
	if !slices.Equal(fake.Labelled, []string{"$1 j=x"}) {
		t.Fatalf("labelled %q", fake.Labelled)
	}
}
