package claude

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/napisani/muxsy/internal/agents"
)

func TestClaudeConfigDirMovesBothTheSettingsAndTheMCPServers(t *testing.T) {
	home, moved := t.TempDir(), t.TempDir()
	write := func(path, content string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(moved, "settings.json"), string(hooks))
	write(filepath.Join(moved, ".claude.json"), `{"mcpServers": {"muxsy": {"type": "stdio", "command": "muxsy", "args": ["agent", "mcp"]}}}`)
	env := agents.SetupEnv{Home: home, Getenv: func(name string) string {
		if name == "CLAUDE_CONFIG_DIR" {
			return moved
		}
		return ""
	}}
	for _, finding := range (Program{}).CheckSetup(env) {
		if finding.Severity != agents.Fine {
			t.Errorf("%+v", finding)
		}
	}
	env.Getenv = func(string) string { return "" }
	for _, finding := range (Program{}).CheckSetup(env) {
		if finding.Severity == agents.Fine {
			t.Errorf("found in the home: %+v", finding)
		}
	}
}

func TestClaudeOffersItsAliasesAndItsEffortFlag(t *testing.T) {
	models, err := (Program{}).Models(context.Background(), nil, []string{"claude"})
	if err != nil || len(models) != len(Aliases) || models[1].ID != Aliases[1] {
		t.Fatalf("models=%+v err=%v", models, err)
	}
	if args := (Program{}).TuneArgs(agents.Tuning{Model: "opus", Effort: "max"}); strings.Join(args, " ") != "--model opus --effort max" {
		t.Fatalf("args=%q", args)
	}
}
