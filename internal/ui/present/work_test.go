package present

import (
	"encoding/json"
	"os"
	"slices"
	"testing"

	"github.com/napisani/muxsy/api"
)

func TestWorkIsSaidAndMarkedAsTheWebPageDoes(t *testing.T) {
	var fixture struct {
		Cases []struct {
			Work   api.Work         `json:"work"`
			Agents []api.AgentState `json:"agents"`
			Facts  []string         `json:"facts"`
			Marked bool             `json:"marked"`
		} `json:"cases"`
	}
	data, err := os.ReadFile("testdata/work.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	for _, test := range fixture.Cases {
		var agents []api.Agent
		for _, state := range test.Agents {
			agents = append(agents, api.Agent{State: state})
		}
		if facts := OnlyHere(test.Work); !slices.Equal(facts, test.Facts) || test.Work.OnlyHere() != (len(facts) > 0) {
			t.Errorf("%+v: %q", test.Work, facts)
		}
		if marked := len(MarkedWork(test.Work, agents)) > 0; marked != test.Marked {
			t.Errorf("%+v beside %v: marked=%v", test.Work, test.Agents, marked)
		}
	}
}

func TestWorkFactsSayWhatTheReviewNeeds(t *testing.T) {
	got := WorkFacts(api.Metadata{
		Work:   api.Work{Base: "main", Ahead: 2, Behind: 14},
		Review: api.LineReview{Failing: []string{"unit", "lint"}, Comments: 1},
	})
	if want := []string{"2 commits not pushed · 14 commits behind main", "Failing: unit, lint · 1 open comment"}; !slices.Equal(got, want) {
		t.Fatalf("facts=%q", got)
	}
	if got := WorkFacts(api.Metadata{}); len(got) != 0 {
		t.Fatalf("nothing known: %q", got)
	}
}
