package mux

import (
	"maps"
	"os"
	"slices"
)

// EnvCommand is command run with env set, for a multiplexer whose panes take
// no environment of their own: env starts command, or with none the user's
// login shell. Without env it is command as given.
func EnvCommand(command []string, env map[string]string) []string {
	if len(env) == 0 {
		return command
	}
	prefix := []string{"env"}
	for _, name := range slices.Sorted(maps.Keys(env)) {
		prefix = append(prefix, name+"="+env[name])
	}
	if len(command) == 0 {
		command = []string{UserShell(), "-l"}
	}
	return append(prefix, command...)
}

// UserShell is the user's shell, which a pane with no command runs in a
// multiplexer that starts $SHELL.
func UserShell() string {
	if shell := os.Getenv("SHELL"); shell != "" {
		return shell
	}
	return "/bin/sh"
}
