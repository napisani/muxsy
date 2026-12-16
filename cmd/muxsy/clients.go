package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"

	tea "charm.land/bubbletea/v2"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
	"github.com/napisani/muxsy/internal/command"
	"github.com/napisani/muxsy/internal/github/ghcli"
	"github.com/napisani/muxsy/internal/ui/cli"
	"github.com/napisani/muxsy/internal/ui/picker"
)

// connectDaemon reaches this host's daemon, starting it when it is not
// running.
func connectDaemon(ctx context.Context) (*apiclient.Client, error) {
	paths, err := apiclient.DefaultPaths()
	if err != nil {
		return nil, err
	}
	return apiclient.Connect(ctx, paths, startDaemon(paths))
}

// daemonHello is how this host's running daemon describes itself.
func daemonHello(ctx context.Context) (api.Hello, error) {
	paths, err := apiclient.DefaultPaths()
	if err != nil {
		return api.Hello{}, err
	}
	return apiclient.FetchHello(ctx, paths.Socket())
}

// runCLI runs one of the commands that only call the daemon.
func runCLI(env environment, noun string, args []string) int {
	cliEnv := cli.Env{
		Stdout: env.stdout, Stderr: env.stderr,
		Connect: connectDaemon, Hello: daemonHello, Caller: api.CallerFrom(os.Getenv),
		Usage: func() { usage(env.stderr) }, Version: Version,
	}
	// A nil *os.File in the interface would not read as no input.
	if env.stdin != nil {
		cliEnv.Stdin = env.stdin
	}
	return cli.Run(cliEnv, noun, args)
}

func runTUI(env environment, args []string) int {
	const usage = "usage: muxsy tui [inbox|automations|create] (default: session picker)"
	var view string
	switch {
	case len(args) == 0:
	case len(args) == 1 && (args[0] == "inbox" || args[0] == "automations" || args[0] == "create"):
		view = args[0]
	default:
		_, _ = fmt.Fprintln(env.stderr, usage)
		return 2
	}
	err := picker.Run(picker.Options{View: view,
		Connect: connectDaemon, Hello: daemonHello, Caller: api.CallerFrom(os.Getenv), GitHub: ghcli.New(env.local),
		Logger: env.logger, Program: env.runProgram, ExecDiff: execDiff,
	})
	if errors.Is(err, picker.ErrUnavailable) {
		if paths, pathsErr := apiclient.DefaultPaths(); pathsErr == nil {
			err = fmt.Errorf("%w\nlog: %s", err, paths.Log())
		}
		showFailure(env, err)
		return 1
	}
	if err != nil {
		_, _ = fmt.Fprintln(env.stderr, err)
		return 1
	}
	return 0
}

func execDiff(argv []string, target api.SessionDiffContext, done tea.ExecCallback) tea.Cmd {
	base := target.Before
	if target.Comparison == "" {
		base = "HEAD"
	}
	// Override inherited identifiers even when the selected pane has no agent.
	env := []string{
		"MUXSY_DIFF_ROOT=" + target.Root,
		"MUXSY_DIFF_COMPARISON=" + target.Comparison,
		"MUXSY_DIFF_BASE=" + base,
		"MUXSY_DIFF_AFTER=" + target.After,
		"MUXSY_DIFF_AGENT_KIND=" + target.AgentKind,
		"MUXSY_DIFF_CONVERSATION=" + target.Conversation,
	}
	if target.Comparison != "" {
		// The viewer can read blobs long after the daemon resolved the range.
		env = append(env, "GIT_NO_LAZY_FETCH=1", "GIT_NO_REPLACE_OBJECTS=1")
	}
	return tea.ExecProcess(command.InteractiveCommand(argv, target.Root, env), done)
}

// showFailure prints err and, on a terminal, waits for Enter: the picker runs
// in a popup that closes, with its output, as soon as it exits.
func showFailure(env environment, err error) {
	_, _ = fmt.Fprintf(env.stderr, "muxsy: %v\n", err)
	if env.stdin == nil {
		return
	}
	if info, statErr := env.stdin.Stat(); statErr == nil && info.Mode()&os.ModeCharDevice != 0 {
		_, _ = fmt.Fprint(env.stderr, "press Enter to close")
		_, _ = bufio.NewReader(env.stdin).ReadString('\n')
	}
}
