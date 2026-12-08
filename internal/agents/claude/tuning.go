package claude

import (
	"context"

	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/command"
)

// Efforts are --effort's levels, as `claude --help` lists them.
func (Program) Efforts() []agents.Effort {
	return []agents.Effort{"low", "medium", "high", "xhigh", "max"}
}

// TuneArgs are --model, an alias or a full name, and --effort.
func (Program) TuneArgs(tuning agents.Tuning) []string {
	var args []string
	if tuning.Model != "" {
		args = append(args, "--model", tuning.Model)
	}
	if tuning.Effort != "" {
		args = append(args, "--effort", string(tuning.Effort))
	}
	return args
}

// Aliases are --model's aliases, which always name the latest of each line;
// Claude Code has no command that lists models, and takes full names too.
var Aliases = []string{"fable", "opus", "sonnet", "haiku"}

// Models are the Aliases.
func (Program) Models(context.Context, command.Runner, []string) ([]agents.Model, error) {
	models := make([]agents.Model, 0, len(Aliases))
	for _, alias := range Aliases {
		models = append(models, agents.Model{ID: alias})
	}
	return models, nil
}

var (
	_ agents.Tuner       = Program{}
	_ agents.ModelLister = Program{}
)
