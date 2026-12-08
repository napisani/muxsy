package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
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

// runPick opens the picker in the tmux popup it runs in.
func runPick(env environment) int {
	err := picker.Run(picker.Options{
		Connect: connectDaemon, Caller: api.CallerFrom(os.Getenv), GitHub: ghcli.New(env.local),
		Logger: env.logger, Program: env.runProgram,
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
