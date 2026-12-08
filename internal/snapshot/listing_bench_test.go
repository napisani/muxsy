package snapshot

import (
	"strconv"
	"testing"

	"github.com/napisani/muxsy/internal/hook"
)

// BenchmarkListingPayloads builds the hook tables of a 200-session rebuild,
// which shares session.listing's 500 ms budget with the hooks themselves.
func BenchmarkListingPayloads(b *testing.B) {
	sessions := make([]Session, 200)
	for index := range sessions {
		sessions[index] = Session{ID: "$" + strconv.Itoa(index), Name: "session-" + strconv.Itoa(index), Category: "PR"}
	}
	for b.Loop() {
		for _, session := range sessions {
			_ = hook.TableOf(Listing.Payload(session))
		}
	}
}
