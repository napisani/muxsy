package core

import (
	"sort"
	"strings"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/ui/picker/sortorder"
	"github.com/napisani/muxsy/internal/ui/present"
)

// SortRows orders rows by the Sort Order without mutating its input; recency
// keeps their order, which is most recently attached first.
func SortRows(rows []api.Session, order sortorder.Order) []api.Session {
	result := append([]api.Session(nil), rows...)
	switch order {
	case sortorder.Branch:
		sort.SliceStable(result, func(left, right int) bool {
			leftKey := branchSortKey(result[left])
			rightKey := branchSortKey(result[right])
			if leftKey == rightKey {
				return strings.ToLower(result[left].Name) < strings.ToLower(result[right].Name)
			}
			return leftKey < rightKey
		})
	case sortorder.ByReview:
		sort.SliceStable(result, func(left, right int) bool {
			a, b := result[left].Metadata.Review.ID, result[right].Metadata.Review.ID
			switch {
			case a == b:
				return branchSortKey(result[left]) < branchSortKey(result[right])
			case a == "" || b == "":
				return b == ""
			}
			return present.CompareReviews(a, b) < 0
		})
	}
	return result
}

func branchSortKey(session api.Session) string {
	branch := session.Metadata.Line
	if branch == "" {
		branch = session.Name
	}
	return strings.ToLower(branch)
}
