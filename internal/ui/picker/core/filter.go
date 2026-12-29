package core

import (
	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/ui/present"
)

// FilterRows keeps the rows the search matches: those it finds by name,
// quick-jump tag, remote Host or review ID first, then those it
// finds only by their project, branch, category, labels or review
// title, so that Enter still opens the session a person named.
func FilterRows(rows []api.Session, query string, tag func(api.SessionRef) string) []api.Session {
	if query == "" {
		return append([]api.Session(nil), rows...)
	}
	filtered := make([]api.Session, 0, len(rows))
	var byFact []api.Session
	for _, row := range rows {
		switch {
		case present.SearchMatches(query, append(present.SearchNames(row), tag(row.Ref()))...):
			filtered = append(filtered, row)
		case present.FactsMatch(query, present.SearchFacts(row)):
			byFact = append(byFact, row)
		}
	}
	return append(filtered, byFact...)
}
