package present

import (
	"encoding/json"
	"os"
	"slices"
	"testing"

	"github.com/napisani/muxsy/api"
)

func TestTheInboxFiltersAndOrdersTheSharedFixtureAsTheWebPageDoes(t *testing.T) {
	var fixture struct {
		List    api.SessionList `json:"list"`
		Grouped []struct {
			Address  string `json:"address"`
			Category string `json:"category"`
		} `json:"grouped"`
		Cases []struct {
			Query string   `json:"query"`
			Want  []string `json:"want"`
		} `json:"cases"`
	}
	data, err := os.ReadFile("testdata/inbox.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	rows := Inbox(fixture.List)
	categories := fixture.List.Categories
	grouped := InboxByCategory(rows, categories)
	if len(grouped) != len(fixture.Grouped) {
		t.Fatalf("grouped inbox has %d rows, want %d", len(grouped), len(fixture.Grouped))
	}
	for index, row := range grouped {
		address := Qualified(AgentHost(row.Agent), row.Agent.ID)
		category := InboxCategoryName(categories, row.CategoryIndex(categories))
		if want := fixture.Grouped[index]; address != want.Address || category != want.Category {
			t.Errorf("row %d: got %s in %s, want %s in %s", index, address, category, want.Address, want.Category)
		}
	}
	for _, sample := range fixture.Cases {
		got := []string{}
		for _, row := range rows {
			if row.MatchesSearch(sample.Query) {
				got = append(got, Qualified(AgentHost(row.Agent), row.Agent.ID))
			}
		}
		if !slices.Equal(got, sample.Want) {
			t.Errorf("query %q: got %q, want %q", sample.Query, got, sample.Want)
		}
	}
}

// The web page draws each agent's state with the icon the picker does, from
// one fixture (web/model/present.test.ts).
func TestIconsMatchTheSharedFixture(t *testing.T) {
	var fixture struct {
		Cases []struct {
			Agent api.Agent `json:"agent"`
			Icon  string    `json:"icon"`
		} `json:"cases"`
	}
	data, err := os.ReadFile("testdata/icons.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	for _, sample := range fixture.Cases {
		if got := Icon(sample.Agent); got != sample.Icon {
			t.Errorf("%+v: %q, want %q", sample.Agent, got, sample.Icon)
		}
	}
}

// The web page shows who started an agent and its labels from the same
// fixture (web/model/present.test.ts).
func TestOriginMatchesTheSharedFixture(t *testing.T) {
	var fixture struct {
		Cases []struct {
			Agent  api.Agent `json:"agent"`
			Origin string    `json:"origin"`
		} `json:"cases"`
	}
	data, err := os.ReadFile("testdata/origin.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	for _, sample := range fixture.Cases {
		if got := Origin(sample.Agent.Initiator, sample.Agent.Labels); got != sample.Origin {
			t.Errorf("%+v: %q, want %q", sample.Agent, got, sample.Origin)
		}
	}
}

// The web page names windows and their programs from the same fixture
// (web/model/present.test.ts).
func TestWindowNamesMatchTheSharedFixture(t *testing.T) {
	var fixture struct {
		Agents []api.Agent `json:"agents"`
		Cases  []struct {
			Name       string     `json:"name"`
			Host       string     `json:"host"`
			Window     api.Window `json:"window"`
			WindowName string     `json:"window_name"`
			Program    string     `json:"program"`
		} `json:"cases"`
	}
	data, err := os.ReadFile("testdata/windows.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	for _, sample := range fixture.Cases {
		agents := IndexAgents(fixture.Agents)
		name := WindowName(sample.Host, sample.Window, agents)
		program := PaneProgram(sample.Host, sample.Window.Panes[0], agents)
		if name != sample.WindowName || program != sample.Program {
			t.Errorf("%s: window %q program %q, want %q %q", sample.Name, name, program, sample.WindowName, sample.Program)
		}
	}
}
