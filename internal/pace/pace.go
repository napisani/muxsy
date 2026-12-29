// Package pace sets how fast muxsy's own waits pass. A released muxsy runs at
// their full length; the end-to-end suite links its build with a higher rate,
// so that a test of what happens after ten seconds need not take ten.
//
// Only a wait that decides what muxsy does next goes through it. A timeout
// that bounds a failure stays as it is: a busy machine needs all of it.
package pace

import (
	"strconv"
	"time"
)

// rate is set with -ldflags "-X github.com/napisani/muxsy/internal/pace.rate=4".
var rate = "1"

// Of is d at this build's rate.
func Of(d time.Duration) time.Duration {
	by, err := strconv.Atoi(rate)
	if err != nil || by < 1 {
		return d
	}
	return d / time.Duration(by)
}
