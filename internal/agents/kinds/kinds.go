// Package kinds is the registry of the agent programs muxsy knows. Adding an
// agent is a package implementing agents.Program, and a line here.
package kinds

import (
	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/antigravity"
	"github.com/napisani/muxsy/internal/agents/claude"
	"github.com/napisani/muxsy/internal/agents/codex"
	"github.com/napisani/muxsy/internal/agents/devin"
	"github.com/napisani/muxsy/internal/agents/opencode"
	"github.com/napisani/muxsy/internal/agents/pi"
)

// All are the agent programs muxsy knows.
func All() agents.Programs {
	return agents.Programs{
		antigravity.Kind: antigravity.Program{},
		claude.Kind:      claude.Program{},
		codex.Kind:       codex.Program{},
		devin.Kind:       devin.Program{},
		devin.CloudKind:  devin.Cloud{},
		opencode.Kind:    opencode.Program{},
		pi.Kind:          pi.Program{},
	}
}
