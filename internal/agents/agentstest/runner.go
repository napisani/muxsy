package agentstest

import (
	"context"
	"strings"
)

// Runner answers every command with out, and records the command lines it
// was asked to run.
type Runner struct {
	Out string
	Ran []string
}

func (r *Runner) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	r.Ran = append(r.Ran, strings.Join(append([]string{name}, args...), " "))
	return []byte(r.Out), nil
}
