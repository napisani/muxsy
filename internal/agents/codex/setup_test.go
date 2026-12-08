package codex

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/agentstest"
)

func TestCodexMustRunEachSessionsHooksItself(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".codex")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "hooks.json"), hooks, 0o600); err != nil {
		t.Fatal(err)
	}
	env := agents.SetupEnv{Home: home, Getenv: func(string) string { return "" }}
	server := "[mcp_servers.muxsy]\ncommand = \"muxsy\"\nargs = [\"agent\", \"mcp\"]\nenv = { A = \"b\" }\n"
	for config, want := range map[string]agents.Severity{
		"":     agents.Failure,
		server: agents.Failure,
		server + "[features]\ndaemon_auto_start = true\n":  agents.Failure,
		server + "[features]\ndaemon_auto_start = false\n": agents.Fine,
		"[features]\ndaemon_auto_start = \"false\"\n":      agents.Failure,
		"features.daemon_auto_start = false\n" + server:    agents.Fine,
	} {
		path := filepath.Join(dir, "config.toml")
		_ = os.Remove(path)
		if config != "" {
			if err := os.WriteFile(path, []byte(config), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		worst := agents.Fine
		for _, finding := range (Program{}).CheckSetup(env) {
			worst = max(worst, finding.Severity)
		}
		if worst != want {
			t.Errorf("%q: worst finding %v, want %v", config, worst, want)
		}
	}
}

func TestCodexListsItsCatalogsVisibleModelsWithTheirEfforts(t *testing.T) {
	run := &agentstest.Runner{Out: `{"models":[
		{"slug":"gpt-6","visibility":"list","supported_reasoning_levels":[{"effort":"low"},{"effort":"ultra"}]},
		{"slug":"internal","visibility":"hide","supported_reasoning_levels":[{"effort":"low"}]}]}`}
	models, err := (Program{}).Models(context.Background(), run, []string{"/bin/codex", "--search"})
	if err != nil || len(models) != 1 || models[0].ID != "gpt-6" || len(models[0].Efforts) != 2 || models[0].Efforts[1] != "ultra" || run.Ran[0] != "/bin/codex --search debug models" {
		t.Fatalf("models=%+v ran=%v err=%v", models, run.Ran, err)
	}
	if args := (Program{}).TuneArgs(agents.Tuning{Model: "gpt-6", Effort: "ultra"}); strings.Join(args, " ") != `-m gpt-6 -c model_reasoning_effort="ultra"` {
		t.Fatalf("args=%q", args)
	}
}
