package pi

import (
	"context"
	"fmt"
	"strings"

	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/command"
)

// Efforts are --thinking's levels, as `pi --help` lists them.
func (Program) Efforts() []agents.Effort {
	return []agents.Effort{"off", "minimal", "low", "medium", "high", "xhigh", "max"}
}

// TuneArgs are --model, which takes provider/id, and --thinking.
func (Program) TuneArgs(tuning agents.Tuning) []string {
	var args []string
	if tuning.Model != "" {
		args = append(args, "--model", tuning.Model)
	}
	if tuning.Effort != "" {
		args = append(args, "--thinking", string(tuning.Effort))
	}
	return args
}

// Models are the rows of `pi --list-models` as provider/id, the form its
// --model takes: the provider then the model, by spaces, under a header.
// Without the header, as when no provider is signed in, Pi says why instead.
func (Program) Models(ctx context.Context, run command.Runner, command []string) ([]agents.Model, error) {
	out, err := run.Run(ctx, command[0], append(command[1:len(command):len(command)], "--list-models")...)
	if err != nil {
		return nil, err
	}
	var models []agents.Model
	header := false
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		switch {
		case len(fields) >= 2 && fields[0] == "provider" && fields[1] == "model":
			header = true
		case header && len(fields) >= 2:
			models = append(models, agents.Model{ID: fields[0] + "/" + fields[1]})
		}
	}
	if !header {
		return nil, fmt.Errorf("pi listed no models: %s", strings.TrimSpace(string(out)))
	}
	return models, nil
}

var (
	_ agents.Tuner       = Program{}
	_ agents.ModelLister = Program{}
)
