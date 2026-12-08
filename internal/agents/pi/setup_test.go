package pi

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/agentstest"
)

func TestPisExtensionMustBeThisMuxsys(t *testing.T) {
	moved := t.TempDir()
	env := agents.SetupEnv{Home: t.TempDir(), Getenv: func(name string) string {
		if name == "PI_CODING_AGENT_DIR" {
			return moved
		}
		return ""
	}}
	if err := os.MkdirAll(filepath.Join(moved, "extensions"), 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(moved, "extensions", "muxsy-agent-state.ts")
	for content, want := range map[string]agents.Severity{"": agents.Failure, "// another muxsy's\n": agents.Warning, string(extension): agents.Fine} {
		_ = os.Remove(path)
		if content != "" {
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if found := (Program{}).CheckSetup(env)[0]; found.Severity != want {
			t.Errorf("%.20q: %+v", content, found)
		}
	}
}

func TestPiListsItsModelsAsProviderSlashID(t *testing.T) {
	run := &agentstest.Runner{Out: "provider       model             context  max-out  thinking  images\nanthropic      claude-opus-5-5   1M       128K     yes       yes\nopenrouter     qwen/qwen3        128K     8K       no        no\n"}
	models, err := (Program{}).Models(context.Background(), run, []string{"pi"})
	if err != nil || len(models) != 2 || models[0].ID != "anthropic/claude-opus-5-5" || models[1].ID != "openrouter/qwen/qwen3" {
		t.Fatalf("models=%+v err=%v", models, err)
	}
	// With no provider signed in, Pi says so instead of a table, and that is no model.
	run.Out = "No models available. Use /login to log into a provider via OAuth or API key. See:\n"
	if models, err := (Program{}).Models(context.Background(), run, []string{"pi"}); err == nil || models != nil {
		t.Fatalf("pi's refusal listed %v", models)
	}
	if args := (Program{}).TuneArgs(agents.Tuning{Model: "anthropic/claude-opus-5-5", Effort: "off"}); strings.Join(args, " ") != "--model anthropic/claude-opus-5-5 --thinking off" {
		t.Fatalf("args=%q", args)
	}
}
