package antigravity

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/napisani/muxsy/internal/agents"
)

type handler struct {
	Type    string `json:"type"`
	Command string `json:"command"`
}

// HookCommands reads the flat lifecycle hooks in the named Muxsy group.
func HookCommands(data []byte) (map[string][]string, error) {
	var file struct {
		Muxsy map[string]json.RawMessage `json:"muxsy"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		return nil, err
	}
	commands := make(map[string][]string)
	if enabled := file.Muxsy["enabled"]; enabled != nil {
		var on bool
		if err := json.Unmarshal(enabled, &on); err != nil || !on {
			return commands, err
		}
	}
	for name, raw := range file.Muxsy {
		if name == "enabled" {
			continue
		}
		var handlers []handler
		if err := json.Unmarshal(raw, &handlers); err != nil {
			return nil, err
		}
		for _, handler := range handlers {
			if handler.Type == "" || handler.Type == "command" {
				commands[name] = append(commands[name], handler.Command)
			}
		}
	}
	return commands, nil
}

func (Program) CheckSetup(env agents.SetupEnv) []agents.Finding {
	config := filepath.Join(env.Home, ".gemini", "config")
	hookPath := filepath.Join(config, "hooks.json")
	mcpPath := filepath.Join(config, "mcp_config.json")
	servers, err := agents.ReadMCPJSON(mcpPath, "mcpServers")
	return []agents.Finding{
		checkHooks(hookPath, env.Show(hookPath)),
		agents.MCPFinding(env, servers, err, mcpPath, "agy mcp add muxsy muxsy agent mcp"),
	}
}

func checkHooks(path, shown string) agents.Finding {
	fix := "merge `muxsy agent adapter antigravity` into " + shown
	data, err := os.ReadFile(path)
	if err != nil {
		return agents.Finding{Severity: agents.Failure, Summary: fmt.Sprintf("cannot read Antigravity hooks: %v", err), Fix: fix}
	}
	have, err := HookCommands(data)
	if err != nil {
		return agents.Finding{Severity: agents.Failure, Summary: "cannot parse hooks in " + shown, Fix: fix}
	}
	want, err := HookCommands(hooks)
	if err != nil || len(want) == 0 {
		return agents.Finding{Severity: agents.Failure, Summary: "invalid embedded Antigravity adapter"}
	}
	for name, commands := range want {
		for _, command := range commands {
			if !slices.Contains(have[name], command) {
				return agents.Finding{Severity: agents.Failure, Summary: "muxsy's Antigravity hooks are missing, disabled or out of date", Fix: fix}
			}
		}
	}
	return agents.Finding{Summary: "hooks installed in " + shown}
}

var _ agents.SetupChecker = Program{}
