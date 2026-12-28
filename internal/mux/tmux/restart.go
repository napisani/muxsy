package tmux

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/napisani/muxsy/internal/command"
	"github.com/napisani/muxsy/internal/mux"
)

var _ mux.PaneRestarter = (*Backend)(nil)

var (
	errRestartPaneChanged   = errors.New("the pane's screen or process changed; nothing was stopped")
	errFullGuardUnavailable = errors.New("restart requires tmux's full-screen guard; nothing was stopped")
)

const guardUnavailable = "muxsy-guard-unavailable"

func (b *Backend) RestartPane(ctx context.Context, restart mux.PaneRestart, exited func()) (string, error) {
	pane := string(restart.Pane)
	before, err := b.run(ctx, "show-options", "-pqv", "-t", pane, "remain-on-exit")
	if err != nil {
		return "", err
	}
	if err := b.quitIfUnchanged(ctx, restart); err != nil {
		return "", err
	}
	if err := b.waitForPaneExit(ctx, restart.Pane, restart.PID); err != nil {
		return "", fmt.Errorf("%w; remain-on-exit is kept on to protect the pane if the agent exits later", err)
	}
	exited()
	// Without -k, tmux refuses to replace a pane that another caller has revived.
	if restart.Next.Env[mux.AgentEnv] != "" {
		_, err = b.source(ctx, managedRespawn(pane, []string{"-t", pane, "-c", restart.Next.Dir}, restart.Next.Env, restart.Next.Command))
	} else {
		args := []string{"respawn-pane", "-t", pane, "-c", literal(restart.Next.Dir)}
		args = append(append(args, environment(restart.Next.Env)...), literals(programArgs(restart.Next.Command))...)
		_, err = b.run(ctx, args...)
	}
	if err != nil {
		return "", fmt.Errorf("the old run exited, but reopening the pane failed: %w", err)
	}

	if restart.Next.Env[mux.AgentEnv] != "" {
		return "", nil
	}
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	restore := []string{"set-option", "-pu", "-t", pane, "remain-on-exit"}
	if value := strings.TrimSpace(string(before)); value != "" {
		restore = []string{"set-option", "-p", "-t", pane, "remain-on-exit", value}
	}
	if _, err := b.run(cleanup, restore...); err != nil {
		return "could not restore the pane's remain-on-exit setting: " + err.Error(), nil
	}
	return "", nil
}

func (b *Backend) quitIfUnchanged(ctx context.Context, restart mux.PaneRestart) error {
	name, err := bufferName()
	if err != nil {
		return err
	}
	pane := string(restart.Pane)
	wanted, limit := "@"+name+"-screen", "@"+name+"-limit"
	cleanup := "delete-buffer ; " + command.Line("set-option", "-pu", "-t", pane, wanted) + " ; "
	quit := append([]string{"-t", pane}, restart.Quit...)
	stop := cleanup + rememberPID(pane) + " ; " + command.Line("set-option", "-p", "-t", pane, "remain-on-exit", "on") + " ; " +
		command.Line("send-keys", quit...) + " ; display-message -p " + guardWrote
	decline := command.Line("if-shell", "-F", "-t", pane, "#{==:#{buffer_full},}",
		cleanup+"display-message -p "+guardUnavailable, cleanup+"display-message -p "+guardHeld)
	condition := fmt.Sprintf("#{&&:#{==:#{pane_pid},%d},#{&&:#{==:#{pane_dead},0},#{&&:#{==:#{cursor_x},%d},#{&&:#{==:#{cursor_y},%d},#{==:#{buffer_full},#{%s}}}}}}",
		restart.PID, restart.Seen.X, restart.Seen.Y, wanted)

	// Only the newest automatic buffer is available to if-shell. Raise the
	// limit for the capture so it cannot evict the user's clipboard.
	output, err := b.run(ctx, "set-option", "-p", "-t", pane, wanted, literal(restart.Seen.Styled+"\n"), ";",
		"set-option", "-gF", limit, "#{buffer-limit}", ";",
		"set-option", "-s", "buffer-limit", "2147483647", ";",
		"capture-pane", "-e", "-t", pane, ";",
		"set-option", "-sF", "buffer-limit", "#{"+limit+"}", ";", "set-option", "-gu", limit, ";",
		"if-shell", "-F", "-t", pane, condition, stop, decline)
	if err != nil {
		return err
	}
	switch strings.TrimSpace(string(output)) {
	case guardWrote:
		return nil
	case guardUnavailable:
		return errFullGuardUnavailable
	default:
		return errRestartPaneChanged
	}
}

func (b *Backend) waitForPaneExit(ctx context.Context, pane mux.PaneID, pid int) error {
	wait, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	ticks := time.NewTicker(50 * time.Millisecond)
	defer ticks.Stop()
	for {
		output, err := b.run(wait, "display-message", "-p", "-t", string(pane), guardPID+":#{pane_dead}")
		if err != nil {
			return err
		}
		switch strings.TrimSpace(string(output)) {
		case fmt.Sprintf("%d:1", pid):
			return nil
		// tmux 3.8 can clear pane_pid before pane_dead exposes the tracked PID.
		case fmt.Sprintf("%d:0", pid), ":0":
		default:
			return errors.New("the pane's process changed while waiting for it to exit")
		}
		select {
		case <-wait.Done():
			return errors.New("the agent did not exit; no replacement was started")
		case <-ticks.C:
		}
	}
}
