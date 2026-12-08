package agents

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// SetupEnv is where an agent keeps its config: the user's home, and the
// variables that move it elsewhere.
type SetupEnv struct {
	Home        string
	Getenv      func(string) string
	MCPDisabled bool
}

// Dir is the directory variable names, else rel under the home.
func (e SetupEnv) Dir(variable string, rel ...string) string {
	if e.Getenv != nil {
		if dir := e.Getenv(variable); dir != "" {
			return dir
		}
	}
	return filepath.Join(append([]string{e.Home}, rel...)...)
}

// Show is path as a person would type it, under ~ when in the home.
func (e SetupEnv) Show(path string) string {
	if rest, ok := strings.CutPrefix(path, e.Home+string(filepath.Separator)); ok && e.Home != "" {
		return "~/" + rest
	}
	return path
}

// Finding is one thing a check found. Fix says how to resolve a warning or
// a failure.
type Finding struct {
	Severity Severity
	Summary  string
	Fix      string
}

// Severity is how much a Finding matters: a Failure breaks something muxsy
// relies on, a Warning works but is off.
type Severity int

const (
	Fine Severity = iota
	Warning
	Failure
)

// HooksFinding checks that the hooks file at path holds every hook of
// adapter, a settings file with a "hooks" key as Claude Code and Codex read.
func HooksFinding(env SetupEnv, adapter []byte, path, fix string) Finding {
	shown := env.Show(path)
	installed, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Finding{Failure, fmt.Sprintf("no hooks: %s does not exist", shown), fix}
	}
	if err != nil {
		return Finding{Failure, fmt.Sprintf("cannot read %s: %v", shown, err), fix}
	}
	missing, total, err := missingHooks(adapter, installed)
	switch {
	case err != nil:
		return Finding{Failure, fmt.Sprintf("cannot read the hooks in %s: %v", shown, err), fix}
	case len(missing) == total:
		return Finding{Failure, fmt.Sprintf("muxsy's hooks are not in %s, so it cannot tell what the agent is doing", shown), fix}
	case len(missing) > 0:
		return Finding{Warning, fmt.Sprintf("%s lacks muxsy's hooks for %s; it is from another muxsy", shown, strings.Join(missing, ", ")), fix}
	}
	return Finding{Fine, "hooks installed in " + shown, ""}
}

// hookFile is a settings file's hooks: event, then matcher groups.
type hookFile struct {
	Hooks map[string][]hookGroup `json:"hooks"`
}

type hookGroup struct {
	Matcher string        `json:"matcher"`
	Hooks   []hookCommand `json:"hooks"`
}

type hookCommand struct {
	Command string `json:"command"`
}

// missingHooks are the events with an adapter hook installed lacks, out of
// total events. A hook is installed when a group for its event, with the
// same matcher, runs its command, whatever else that group runs.
func missingHooks(adapter, installed []byte) (missing []string, total int, err error) {
	var want, have hookFile
	if err := json.Unmarshal(adapter, &want); err != nil {
		return nil, 0, fmt.Errorf("the adapter: %w", err)
	}
	if err := json.Unmarshal(installed, &have); err != nil {
		return nil, 0, err
	}
	for event, groups := range want.Hooks {
		for _, group := range groups {
			for _, hook := range group.Hooks {
				found := slices.ContainsFunc(have.Hooks[event], func(candidate hookGroup) bool {
					return candidate.Matcher == group.Matcher && slices.Contains(candidate.Hooks, hook)
				})
				if !found && !slices.Contains(missing, event) {
					missing = append(missing, event)
				}
			}
		}
	}
	slices.Sort(missing)
	return missing, len(want.Hooks), nil
}

// MCPEntry is one MCP server as the agents' config files name it.
type MCPEntry struct {
	Command string   `json:"command" toml:"command"`
	Args    []string `json:"args" toml:"args"`
}

// MCPFinding says whether servers, read from path, has one running
// `muxsy agent mcp`; readErr is why path could not be read.
func MCPFinding(env SetupEnv, servers map[string]MCPEntry, readErr error, path, fix string) Finding {
	if env.MCPDisabled {
		return Finding{Severity: Fine, Summary: "Muxsy MCP tools are disabled"}
	}
	shown := env.Show(path)
	if readErr != nil && !errors.Is(readErr, fs.ErrNotExist) {
		return Finding{Warning, fmt.Sprintf("cannot read the MCP servers in %s: %v", shown, readErr), fix}
	}
	for _, server := range servers {
		if filepath.Base(server.Command) == "muxsy" && slices.Equal(server.Args, []string{"agent", "mcp"}) {
			return Finding{Fine, "muxsy's MCP server registered in " + shown, ""}
		}
	}
	return Finding{Warning, fmt.Sprintf("muxsy's MCP server is not registered in %s, so agents started by hand cannot call muxsy", shown), fix}
}

// ReadMCPJSON reads the MCP servers under key in the JSON file at path.
func ReadMCPJSON(path, key string) (map[string]MCPEntry, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var file map[string]json.RawMessage
	if err := json.Unmarshal(data, &file); err != nil {
		return nil, err
	}
	servers := map[string]MCPEntry{}
	if raw, ok := file[key]; ok {
		err = json.Unmarshal(raw, &servers)
	}
	return servers, err
}
