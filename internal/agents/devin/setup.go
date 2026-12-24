package devin

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/claude"
	"github.com/napisani/muxsy/internal/agents/skillfiles"
)

// configDir is Devin's user config directory, which XDG_CONFIG_HOME moves.
func configDir(env agents.SetupEnv) string {
	return filepath.Join(env.Dir("XDG_CONFIG_HOME", ".config"), "devin")
}

// CheckSetup reads Devin's config.json for muxsy's hooks, else Claude Code's
// settings, and its mcp_config.json for the MCP server, else Claude Code's
// user MCP servers: Devin runs Claude Code's hooks and loads its MCP servers
// too, unless its read_config_from turns them off.
func (Program) CheckSetup(env agents.SetupEnv) []agents.Finding {
	config := filepath.Join(configDir(env), "config.json")
	fix := "merge the hooks of `muxsy agent adapter devin` into " + env.Show(config)
	reported := agents.HooksFinding(env, hooks, config, fix)
	if reported.Severity == agents.Failure && readsClaude(config) {
		settings := filepath.Join(env.Dir("CLAUDE_CONFIG_DIR", ".claude"), "settings.json")
		if agents.HooksFinding(env, claude.Program{}.Adapter(), settings, "").Severity == agents.Fine {
			reported = agents.Finding{
				Severity: agents.Warning,
				Summary:  "Devin reports through the Claude Code hooks it runs from " + env.Show(settings) + ", which miss its session's start",
				Fix:      fix,
			}
		}
	}
	path := filepath.Join(configDir(env), "mcp_config.json")
	servers, err := agents.ReadMCPJSON(path, "mcpServers")
	mcp := agents.MCPFinding(env, servers, err, path, "devin mcp add --scope user muxsy -- muxsy agent mcp")
	if mcp.Severity != agents.Fine && (err == nil || errors.Is(err, fs.ErrNotExist)) {
		claude := filepath.Join(env.Dir("CLAUDE_CONFIG_DIR"), ".claude.json")
		claudeServers, claudeErr := agents.ReadMCPJSON(claude, "mcpServers")
		if imported := agents.MCPFinding(env, claudeServers, claudeErr, claude, ""); imported.Severity == agents.Fine {
			mcp = agents.Finding{Summary: imported.Summary + ", which Devin loads"}
		}
	}
	return []agents.Finding{reported, mcp}
}

// readsClaude reports whether Devin's config at path leaves its import of
// Claude Code's settings on, as it is by default.
func readsClaude(path string) bool {
	var config struct {
		ReadConfigFrom struct {
			Claude *bool `json:"claude"`
		} `json:"read_config_from"`
	}
	data, err := os.ReadFile(path)
	if err == nil && json.Unmarshal(data, &config) != nil {
		return true
	}
	return config.ReadConfigFrom.Claude == nil || *config.ReadConfigFrom.Claude
}

// Skills are those Devin finds on disk itself: under .devin, .cognition and
// .agents in the project, and in its config directories and ~/.agents. Those
// it imports from other programs' settings are left to their own lists.
func (Program) Skills(ctx context.Context, env agents.SetupEnv, dir string) ([]agents.Skill, error) {
	var roots []string
	for _, project := range skillfiles.Locations(dir) {
		for _, under := range []string{".devin", ".cognition", ".agents"} {
			roots = append(roots, filepath.Join(project, under, "skills"))
		}
	}
	config := env.Dir("XDG_CONFIG_HOME", ".config")
	roots = append(roots, filepath.Join(config, "devin", "skills"), filepath.Join(config, "cognition", "skills"), filepath.Join(env.Home, ".agents", "skills"))
	files, err := skillfiles.Read(ctx, skillfiles.Roots{Dirs: roots})
	if err != nil {
		return nil, err
	}
	var skills []agents.Skill
	for _, file := range files {
		name := file.Name
		if name == "" {
			name = filepath.Base(filepath.Dir(file.Path))
		}
		if agents.ValidSkillName(name) && !file.Hidden {
			skills = append(skills, agents.Skill{Name: name, Description: file.Description, Insert: "/" + name})
		}
	}
	return skills, nil
}

var (
	_ agents.SetupChecker = Program{}
	_ agents.SkillLister  = Program{}
)
