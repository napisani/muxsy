package sandbox

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/kinds"
)

func (s *Sandbox) ExpectPiTuning(model, effort string) {
	s.t.Helper()
	s.expectArgs("pi", []string{"--model", model, "--thinking", effort})
}

// Fork and resume leave the original argument log beside the new launch's.
func (s *Sandbox) ExpectTuning(program, model, effort string) {
	s.t.Helper()
	kind := agents.Kind(program)
	want, err := agents.TuneArgs(kind, kinds.All()[kind], agents.Tuning{Model: model, Effort: agents.Effort(effort)}, nil)
	if err != nil || len(want) == 0 {
		s.t.Fatalf("expected launch arguments for %s: %v", kind, err)
	}
	s.expectArgs(program, want)
}

func (s *Sandbox) expectArgs(program string, want []string) {
	s.t.Helper()
	s.Eventually(10*time.Second, func() (bool, string) {
		logs, err := filepath.Glob(filepath.Join(s.Agents(), program+".*.json"))
		if err != nil {
			return false, err.Error()
		}
		for _, log := range logs {
			data, err := os.ReadFile(log)
			var args []string
			if err != nil || json.Unmarshal(data, &args) != nil {
				continue
			}
			for start := 0; start+len(want) <= len(args); start++ {
				if slices.Equal(args[start:start+len(want)], want) {
					return true, ""
				}
			}
		}
		return false, fmt.Sprintf("no %s launch with %q in %d argument logs", program, want, len(logs))
	})
}
