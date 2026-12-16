package core

import (
	"encoding/json"
	"os"
	"slices"
	"testing"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/ui/picker/sortorder"
	"github.com/napisani/muxsy/internal/ui/present"
)

func TestSkillSuggestionsMatchTheWebPage(t *testing.T) {
	var fixture struct {
		Names []string `json:"names"`
		Cases []struct {
			Query string   `json:"query"`
			Want  []string `json:"want"`
		} `json:"cases"`
	}
	data, err := os.ReadFile("testdata/skills.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	var skills []api.AgentSkill
	for _, name := range fixture.Names {
		skills = append(skills, api.AgentSkill{Name: name})
	}
	for _, tc := range fixture.Cases {
		var got []string
		for _, skill := range matchingSkills(skills, tc.Query) {
			got = append(got, skill.Name)
		}
		if !slices.Equal(got, tc.Want) {
			t.Errorf("query %q: got %q, want %q", tc.Query, got, tc.Want)
		}
	}
}

func TestAutomationOrderAndFilterMatchTheWebPage(t *testing.T) {
	var fixture struct {
		Self        string           `json:"self"`
		Automations []api.Automation `json:"automations"`
		Cases       []struct {
			Query string   `json:"query"`
			Want  []string `json:"want"`
		} `json:"cases"`
	}
	data, err := os.ReadFile("testdata/automations.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	c := New(Deps{Self: fixture.Self}, api.SessionList{}, nil)
	c.Apply(AutomationsLoaded{List: api.AutomationList{Automations: fixture.Automations}})
	for _, tc := range fixture.Cases {
		var got []string
		for _, job := range c.AutomationList(tc.Query) {
			got = append(got, job.Address)
		}
		if !slices.Equal(got, tc.Want) {
			t.Errorf("query %q: got %q, want %q", tc.Query, got, tc.Want)
		}
	}
}

// The web page filters and sorts the same fixture
// (web/pages/sessions/sessions.test.ts), so the two clients cannot drift apart.
func TestTheSharedFixtureFiltersAndSortsAsTheWebPageDoes(t *testing.T) {
	var fixture struct {
		Sessions []api.Session `json:"sessions"`
		Cases    []struct {
			Order string   `json:"order"`
			Query string   `json:"query"`
			Want  []string `json:"want"`
		} `json:"cases"`
	}
	data, err := os.ReadFile("testdata/order.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	rows := slices.Clone(fixture.Sessions)
	present.ByRecency(rows)
	for _, c := range fixture.Cases {
		filtered := FilterRows(rows, c.Query, func(api.SessionRef) string { return "" })
		got := []string{}
		for _, row := range SortRows(filtered, sortorder.Parse(c.Order)) {
			got = append(got, row.Name)
		}
		if !slices.Equal(got, c.Want) {
			t.Errorf("%s %q: got %q, want %q", c.Order, c.Query, got, c.Want)
		}
	}
}
