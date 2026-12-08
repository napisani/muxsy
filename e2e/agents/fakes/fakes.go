// Package fakes is the registry of the agent programs the end-to-end tests
// know. Adding an agent is a package implementing agents.Agent, and a line
// here.
package fakes

import (
	"github.com/napisani/muxsy/e2e/agents"
	"github.com/napisani/muxsy/e2e/agents/claude"
	"github.com/napisani/muxsy/e2e/agents/codex"
	"github.com/napisani/muxsy/e2e/agents/pi"
)

// All are the agent programs, in a fixed order.
func All() []agents.Agent {
	return []agents.Agent{claude.Agent{}, codex.Agent{}, pi.Agent{}}
}

// Names are the programs' command names.
func Names() []string {
	var names []string
	for _, agent := range All() {
		names = append(names, agent.Program().Name)
	}
	return names
}

// Named is the program whose command is name.
func Named(name string) (agents.Agent, bool) {
	for _, agent := range All() {
		if agent.Program().Name == name {
			return agent, true
		}
	}
	return nil, false
}
