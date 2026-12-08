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
