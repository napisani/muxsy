package agents_test

import (
	"slices"
	"testing"

	"github.com/napisani/muxsy/e2e/agents/fakes"
	agentsapi "github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/kinds"
)

// Every agent program muxsy can start has a fake of its own, so no test
// can reach the real one.
func TestEveryProgramMuxsyStartsHasAFake(t *testing.T) {
	var commands []string
	for _, program := range kinds.All() {
		if launcher, ok := program.(agentsapi.Launcher); ok {
			commands = append(commands, launcher.Command()[0])
		}
	}
	slices.Sort(commands)
	if names := slices.Sorted(slices.Values(fakes.Names())); !slices.Equal(commands, names) {
		t.Errorf("muxsy starts %v; package fakes lists %v", commands, names)
	}
}
