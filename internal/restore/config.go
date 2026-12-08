package restore

import (
	"maps"
	"slices"

	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/kinds"
	"github.com/napisani/muxsy/internal/hook"
)

// Program is how restore starts one program again: an agent resumes on its
// conversation, any other program has Command typed into its pane's shell.
type Program struct {
	Resume  bool
	Command string
}

// FromBool reads an agent written as true.
func (p *Program) FromBool(on bool) { p.Resume = on }

// FromString reads a program written as its command.
func (p *Program) FromString(command string) { p.Command = command }

// Config is the shape of init.lua's restore.
type Config struct {
	Programs map[string]Program `lua:"programs"`
}

// ProgramError is an entry of restore.programs that does not fit its name.
type ProgramError struct{ Name, Problem string }

func (e *ProgramError) Error() string { return "programs." + e.Name + ": " + e.Problem }

// Setting is init.lua's restore: the programs a restore starts again, by the
// name of an agent kind or of a program. A name written as false or as an
// empty command is left out.
var Setting = hook.NewSetting("restore", func(shape Config) (map[string]Program, error) {
	known := kinds.All()
	programs := make(map[string]Program, len(shape.Programs))
	for _, name := range slices.Sorted(maps.Keys(shape.Programs)) {
		program := shape.Programs[name]
		_, isAgent := known[agents.Kind(name)]
		switch {
		case program == Program{}:
			continue
		case isAgent && program.Command != "":
			return nil, &ProgramError{Name: name, Problem: "an agent resumes, so write true"}
		case !isAgent && program.Resume:
			return nil, &ProgramError{Name: name, Problem: "only an agent resumes; write the command to type instead"}
		}
		programs[name] = program
	}
	return programs, nil
})
