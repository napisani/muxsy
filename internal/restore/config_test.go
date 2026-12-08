package restore

import (
	"errors"
	"testing"

	"github.com/napisani/muxsy/internal/hook"
)

func programs(entries map[string]hook.Value) map[string]hook.Value {
	return map[string]hook.Value{"programs": entries}
}

func TestTheListTakesTrueForAnAgentAndACommandForAnyProgram(t *testing.T) {
	got, err := Setting.Decode(programs(map[string]hook.Value{"claude": true, "nvim": "nvim .", "pi": false, "htop": ""}))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || !got["claude"].Resume || got["nvim"].Command != "nvim ." {
		t.Fatalf("got=%+v", got)
	}
}

func TestAMisplacedEntryIsAnErrorNamingIt(t *testing.T) {
	for name, entries := range map[string]map[string]hook.Value{
		"command for an agent": {"claude": "claude --resume"},
		"true for a program":   {"nvim": true},
	} {
		t.Run(name, func(t *testing.T) {
			var misplaced *ProgramError
			_, err := Setting.Decode(programs(entries))
			if !errors.As(err, &misplaced) || misplaced.Name == "" {
				t.Fatalf("err=%v", err)
			}
			if _, named := entries[misplaced.Name]; !named {
				t.Fatalf("it names %q", misplaced.Name)
			}
		})
	}
}

func TestAWrongTypeIsADecodeErrorAtItsPath(t *testing.T) {
	var wrong *hook.DecodeError
	_, err := Setting.Decode(programs(map[string]hook.Value{"nvim": 3.0}))
	if !errors.As(err, &wrong) || wrong.Path != ".programs.nvim" {
		t.Fatalf("err=%v", err)
	}
}
