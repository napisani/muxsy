package present

import (
	"cmp"
	"strconv"
)

// CompareReviews orders two reviews' IDs: by number when their host numbers
// them, else as text.
func CompareReviews(a, b string) int {
	left, errLeft := strconv.Atoi(a)
	right, errRight := strconv.Atoi(b)
	if errLeft == nil && errRight == nil {
		return cmp.Compare(left, right)
	}
	return cmp.Compare(a, b)
}
