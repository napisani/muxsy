package tmux

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/napisani/muxsy/internal/mux"
)

// changeHooks are the global hooks that fire when sessions, windows or panes
// appear, change name or title, or go; tmux has none for a pane's directory
// or command, which only a poll sees.
var changeHooks = []string{
	"session-created", "session-renamed", "session-closed", "client-session-changed",
	"window-linked", "window-unlinked", "window-renamed",
	"after-split-window", "after-kill-pane", "pane-died", "pane-exited", "pane-title-changed",
}

// plainArgument matches what can sit in a hook's shell command unquoted:
// tmux re-quotes the command when it prints it, and expands "#" in it.
var plainArgument = regexp.MustCompile(`^[A-Za-z0-9/._+=-]+$`)

// Notify appends an entry running change's Command to each change hook,
// beside the user's own entries, and removes only the entries it added.
func (b *Backend) Notify(ctx context.Context, change mux.Change) (func(context.Context) error, error) {
	command := change.Command
	if len(command) < 2 {
		return nil, errors.New("notify: a command and an argument that identifies it are required")
	}
	for _, arg := range command {
		if !plainArgument.MatchString(arg) {
			return nil, fmt.Errorf("notify: %q needs quoting, which tmux hooks would change", arg)
		}
	}
	// Entries are found again by their arguments, whatever program path an
	// earlier muxsy, from another build, wrote.
	marker := " " + strings.Join(command[1:], " ") + `"`
	if err := b.removeHooks(ctx, marker); err != nil {
		return nil, err
	}
	entry := "run-shell -b '" + strings.Join(command, " ") + "'"
	var install [][]string
	for _, hook := range changeHooks {
		install = append(install, []string{"set-hook", "-ga", hook, entry})
	}
	if err := b.runTogether(ctx, install); err != nil {
		_ = b.removeHooks(context.WithoutCancel(ctx), marker)
		return nil, fmt.Errorf("install the change hooks: %w", err)
	}
	return func(ctx context.Context) error { return b.removeHooks(ctx, marker) }, nil
}

// BootID is the server's pid and start time; a pid alone may be reused.
func (b *Backend) BootID(ctx context.Context) (string, error) {
	output, err := b.run(ctx, "display-message", "-p", "#{pid}:#{start_time}")
	if err != nil {
		if noServer(err) {
			return "", nil
		}
		return "", err
	}
	return strings.TrimSpace(string(output)), nil
}

// hookEntry is one line of show-hooks: "name[index] command".
var hookEntry = regexp.MustCompile(`^([a-z-]+\[\d+\]) (.*)$`)

// removeHooks unsets every global hook entry whose command ends in marker.
func (b *Backend) removeHooks(ctx context.Context, marker string) error {
	lines, err := b.globalHooks(ctx)
	if err != nil {
		if noServer(err) {
			return nil
		}
		return err
	}
	var remove [][]string
	// Entries are removed from the last line up, so an index is never
	// shifted by an earlier removal.
	for index := len(lines) - 1; index >= 0; index-- {
		match := hookEntry.FindStringSubmatch(lines[index])
		if match == nil || !strings.HasPrefix(match[2], "run-shell") || !strings.HasSuffix(match[2], marker) {
			continue
		}
		remove = append(remove, []string{"set-hook", "-gu", match[1]})
	}
	if b.runTogether(ctx, remove) == nil {
		return nil
	}
	// tmux stops at the first that fails, and the others must still go.
	var failures []error
	for _, args := range remove {
		if _, err := b.run(ctx, args...); err != nil {
			failures = append(failures, fmt.Errorf("remove %s: %w", args[2], err))
		}
	}
	return errors.Join(failures...)
}

// runTogether runs commands in one tmux process: a daemon answers nobody
// until its hooks are in, and a busy machine is slow to start each process.
func (b *Backend) runTogether(ctx context.Context, commands [][]string) error {
	if len(commands) == 0 {
		return nil
	}
	args := slices.Clone(commands[0])
	for _, command := range commands[1:] {
		args = append(append(args, ";"), command...)
	}
	_, err := b.run(ctx, args...)
	return err
}

// globalHooks lists every global hook entry: tmux keeps window and pane hooks
// apart from session ones, and lists them only with -w.
func (b *Backend) globalHooks(ctx context.Context) ([]string, error) {
	var lines []string
	for _, scope := range []string{"-g", "-gw"} {
		output, err := b.run(ctx, "show-hooks", scope)
		if err != nil {
			return nil, err
		}
		if trimmed := strings.TrimSpace(string(output)); trimmed != "" {
			lines = append(lines, strings.Split(trimmed, "\n")...)
		}
	}
	return lines, nil
}
