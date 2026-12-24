package agents

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Tuning is the model an agent starts on and how hard it reasons; empty
// fields leave them to the agent's own config.
type Tuning struct {
	Model  string `json:"model,omitempty"`
	Effort Effort `json:"effort,omitempty"`
}

// Effort is how hard an agent reasons, in the agent's own word for it, such
// as Codex's "xhigh" or Pi's "off".
type Effort string

// Model is one model an agent can start on, as its model flag takes it, and
// the efforts it takes; nil Efforts are the agent's own levels.
type Model struct {
	ID      string
	Efforts []Effort
}

// ErrCannotTune is a model or effort the agent cannot be started on.
var ErrCannotTune = errors.New("cannot start on that")

// EffortsFor are the efforts model takes: its own, as models list them,
// else the agent's; nil when neither says, which leaves any to the agent.
// An empty list is a model that takes none.
func EffortsFor(program Program, models []Model, model string) []Effort {
	if index := slices.IndexFunc(models, func(listed Model) bool { return listed.ID == model }); index >= 0 && models[index].Efforts != nil {
		return models[index].Efforts
	}
	if tuner, ok := program.(Tuner); ok {
		return tuner.Efforts()
	}
	return nil
}

// Takes reports whether model takes effort, as EffortsFor says.
func Takes(program Program, models []Model, model string, effort Effort) bool {
	efforts := EffortsFor(program, models, model)
	return efforts == nil || slices.Contains(efforts, effort)
}

// TuneArgs are the arguments that start program on tuning, refusing what
// program cannot do: any tuning when it has no Tuner, or an effort the
// model does not take (EffortsFor). A model that models do not list is the
// agent's to judge.
func TuneArgs(kind Kind, program Program, tuning Tuning, models []Model) ([]string, error) {
	if tuning == (Tuning{}) {
		return nil, nil
	}
	tuner, ok := program.(Tuner)
	if !ok {
		return nil, fmt.Errorf("%s %w: muxsy cannot choose its model or effort; set them in its own config", kind, ErrCannotTune)
	}
	efforts := EffortsFor(program, models, tuning.Model)
	if tuning.Effort != "" && !Takes(program, models, tuning.Model, tuning.Effort) {
		if len(efforts) == 0 {
			return nil, fmt.Errorf("%s %w: it takes no effort, not %q", kind, ErrCannotTune, tuning.Effort)
		}
		names := make([]string, 0, len(efforts))
		for _, effort := range efforts {
			names = append(names, string(effort))
		}
		return nil, fmt.Errorf("%s %w: it takes the effort %s, not %q", kind, ErrCannotTune, strings.Join(names, ", "), tuning.Effort)
	}
	return tuner.TuneArgs(tuning), nil
}
