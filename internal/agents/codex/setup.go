package codex

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"

	"github.com/BurntSushi/toml"

	"github.com/napisani/muxsy/internal/agents"
)

// CheckSetup reads Codex's hooks.json for muxsy's hooks, and its config.toml
// for the MCP server and the shared hook server. CODEX_HOME moves both.
func (Program) CheckSetup(env agents.SetupEnv) []agents.Finding {
	dir := env.Dir("CODEX_HOME", ".codex")
	hooksPath, configPath := filepath.Join(dir, "hooks.json"), filepath.Join(dir, "config.toml")
	var config struct {
		Features struct {
			DaemonAutoStart *bool `toml:"daemon_auto_start"`
		} `toml:"features"`
		MCPServers map[string]agents.MCPEntry `toml:"mcp_servers"`
	}
	_, err := toml.DecodeFile(configPath, &config)
	findings := []agents.Finding{
		agents.HooksFinding(env, hooks, hooksPath, "merge the hooks of `muxsy agent adapter codex` into "+env.Show(hooksPath)+", then accept them when Codex asks"),
		agents.MCPFinding(env, config.MCPServers, err, configPath, "codex mcp add muxsy -- muxsy agent mcp"),
	}
	shown := env.Show(configPath)
	switch {
	case err != nil && !errors.Is(err, fs.ErrNotExist):
		// Codex refuses to start on a config.toml it cannot read.
		findings = append(findings, agents.Finding{Severity: agents.Failure, Summary: fmt.Sprintf("cannot read %s: %v", shown, err), Fix: "fix " + shown})
	case config.Features.DaemonAutoStart == nil || *config.Features.DaemonAutoStart:
		// The server's environment names the pane of the Codex that started it.
		findings = append(findings, agents.Finding{
			Severity: agents.Failure,
			Summary:  "Codex runs every session's hooks in one shared server, so muxsy cannot tell which pane a report is from",
			Fix:      fmt.Sprintf("set daemon_auto_start = false under [features] in %s", shown),
		})
	default:
		findings = append(findings, agents.Finding{Summary: "Codex runs each session's hooks itself, as " + shown + " sets"})
	}
	return findings
}
