package devin

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/command"
)

// Efforts are none: each of Devin's models names its own, as swe-2-1-low
// and swe-2-1-high do.
func (Program) Efforts() []agents.Effort { return []agents.Effort{} }

// TuneArgs are --model, a model's id or its family's name.
func (Program) TuneArgs(tuning agents.Tuning) []string {
	if tuning.Model == "" {
		return nil
	}
	return []string{"--model", tuning.Model}
}

// models is what `devin models list --format json` prints.
type models struct {
	Families []struct {
		Variants []struct {
			ID string `json:"model_uid"`
		} `json:"variants"`
	} `json:"families"`
}

// Models are every variant of every family Devin lists for the account.
func (Program) Models(ctx context.Context, run command.Runner, command []string) ([]agents.Model, error) {
	out, err := run.Run(ctx, command[0], append(command[1:len(command):len(command)], "models", "list", "--format", "json")...)
	if err != nil {
		return nil, err
	}
	var read models
	if err := json.Unmarshal(out, &read); err != nil {
		return nil, fmt.Errorf("read devin's model list: %w", err)
	}
	var listed []agents.Model
	for _, family := range read.Families {
		for _, variant := range family.Variants {
			if variant.ID != "" {
				listed = append(listed, agents.Model{ID: variant.ID, Efforts: []agents.Effort{}})
			}
		}
	}
	return listed, nil
}

var (
	_ agents.Tuner       = Program{}
	_ agents.ModelLister = Program{}
)
