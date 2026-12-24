package devin_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/claude"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

const mcpServer = `{"mcpServers": {"muxsy": {"command": "muxsy", "args": ["agent", "mcp"]}}}`

func TestDoctorReadsDevinsConfigWhereXDGConfigHomePutsIt(t *testing.T) {
	home, config := t.TempDir(), t.TempDir()
	write(t, filepath.Join(config, "devin", "config.json"), string(program.Adapter()))
	write(t, filepath.Join(config, "devin", "mcp_config.json"), mcpServer)
	env := agents.SetupEnv{Home: home, Getenv: func(name string) string {
		if name == "XDG_CONFIG_HOME" {
			return config
		}
		return ""
	}}
	for _, finding := range program.CheckSetup(env) {
		if finding.Severity != agents.Fine {
			t.Errorf("%+v", finding)
		}
	}
	env.Getenv = func(string) string { return "" }
	for _, finding := range program.CheckSetup(env) {
		if finding.Severity == agents.Fine {
			t.Errorf("found in the home: %+v", finding)
		}
	}
}

// Devin runs the hooks in Claude Code's settings, so muxsy's installed there
// report Devin, all but its session's start; unless Devin's config turns
// that import off.
func TestMuxsysClaudeHooksReportDevinUnlessItsConfigTurnsThemOff(t *testing.T) {
	home := t.TempDir()
	write(t, filepath.Join(home, ".claude", "settings.json"), string(claude.Program{}.Adapter()))
	env := agents.SetupEnv{Home: home, Getenv: func(string) string { return "" }}
	if hooks := program.CheckSetup(env)[0]; hooks.Severity != agents.Warning || !strings.Contains(hooks.Summary, "Claude Code hooks") {
		t.Fatalf("through Claude Code's hooks: %+v", hooks)
	}
	write(t, filepath.Join(home, ".config", "devin", "config.json"), `{"read_config_from": {"claude": false}}`)
	if hooks := program.CheckSetup(env)[0]; hooks.Severity != agents.Failure {
		t.Fatalf("with the import off: %+v", hooks)
	}
}

// Devin loads Claude Code's user MCP servers too, so muxsy's registered
// there reaches Devin.
func TestMuxsysMCPServerRegisteredForClaudeCodeReachesDevin(t *testing.T) {
	home := t.TempDir()
	write(t, filepath.Join(home, ".claude.json"), mcpServer)
	env := agents.SetupEnv{Home: home, Getenv: func(string) string { return "" }}
	mcp := program.CheckSetup(env)[1]
	if mcp.Severity != agents.Fine || !strings.Contains(mcp.Summary, "which Devin loads") {
		t.Fatalf("%+v", mcp)
	}
}

func TestDevinsSkillsAreThoseItFindsOnDiskInsertedAsSlashCommands(t *testing.T) {
	home := t.TempDir()
	project := filepath.Join(home, "repo")
	if err := os.MkdirAll(filepath.Join(project, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	skill := func(dir, name string) {
		write(t, filepath.Join(dir, name, "SKILL.md"), "---\nname: "+name+"\ndescription: does "+name+"\n---\nbody\n")
	}
	skill(filepath.Join(project, ".devin", "skills"), "deploy")
	skill(filepath.Join(project, ".agents", "skills"), "review")
	skill(filepath.Join(home, ".config", "devin", "skills"), "mine")
	skill(filepath.Join(home, ".claude", "skills"), "claudes")
	skills, err := program.Skills(context.Background(), agents.SetupEnv{Home: home, Getenv: func(string) string { return "" }}, project)
	if err != nil {
		t.Fatal(err)
	}
	var inserts []string
	for _, skill := range skills {
		inserts = append(inserts, skill.Insert)
	}
	slices.Sort(inserts)
	if strings.Join(inserts, " ") != "/deploy /mine /review" {
		t.Fatalf("skills=%v", inserts)
	}
}
