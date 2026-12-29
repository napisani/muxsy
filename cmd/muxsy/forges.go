//go:build !muxsy_e2e

package main

import "github.com/napisani/muxsy/internal/forge"

// testForges are none: the end-to-end suite's build adds one that is not
// GitHub, to show that nothing else assumes it is.
func testForges() forge.Set { return nil }
