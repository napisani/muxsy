package present

import (
	"encoding/json"
	"os"
	"slices"
	"testing"

	"github.com/napisani/muxsy/api"
)

// The web page orders its inbox from the same fixture
// (web/pages/inbox/inbox.test.ts), so the two clients cannot drift apart.
func TestTheInboxOrdersTheSharedFixtureAsTheWebPageDoes(t *testing.T) {
	var fixture struct {
		List api.SessionList `json:"list"`
		Want []string        `json:"want"`
	}
	data, err := os.ReadFile("testdata/inbox.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, row := range Inbox(fixture.List) {
		got = append(got, Qualified(AgentHost(row.Agent), row.Agent.ID))
	}
	if !slices.Equal(got, fixture.Want) {
		t.Fatalf("got %q, want %q", got, fixture.Want)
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
