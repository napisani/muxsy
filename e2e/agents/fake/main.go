// Command fake is every fake agent: sandboxes install it under each
// program's command name, and it runs the fake its name and arguments say.
package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/napisani/muxsy/e2e/agents"
	"github.com/napisani/muxsy/e2e/agents/fakes"
)

func main() {
	name := filepath.Base(os.Args[0])
	agent, ok := fakes.Invoked(os.Args)
	if !ok {
		fmt.Fprintf(os.Stderr, "fake: no fake agent is called %s\n", name)
		os.Exit(127)
	}
	if err := agents.Run(agent.Program()); err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", name, err)
		os.Exit(1)
	}
}
