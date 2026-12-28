// Package fakes is the registry of the agent programs the end-to-end tests
// know. Adding an agent is a package implementing agents.Agent, and a line
// here.
package fakes

import (
	"path/filepath"
	"slices"

	"github.com/napisani/muxsy/e2e/agents"
	"github.com/napisani/muxsy/e2e/agents/antigravity"
	"github.com/napisani/muxsy/e2e/agents/claude"
	"github.com/napisani/muxsy/e2e/agents/codex"
	"github.com/napisani/muxsy/e2e/agents/devin"
	"github.com/napisani/muxsy/e2e/agents/opencode"
	"github.com/napisani/muxsy/e2e/agents/pi"
	agentsapi "github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/kinds"
)

// All are the agent programs, in a fixed order.
func All() []agents.Agent {
	return []agents.Agent{
		claude.Agent{}, codex.Agent{}, pi.Agent{}, devin.Agent{}, devin.Cloud{},
		antigravity.Agent{}, opencode.Agent{},
	}
}

// Names are the programs' kinds, as muxsy names them.
func Names() []string {
	var names []string
	for _, agent := range All() {
		names = append(names, agent.Program().Name)
	}
	return names
}

// Named is the program of kind name.
func Named(name string) (agents.Agent, bool) {
	for _, agent := range All() {
		if agent.Program().Name == name {
			return agent, true
		}
	}
	return nil, false
}

// Program is muxsy's own reading of agent's program, which a test asks what
// the program can do.
func Program(agent agents.Agent) agentsapi.Program {
	return kinds.All()[agentsapi.Kind(agent.Program().Name)]
}

// Command is the command muxsy starts agent's program with.
func Command(agent agents.Agent) []string {
	if launcher, ok := Program(agent).(agentsapi.Launcher); ok {
		return launcher.Command()
	}
	return []string{agent.Program().Name}
}

// Commands are the executables the programs run as, each once: two
// programs can share one, as Devin's two modes do.
func Commands() []string {
	var commands []string
	for _, agent := range All() {
		if name := Command(agent)[0]; !slices.Contains(commands, name) {
			commands = append(commands, name)
		}
	}
	return commands
}

// Invoked is the program a fake run as argv stands for: of those whose
// command argv begins with, the one with the longest command.
func Invoked(argv []string) (agents.Agent, bool) {
	var found agents.Agent
	longest := 0
	for _, agent := range All() {
		command := Command(agent)
		if command[0] != filepath.Base(argv[0]) || len(command) > len(argv) || !slices.Equal(argv[1:len(command)], command[1:]) {
			continue
		}
		if len(command) > longest {
			found, longest = agent, len(command)
		}
	}
	return found, found != nil
}
