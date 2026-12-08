package agents

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

const adapter = `{"hooks": {
  "SessionStart": [{"matcher": "startup", "hooks": [{"type": "command", "command": "muxsy internal agent-event x"}]}],
  "Stop": [{"hooks": [{"type": "command", "command": "muxsy internal agent-event x"}]}]
}}`

func TestHooksAreInstalledWhenEveryAdapterHookRunsInAGroupWithItsMatcher(t *testing.T) {
	env := SetupEnv{Home: t.TempDir(), Getenv: os.Getenv}
	path := filepath.Join(env.Home, "settings.json")
	for name, test := range map[string]struct {
		installed string
		want      Severity
	}{
		"absent":          {"", Failure},
		"none of muxsy's": {`{"hooks": {"Stop": [{"hooks": [{"command": "rtk"}]}]}}`, Failure},
		"another muxsy's": {`{"hooks": {"Stop": [{"hooks": [{"command": "muxsy internal agent-event x"}]}]}}`, Warning},
		"another matcher": {`{"hooks": {
			"SessionStart": [{"matcher": "resume", "hooks": [{"command": "muxsy internal agent-event x"}]}],
			"Stop": [{"hooks": [{"command": "muxsy internal agent-event x"}]}]}}`, Warning},
		"beside other hooks": {`{"model": "opus", "hooks": {
			"SessionStart": [{"matcher": "startup", "hooks": [{"command": "rtk"}, {"command": "muxsy internal agent-event x"}]}],
			"Stop": [{"hooks": [{"command": "muxsy internal agent-event x"}]}]}}`, Fine},
		"not JSON": {`{`, Failure},
	} {
		_ = os.Remove(path)
		if test.installed != "" {
			if err := os.WriteFile(path, []byte(test.installed), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		finding := HooksFinding(env, []byte(adapter), path, "fix it")
		if finding.Severity != test.want || (test.want != Fine) != (finding.Fix != "") {
			t.Errorf("%s: %+v", name, finding)
		}
	}
}

func TestTheMCPServerIsRegisteredWhenAnyServerRunsMuxsyAgentMCP(t *testing.T) {
	env := SetupEnv{Home: "/home/me", Getenv: os.Getenv}
	for name, test := range map[string]struct {
		servers map[string]MCPEntry
		err     error
		want    Severity
	}{
		"by name":         {map[string]MCPEntry{"m": {Command: "muxsy", Args: []string{"agent", "mcp"}}}, nil, Fine},
		"by path":         {map[string]MCPEntry{"m": {Command: "/nix/store/x/bin/muxsy", Args: []string{"agent", "mcp"}}}, nil, Fine},
		"another server":  {map[string]MCPEntry{"m": {Command: "muxsy", Args: []string{"pick"}}}, nil, Warning},
		"no file":         {nil, os.ErrNotExist, Warning},
		"unreadable file": {nil, errors.New("bad JSON"), Warning},
	} {
		if finding := MCPFinding(env, test.servers, test.err, "/home/me/.x.json", "add it"); finding.Severity != test.want {
			t.Errorf("%s: %+v", name, finding)
		}
	}
}

func TestAPathInTheHomeIsShownUnderTilde(t *testing.T) {
	env := SetupEnv{Home: "/home/me", Getenv: func(string) string { return "" }}
	if shown := env.Show("/home/me/.codex/config.toml"); shown != "~/.codex/config.toml" {
		t.Fatal(shown)
	}
	if shown := env.Show("/home/meow/x"); shown != "/home/meow/x" {
		t.Fatal(shown)
	}
}
