package codex

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/command"
)

// Efforts are nil: each model in Codex's catalog says which it takes.
func (Program) Efforts() []agents.Effort { return nil }

// TuneArgs are -m and a model_reasoning_effort override for this run.
func (Program) TuneArgs(tuning agents.Tuning) []string {
	var args []string
	if tuning.Model != "" {
		args = append(args, "-m", tuning.Model)
	}
	if tuning.Effort != "" {
		value, _ := json.Marshal(string(tuning.Effort))
		args = append(args, "-c", "model_reasoning_effort="+string(value))
	}
	return args
}

// catalog is what `codex debug models` prints.
type catalog struct {
	Models []struct {
		Slug       string `json:"slug"`
		Visibility string `json:"visibility"`
		Levels     []struct {
			Effort string `json:"effort"`
		} `json:"supported_reasoning_levels"`
	} `json:"models"`
}

// Models are the listed models of Codex's catalog, each with its reasoning
// levels; hidden ones are internal.
func (Program) Models(ctx context.Context, run command.Runner, command []string) ([]agents.Model, error) {
	out, err := run.Run(ctx, command[0], append(command[1:len(command):len(command)], "debug", "models")...)
	if err != nil {
		return nil, err
	}
	var read catalog
	if err := json.Unmarshal(out, &read); err != nil {
		return nil, fmt.Errorf("read codex's model catalog: %w", err)
	}
	var models []agents.Model
	for _, model := range read.Models {
		if model.Visibility == "hide" || model.Slug == "" {
			continue
		}
		listed := agents.Model{ID: model.Slug, Efforts: []agents.Effort{}}
		for _, level := range model.Levels {
			listed.Efforts = append(listed.Efforts, agents.Effort(level.Effort))
		}
		models = append(models, listed)
	}
	return models, nil
}

var (
	_ agents.Tuner       = Program{}
	_ agents.ModelLister = Program{}
)
