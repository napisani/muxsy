// Command build fills a directory with what the end-to-end tests run, so that
// every package of one run shares it: build DIR, then go test with
// MUXSY_E2E_BUILT=DIR.
package main

import (
	"fmt"
	"os"

	"github.com/napisani/muxsy/e2e/sandbox"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: build DIR")
		os.Exit(2)
	}
	if err := sandbox.Build(os.Args[1]); err != nil {
		fmt.Fprintln(os.Stderr, "e2e:", err)
		os.Exit(1)
	}
}
