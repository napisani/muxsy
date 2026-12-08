package claude

import (
	"path/filepath"

	"github.com/napisani/muxsy/internal/agents"
)

// CheckSetup reads Claude Code's user settings for muxsy's hooks, and its
// user-scope MCP servers. CLAUDE_CONFIG_DIR moves both files.
func (Program) CheckSetup(env agents.SetupEnv) []agents.Finding {
	settings := filepath.Join(env.Dir("CLAUDE_CONFIG_DIR", ".claude"), "settings.json")
	state := filepath.Join(env.Dir("CLAUDE_CONFIG_DIR"), ".claude.json")
	servers, err := agents.ReadMCPJSON(state, "mcpServers")
	return []agents.Finding{
		agents.HooksFinding(env, hooks, settings, "merge the hooks of `muxsy agent adapter claude` into "+env.Show(settings)),
		agents.MCPFinding(env, servers, err, state, "claude mcp add --scope user muxsy -- muxsy agent mcp"),
	}
}
