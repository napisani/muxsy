package agents_test

import (
	"slices"
	"testing"

	"github.com/napisani/muxsy/e2e/agents/fakes"
	agentsapi "github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/kinds"
)

// Every agent program muxsy can start has a fake of its own, which the
// command muxsy starts it with runs, so no test can reach the real one.
func TestEveryProgramMuxsyStartsHasAFake(t *testing.T) {
	var started []string
	for kind, program := range kinds.All() {
		launcher, ok := program.(agentsapi.Launcher)
		if !ok {
			continue
		}
		started = append(started, string(kind))
		if fake, ok := fakes.Invoked(launcher.Command()); !ok || fake.Program().Name != string(kind) {
			t.Errorf("%v runs the fake %v, not %s's", launcher.Command(), fake, kind)
		}
	}
	slices.Sort(started)
	if names := slices.Sorted(slices.Values(fakes.Names())); !slices.Equal(started, names) {
		t.Errorf("muxsy starts %v; package fakes lists %v", started, names)
	}
}
