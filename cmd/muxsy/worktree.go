package main

import (
	"context"
	"flag"
	"fmt"
	"maps"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
	"github.com/napisani/muxsy/internal/command"
	"github.com/napisani/muxsy/internal/pace"
	"github.com/napisani/muxsy/internal/ui/cli"
)

// runWorktree runs the worktree commands: setup here, since it runs in this
// terminal, the rest through the daemon.
func runWorktree(env environment, args []string) int {
	if len(args) > 0 && args[0] == "setup" {
		set := flag.NewFlagSet("worktree setup", flag.ContinueOnError)
		set.SetOutput(env.stderr)
		files := cli.SetupFilesFlag(set)
		if set.Parse(args[1:]) != nil || set.NArg() != 1 {
			_, _ = fmt.Fprintln(env.stderr, "usage: muxsy worktree setup [--files] WORKTREE")
			return 2
		}
		if err := setUp(env, set.Arg(0), *files); err != nil {
			_, _ = fmt.Fprintln(env.stderr, "muxsy:", err)
			return 1
		}
		return 0
	}
	return runCLI(env, "worktree", args)
}

// setupWait bounds reaching the daemon around a setup, which itself has no
// time limit.
const setupWait = time.Minute

// setUp runs a worktree's setup commands in this terminal, in order, and
// tells the daemon how it went.
func setUp(env environment, ref string, files bool) error {
	ctx, cancel := context.WithTimeout(context.Background(), setupWait)
	plan, err := withDaemon(ctx, func(client *apiclient.Client) (api.WorktreeSetup, error) {
		return client.WorktreeSetup(ctx, api.WorktreeSetupParams{Worktree: ref, Files: files})
	})
	cancel()
	for _, warning := range plan.Warnings {
		_, _ = fmt.Fprintln(env.stderr, "muxsy:", warning)
	}
	if err != nil {
		return err
	}
	// Ctrl-C stops the command running, not this process, which reports the
	// setup failed; closing the pane ends it, reported the same way.
	interrupts := make(chan os.Signal, 1)
	signal.Notify(interrupts, os.Interrupt, syscall.SIGHUP, syscall.SIGTERM)
	defer signal.Stop(interrupts)
	failure := ""
	for _, line := range plan.Commands {
		_, _ = fmt.Fprintf(env.stdout, "\x1b[1m==> %s\x1b[0m\n", line)
		if err := command.Interact([]string{loginShell(), "-lc", shellScript(plan.Path, line, plan.Env)}, os.Stdin, env.stdout, env.stderr); err != nil {
			failure = fmt.Sprintf("%q failed: %v", line, err)
			break
		}
		select {
		case received := <-interrupts:
			failure = fmt.Sprintf("interrupted by %s", received)
		default:
		}
		if failure != "" {
			break
		}
	}
	ctx, cancel = context.WithTimeout(context.Background(), setupWait)
	defer cancel()
	_, err = withDaemon(ctx, func(client *apiclient.Client) (struct{}, error) {
		return struct{}{}, client.WorktreeSetupDone(ctx, api.WorktreeSetupDoneParams{Worktree: plan.Path, Failure: failure})
	})
	if failure != "" {
		return fmt.Errorf("setup stopped: %s; fix it, then run `muxsy worktree setup %s`", failure, plan.Path)
	}
	if err == nil && len(plan.Commands) > 0 {
		_, _ = fmt.Fprintln(env.stdout, "muxsy: the worktree is set up")
	}
	return err
}

// runWorktreeSetupPane is the setup pane's command: `muxsy internal
// worktree-setup PATH -- ARGV`. It runs the setup, then becomes ARGV, which
// keeps the pane, whatever the outcome.
func runWorktreeSetupPane(env environment, args []string) int {
	path, argv, ok := paneArgs(args)
	if !ok {
		usage(env.stderr)
		return 2
	}
	if err := setUp(env, path, false); err != nil {
		_, _ = fmt.Fprintln(env.stderr, "muxsy:", err)
	}
	return become(env, argv)
}

// awaitPoll is how often a waiting pane asks after its worktree.
var awaitPoll = pace.Of(500 * time.Millisecond)

