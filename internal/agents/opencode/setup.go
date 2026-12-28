package opencode

import (
	"bytes"
	"os"
	"path/filepath"

	"github.com/napisani/muxsy/internal/agents"
)

func (Program) CheckSetup(env agents.SetupEnv) []agents.Finding {
	config := filepath.Join(env.Dir("XDG_CONFIG_HOME", ".config"), "opencode")
	if env.Getenv != nil {
		if override := env.Getenv("OPENCODE_CONFIG_DIR"); override != "" {
			config = override
		}
	}
	path := filepath.Join(config, "plugins", "muxsy", "tui.js")
	shown := env.Show(path)
	fix := "write `muxsy agent adapter opencode` to " + shown
	installed, err := os.ReadFile(path)
	if err != nil {
		return []agents.Finding{{Severity: agents.Failure, Summary: "cannot read the OpenCode adapter at " + shown, Fix: fix}}
	}
	if !bytes.Equal(bytes.TrimSpace(installed), bytes.TrimSpace(plugin)) {
		return []agents.Finding{{Severity: agents.Warning, Summary: "the OpenCode adapter at " + shown + " differs from this version of muxsy", Fix: fix}}
	}
	return []agents.Finding{{Summary: "adapter installed in " + shown}}
}

var _ agents.SetupChecker = Program{}
