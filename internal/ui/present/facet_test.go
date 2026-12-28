package present_test

import (
	"encoding/json"
	"os"
	"slices"
	"testing"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/ui/present"
)

func TestFacetsFilterAndGroupAsEveryClientDoes(t *testing.T) {
	type row struct {
		ID    string                `json:"id"`
		Parts []map[string][]string `json:"parts"`
	}
	var fixture struct {
		Definitions []api.Facet `json:"definitions"`
		Rows        []row       `json:"rows"`
		Keys        []string    `json:"keys"`
		Matches     []struct {
			Selected present.Selection `json:"selected"`
			IDs      []string          `json:"ids"`
		} `json:"matches"`
		Tabs []struct {
			Key  string   `json:"key"`
			IDs  []string `json:"ids"`
			Tabs []string `json:"tabs"`
		} `json:"tabs"`
		Groups []struct {
			Key string `json:"key"`
			// CONTRACT: encoding/json decodes each group as [value, title, ids].
			Groups [][]any `json:"groups"`
		} `json:"groups"`
	}
	data, err := os.ReadFile("testdata/facets.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	facets := present.NewFacets(fixture.Definitions)
	of := func(r row) present.FacetValues { return present.MergeFacets(r.Parts...) }
	ids := func(rows []row) []string {
		found := []string{}
		for _, r := range rows {
			found = append(found, r.ID)
		}
		return found
	}
	var values []present.FacetValues
	for _, r := range fixture.Rows {
		values = append(values, of(r))
	}
	if keys := facets.Keys(values); !slices.Equal(keys, fixture.Keys) {
		t.Errorf("keys=%v, want %v", keys, fixture.Keys)
	}
	for _, match := range fixture.Matches {
		matched := slices.DeleteFunc(slices.Clone(fixture.Rows), func(r row) bool { return !facets.Matches(of(r), match.Selected) })
		if got := ids(matched); !slices.Equal(got, match.IDs) {
			t.Errorf("%v matched %v, want %v", match.Selected, got, match.IDs)
		}
	}
	for _, want := range fixture.Tabs {
		var rows []present.FacetValues
		for _, r := range fixture.Rows {
			if slices.Contains(want.IDs, r.ID) {
				rows = append(rows, of(r))
			}
		}
		if got := facets.Tabs(want.Key, rows); !slices.Equal(got, want.Tabs) {
			t.Errorf("tabs of %s over %v: %q, want %q", want.Key, want.IDs, got, want.Tabs)
		}
	}
	for _, want := range fixture.Groups {
		var got [][]any
		for _, group := range present.GroupByFacet(facets, fixture.Rows, of, want.Key) {
			got = append(got, []any{group.Value, group.Title, ids(group.Rows)})
		}
		left, _ := json.Marshal(got)
		right, _ := json.Marshal(want.Groups)
		if string(left) != string(right) {
			t.Errorf("grouped by %s:\n%s\nwant:\n%s", want.Key, left, right)
		}
	}
}