// runAwaitWorktree is an agent pane's command while its worktree is set up:
// `muxsy internal await-worktree PATH -- ARGV`. It becomes ARGV, the agent,
// once setup succeeds, so the agent keeps the pane's process. After a failed
// setup it keeps waiting for one that succeeds, and offers a shell to fix it in.
func runAwaitWorktree(env environment, args []string) int {
	path, argv, ok := paneArgs(args)
	if !ok {
		usage(env.stderr)
		return 2
	}
	waiting, told := false, false
	var asked <-chan struct{}
	for {
		ctx, cancel := context.WithTimeout(context.Background(), connectTimeout)
		listed, err := listRunning(ctx)
		cancel()
		if err == nil {
			index := slices.IndexFunc(listed.Worktrees, func(worktree api.Worktree) bool { return worktree.Path == path })
			switch {
			case index < 0:
				_, _ = fmt.Fprintln(env.stderr, "muxsy: the worktree is gone")
				return become(env, nil)
			case listed.Worktrees[index].State == "ready":
				return become(env, argv)
			case listed.Worktrees[index].State == "setup_failed":
				if !told {
					told = true
					_, _ = fmt.Fprintf(env.stderr, "muxsy: setup failed: %s\nmuxsy: %s starts here once `muxsy worktree setup %s` succeeds.\nmuxsy: press Enter for a shell to fix it in; leaving the shell returns here.\n", listed.Worktrees[index].Reason, argv[0], path)
				}
				if asked == nil {
					// Ctrl-C would end the pane, and the agent's place with it.
					signal.Notify(make(chan os.Signal, 1), os.Interrupt)
					asked = enterPressed()
				}
				select {
				case <-asked:
					// Its exit status is the last command's, which says nothing here.
					_ = command.Interact([]string{loginShell(), "-l"}, os.Stdin, env.stdout, env.stderr)
					asked, told = nil, false
				case <-time.After(awaitPoll):
				}
				continue
			case listed.Worktrees[index].State != "creating" && listed.Worktrees[index].State != "setting_up" && listed.Worktrees[index].State != "merging":
				_, _ = fmt.Fprintf(env.stderr, "muxsy: the worktree is %s\n", listed.Worktrees[index].State)
				return become(env, nil)
			}
		}
		told = false
		if !waiting {
			_, _ = fmt.Fprintln(env.stdout, "muxsy: waiting for the worktree's setup…")
			waiting = true
		}
		time.Sleep(awaitPoll)
	}
}

// enterPressed closes once the person presses Enter, or the pane has no one
// to ask. It reads nothing after that, so what runs next has the input.
func enterPressed() <-chan struct{} {
	asked := make(chan struct{})
	go func() {
		defer close(asked)
		for key := make([]byte, 1); ; {
			if n, err := os.Stdin.Read(key); err != nil || n == 1 && key[0] == '\n' {
				return
			}
		}
	}()
	return asked
}

// listRunning lists the worktrees of the daemon that runs now. A waiting pane
// starts no daemon, which would outlive a `daemon stop`; it waits for the next
// muxsy command to start one.
func listRunning(ctx context.Context) (api.Worktrees, error) {
	paths, err := apiclient.DefaultPaths()
	if err != nil {
		return api.Worktrees{}, err
	}
	client, err := apiclient.Dial(ctx, paths.Socket())
	if err != nil {
		return api.Worktrees{}, err
	}
	defer func() { _ = client.Close() }()
	return client.WorktreeList(ctx, api.WorktreeListParams{})
}

// paneArgs splits PATH -- ARGV.
func paneArgs(args []string) (string, []string, bool) {
	if len(args) < 2 || args[1] != "--" {
		return "", nil, false
	}
	return args[0], args[2:], true
}

// become replaces this process with argv, or with a login shell when argv
// is empty, so the pane keeps running what the user expects.
func become(env environment, argv []string) int {
	if len(argv) == 0 {
		argv = []string{loginShell(), "-l"}
	}
	path, err := command.Find(argv[0])
	if err == nil {
		err = syscall.Exec(path, argv, os.Environ())
	}
	_, _ = fmt.Fprintf(env.stderr, "muxsy: start %s: %v\n", argv[0], err)
	return 1
}

func loginShell() string {
	if shell := os.Getenv("SHELL"); shell != "" {
		return shell
	}
	return "/bin/sh"
}

// shellScript runs line in dir with vars exported.
func shellScript(dir, line string, vars map[string]string) string {
	var script strings.Builder
	for _, key := range slices.Sorted(maps.Keys(vars)) {
		fmt.Fprintf(&script, "export %s=%s\n", key, command.Quote(vars[key]))
	}
	fmt.Fprintf(&script, "cd %s || exit\n%s\n", command.Quote(dir), line)
	return script.String()
}

// withDaemon runs one call on a connection to this host's daemon.
func withDaemon[T any](ctx context.Context, do func(*apiclient.Client) (T, error)) (T, error) {
	var zero T
	client, err := connectDaemon(ctx)
	if err != nil {
		return zero, err
	}
	defer func() { _ = client.Close() }()
	return do(client)
}
