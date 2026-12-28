package core

import (
	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/ui/present"
)

// tabs are the category facet's values as quick filters: names are the
// configured ones, and shown adds the fallback while a Session is under it.
type tabs struct {
	names []string
	shown []string
}

func newTabs(facets present.Facets, rows []api.Session) tabs {
	values := make([]present.FacetValues, len(rows))
	for index, row := range rows {
		values[index] = row.Facets
	}
	return tabs{names: facets.Values(api.FacetCategory), shown: facets.Tabs(api.FacetCategory, values)}
}

// A stale UI selection is not a dangling Session assignment.
func (t tabs) Selected(value string) string { return t.Next(value, 0) }

func (t tabs) Next(value string, delta int) string {
	count := len(t.shown)
	if count == 0 {
		return ""
	}
	return t.shown[(max(present.IndexFold(t.shown, value), 0)+delta+count)%count]
}
