package core

import (
	"strconv"
	"strings"

	"github.com/napisani/muxsy/api"
)

// FilterRows keeps the rows whose name, quick-jump tag, remote Host name or
// pull request number contains query, ignoring case.
func FilterRows(rows []api.Session, query string, tag func(api.SessionRef) string) []api.Session {
	if query == "" {
		return append([]api.Session(nil), rows...)
	}
	query = strings.ToLower(query)
	filtered := make([]api.Session, 0, len(rows))
	for _, row := range rows {
		prNumber := row.Metadata.PullRequest.Number
		if strings.Contains(strings.ToLower(row.Name), query) ||
			strings.Contains(strings.ToLower(tag(row.Ref())), query) ||
			(row.Ref().Remote() && strings.Contains(strings.ToLower(row.Host), query)) ||
			(prNumber > 0 && strings.Contains(strconv.Itoa(prNumber), query)) {
			filtered = append(filtered, row)
		}
	}
	return filtered
}
