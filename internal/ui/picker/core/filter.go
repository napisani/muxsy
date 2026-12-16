package core

import (
	"strconv"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/ui/present"
)

// FilterRows keeps the rows whose name, quick-jump tag, remote Host name or
// pull request number matches the search.
func FilterRows(rows []api.Session, query string, tag func(api.SessionRef) string) []api.Session {
	if query == "" {
		return append([]api.Session(nil), rows...)
	}
	filtered := make([]api.Session, 0, len(rows))
	for _, row := range rows {
		host, pr := "", ""
		if row.Ref().Remote() {
			host = row.Host
		}
		if number := row.Metadata.PullRequest.Number; number > 0 {
			pr = strconv.Itoa(number)
		}
		if present.SearchMatches(query, row.Name, tag(row.Ref()), host, pr) {
			filtered = append(filtered, row)
		}
	}
	return filtered
}
