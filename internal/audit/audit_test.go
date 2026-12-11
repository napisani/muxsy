package audit

import (
	"strings"
	"testing"
)

func TestBoundedDetailKeepsOnlyWholeCharacters(t *testing.T) {
	for _, r := range []string{"é", "界", "😀"} {
		for remaining := 0; remaining < len(r); remaining++ {
			prefix := strings.Repeat("x", MaxDetail-remaining)
			got := (Entry{Detail: prefix + r + "tail"}).Bounded()
			if got.Detail != prefix+"…" {
				t.Fatalf("cut %q with %d bytes left: tail %q", r, remaining, got.Detail[len(prefix):])
			}
		}
	}
}
