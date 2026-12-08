package core

import (
	"sort"
	"strings"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/ui/picker/sortorder"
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
	case sortorder.PRNumber:
		sort.SliceStable(result, func(left, right int) bool {
			leftNumber := result[left].Metadata.PullRequest.Number
			rightNumber := result[right].Metadata.PullRequest.Number
			if leftNumber == 0 || rightNumber == 0 {
				if leftNumber == rightNumber {
					return branchSortKey(result[left]) < branchSortKey(result[right])
				}
				return rightNumber == 0
			}
			if leftNumber == rightNumber {
				return branchSortKey(result[left]) < branchSortKey(result[right])
			}
			return leftNumber < rightNumber
		})
	}
	return result
}

func branchSortKey(session api.Session) string {
	branch := session.Metadata.Branch
	if branch == "" {
		branch = session.Name
	}
	return strings.ToLower(branch)
}
