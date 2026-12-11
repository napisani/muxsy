package sandbox

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// ExpectPiTuning checks the arguments the only Pi in this sandbox actually received.
func (s *Sandbox) ExpectPiTuning(model, effort string) {
	s.t.Helper()
	s.Eventually(10*time.Second, func() (bool, string) {
		logs, err := filepath.Glob(filepath.Join(s.Agents(), "pi.*.json"))
		if err != nil || len(logs) != 1 {
			return false, "waiting for one Pi argument log"
		}
		data, err := os.ReadFile(logs[0])
		var args []string
		if err != nil || json.Unmarshal(data, &args) != nil {
			return false, "waiting for Pi arguments"
		}
		for flag, value := range map[string]string{"--model": model, "--thinking": effort} {
			i := slices.Index(args, flag)
			if i < 0 || i+1 >= len(args) || args[i+1] != value {
				return false, string(data)
			}
		}
		return true, ""
	})
}
