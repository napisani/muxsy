package tmux

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/napisani/muxsy/internal/command"
	"github.com/napisani/muxsy/internal/mux"
)

// The pane PID changes even on a manual respawn. Never let a stale recovery
// dismiss a different process that has since failed in the same pane.
const launchStamp = "@muxsy-launch"

// tmux 3.8 clears pane_pid on exit. A manual respawn also fires pane-created,
// so it must update the remembered PID without changing the launch stamp.
const (
	pidHook  = "pane-created[8473]"
	lastPID  = "@muxsy-last-pid"
	tracking = "#{m:if-shell -F *" + lastPID + "*set-option -pF " + lastPID + " *pane_pid*,#{" + pidHook + "}}"
	guardPID = "#{?pane_pid,#{pane_pid},#{?#{&&:#{pane_dead}," + tracking + "},#{" + lastPID + "},}}"
)

func rememberPID(pane string) string {
	// -o preserves an occupied hook slot; -q tolerates older servers.
	hook := "if-shell -F '#{" + lastPID + "}' 'set-option -pF " + lastPID + ` "#{pane_pid}"'`
	return command.Line("set-option", "-gwqo", pidHook, hook) + " ; " +
		command.Line("set-option", "-pF", "-t", pane, lastPID, "#{pane_pid}")
}

func respawn(args []string, env map[string]string, argv []string) string {
	for _, name := range slices.Sorted(maps.Keys(env)) {
		args = append(args, "-e", name+"="+env[name])
	}
	return command.Line("respawn-pane", append(args, programArgs(argv)...)...)
}

func managedRespawn(pane string, args []string, env map[string]string, argv []string) string {
	return strings.Join([]string{
		command.Line("set-option", "-p", "-t", pane, "remain-on-exit", "failed"),
		command.Line("set-option", "-oq", "-t", pane, "detach-on-destroy", "off"),
		respawn(args, env, argv),
		rememberPID(pane),
		command.Line("set-option", "-pF", "-t", pane, launchStamp, env[mux.AgentEnv]+":#{pane_pid}"),
	}, " ; ")
}

const placeholderFormat = "#{pane_id} #{pane_pid}"

func paneFormat(env map[string]string) string {
	if env[mux.AgentEnv] != "" {
		return placeholderFormat
	}
	return "#{pane_id}"
}

func matchesLaunch(run string) string {
	return "#{==:#{" + launchStamp + "}," + run + ":" + guardPID + "}"
}

func (b *Backend) replacePlaceholder(ctx context.Context, identity string, env map[string]string, argv []string) (mux.PaneID, error) {
	pane, pid, ok := strings.Cut(identity, " ")
	if !ok || pane == "" || pid == "" {
		return "", errors.New("tmux did not identify the placeholder")
	}
	original := "#{==:#{pane_pid}," + pid + "}"
	action := managedRespawn(pane, []string{"-k", "-t", pane}, env, argv)
	err := b.guardedAction(ctx, pane, original, action)
	if err == nil {
		return mux.PaneID(pane), nil
	}

	// Cancellation can lose the reply after tmux started the agent. Remove
	// only the original placeholder and accept only this launch's stamped PID.
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	confirmed := matchesLaunch(env[mux.AgentEnv])
	out, checkErr := b.run(cleanup, "if-shell", "-F", "-t", pane, original,
		command.Line("kill-pane", "-t", pane)+" ; display-message -p removed",
		command.Line("display-message", "-p", "-t", pane, confirmed))
	if checkErr != nil {
		return "", fmt.Errorf("cannot check launch in pane %s: %w", pane, errors.Join(err, checkErr))
	}
	switch strings.TrimSpace(string(out)) {
	case "1":
		return mux.PaneID(pane), nil
	case "removed":
		return "", err
	default:
		return "", fmt.Errorf("pane %s changed; check it before retrying: %w", pane, err)
	}
}

var errPaneReplaced = errors.New("the failed pane changed; refresh Sessions before trying again")

func (b *Backend) ifFailed(ctx context.Context, failed mux.FailedPane, action string, dismiss bool) error {
	pane := string(failed.Pane)
	condition := fmt.Sprintf("#{&&:#{pane_dead},#{&&:#{==:#{session_id},%s},%s}}", failed.Session, matchesLaunch(failed.Run))
	if dismiss {
		last := "#{&&:#{==:#{session_windows},1},#{==:#{window_panes},1}}"
		if !failed.Last {
			last = "#{==:" + last + ",0}"
		}
		condition = "#{&&:" + condition + "," + last + "}"
	}
	return b.guardedAction(ctx, pane, condition, action)
}

func (b *Backend) guardedAction(ctx context.Context, pane, condition, action string) error {
	script := command.Line("if-shell", "-F", "-t", pane, condition, action+" ; display-message -p "+guardWrote, "display-message -p "+guardHeld)
	out, err := b.source(ctx, script)
	if err != nil {
		return err
	}
	if strings.TrimSpace(string(out)) != guardWrote {
		return errPaneReplaced
	}
	return nil
}

func (b *Backend) DismissPane(ctx context.Context, failed mux.FailedPane) error {
	return b.ifFailed(ctx, failed, command.Line("kill-pane", "-t", string(failed.Pane)), true)
}

func (b *Backend) RecoverPane(ctx context.Context, failed mux.FailedPane, next mux.SpawnSpec) error {
	pane := string(failed.Pane)
	args := []string{"-t", pane, "-c", next.Dir}
	var action string
	if next.Env[mux.AgentEnv] != "" {
		action = managedRespawn(pane, args, next.Env, next.Command)
	} else {
		action = respawn(args, next.Env, next.Command)
		action += " ; " + command.Line("set-option", "-pu", "-t", pane, launchStamp) + " ; " + command.Line("set-option", "-pu", "-t", pane, "remain-on-exit")
	}
	return b.ifFailed(ctx, failed, action, false)
}
