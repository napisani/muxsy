package agents

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// hookTimeout bounds one hook, as the real programs bound theirs.
const hookTimeout = 10 * time.Second

// settings is a settings file's hooks, shaped as Claude Code's and Codex's
// are: each event's matchers, each with its commands.
type settings struct {
	Hooks map[string][]struct {
		Matcher string `json:"matcher"`
		Hooks   []struct {
			Type    string `json:"type"`
			Command string `json:"command"`
		} `json:"hooks"`
	} `json:"hooks"`
}

// RunHooks runs the command hooks the settings file at path configures for
// event, whose matcher matches subject (a session's source, or a tool's
// name), each with payload as JSON on its stdin, in turn, as the real
// program does. The payload names the event itself. A missing file has none.
func RunHooks[P any](path, event, subject string, payload P) {
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var configured settings
	if json.Unmarshal(data, &configured) != nil {
		return
	}
	stdin, _ := json.Marshal(payload)
	keepHook(stdin)
	for _, group := range configured.Hooks[event] {
		if group.Matcher != "" && group.Matcher != "*" {
			if matched, _ := regexp.MatchString("^(?:"+group.Matcher+")$", subject); !matched {
				continue
			}
		}
		for _, hook := range group.Hooks {
			if hook.Type != "command" {
				continue
			}
			runHook(hook.Command, stdin)
		}
	}
}

// RunHook runs and records a single command hook with a native payload.
func RunHook[P any](command string, payload P) {
	stdin, err := json.Marshal(payload)
	if err != nil {
		return
	}
	keepHook(stdin)
	runHook(command, stdin)
}

func runHook(command string, stdin []byte) {
	ctx, cancel := context.WithTimeout(context.Background(), hookTimeout)
	defer cancel()
	hook := exec.CommandContext(ctx, "sh", "-c", command)
	hook.Stdin = strings.NewReader(string(stdin))
	_ = hook.Run()
}

// keepHook appends a hook's payload where a test can compare it with the
// real program's: $MUXSY_E2E_AGENTS/<program>.<pid>.hooks.jsonl.
func keepHook(payload []byte) {
	dir := os.Getenv("MUXSY_E2E_AGENTS")
	if dir == "" {
		return
	}
	name := filepath.Base(os.Args[0]) + "." + strconv.Itoa(os.Getpid()) + ".hooks.jsonl"
	file, err := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer file.Close()
	_, _ = file.Write(append(payload, '\n'))
}
