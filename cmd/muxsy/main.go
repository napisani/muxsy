package main

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"

	tea "charm.land/bubbletea/v2"

	"github.com/napisani/muxsy/api/apiclient"
	"github.com/napisani/muxsy/internal/command"
	"github.com/napisani/muxsy/internal/host"
	"github.com/napisani/muxsy/internal/ui/cli"
)

var Version = "dev"
var GitCommit = "unknown"
var BuildDate = "unknown"

// environment is everything the commands need from outside the process.
type environment struct {
	local  command.Runner
	logger *slog.Logger
	self   host.Name
	stdout io.Writer
	stderr io.Writer
	// stdin is the terminal a failure waits on; nil never waits.
	stdin *os.File
	// configPath is the init.lua to load; empty loads none.
	configPath string
	// runProgram runs the picker's terminal interface.
	runProgram func(tea.Model) error
}

func runTerminalProgram(model tea.Model) error {
	_, err := tea.NewProgram(model).Run()
	return err
}

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	if cli.PrintRequestedHelp(os.Stdout, args) {
		return 0
	}
	logger, closeLog := newLogger(os.Getenv("MUXSY_LOG"), os.Stderr)
	defer func() { _ = closeLog() }()
	return runWith(args, environment{
		local:  command.Logged(command.Local{}, logger, string(host.Local)),
		logger: logger,
		self:   host.SelfName(),
		stdout: os.Stdout,
		stderr: os.Stderr,
		stdin:  os.Stdin,

		configPath: defaultConfigPath(),
		runProgram: runTerminalProgram,
	})
}

// defaultConfigPath is MUXSY_CONFIG, else the init.lua under the XDG
// config directory.
func defaultConfigPath() string {
	if path := os.Getenv("MUXSY_CONFIG"); path != "" {
		return path
	}
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "muxsy", "init.lua")
}

// privateControlDir holds ssh's control sockets: the daemon's runtime
// directory, private to this user, which MUXSY_RUNTIME_DIR moves when a
// socket's path would be too long for the OS.
func privateControlDir() (string, error) {
	paths, err := apiclient.DefaultPaths()
	if err == nil {
		err = paths.Prepare()
	}
	if err != nil {
		return "", fmt.Errorf("no private directory for ssh sockets: %w", err)
	}
	if longest := paths.Dir + sshSocketName; len(longest) > apiclient.MaxSocketPath {
		return "", &apiclient.PathTooLongError{Path: longest}
	}
	return paths.Dir, nil
}

// sshSocketName is the longest name ssh gives a control socket here:
// "/ssh-", the 40 hex digits %C expands to, and the 17-byte suffix of the
// temporary name it binds first.
const sshSocketName = "/ssh-" + "0123456789012345678901234567890123456789" + ".0123456789abcdef"

// runWith dispatches public commands and private hook, tmux and SSH helpers.
func runWith(args []string, env environment) int {
	if len(args) == 0 {
		usage(env.stderr)
		return 2
	}
	rest := args[1:]
	switch args[0] {
	case "tui":
		return runTUI(env, rest)
	case "daemon":
		return runDaemon(rest, env)
	case "config":
		return runConfig(env, rest)
	case "doctor", "restore", "web":
		return runCLI(env, "", args)
	case "session", "host", "repo", "automation":
		return runCLI(env, args[0], rest)
	case "mesh":
		return runMesh(env, rest)
	case "worktree":
		return runWorktree(env, rest)
	case "agent":
		return runAgent(env, rest)
	case "internal":
		return runInternal(env, rest)
	case "--version":
		fmt.Printf("muxsy version %s\nCommit: %s\nBuild date: %s\n", Version, GitCommit, BuildDate)
		return 0
	}
	usage(env.stderr)
	return 2
}

// runAgent runs the agent commands: adapter and mcp here, the rest through
// the daemon.
func runAgent(env environment, args []string) int {
	if len(args) > 0 {
		switch args[0] {
		case "adapter":
			return runAdapter(env, args[1:])
		case "mcp":
			return runMCP(env, args[1:])
		}
	}
	return runCLI(env, "agent", args)
}

// runInternal runs helpers invoked by hooks, tmux and SSH.
func runInternal(env environment, args []string) int {
	if len(args) > 0 {
		switch args[0] {
		case "agent-event":
			return runAgentEvent(env, args[1:])
		case "attach-client":
			return runAttachClient(env, args[1:])
		case "host-window":
			return runHostWindow(env, args[1:])
		case "worktree-setup":
			return runWorktreeSetupPane(env, args[1:])
		case "await-worktree":
			return runAwaitWorktree(env, args[1:])
		case "notify":
			// tmux runs this from its hooks, which must never fail loudly.
			if len(args) != 2 {
				return 0
			}
			return runNotify(args[1])
		}
	}
	usage(env.stderr)
	return 2
}

func usage(stderr io.Writer) {
	cli.RootHelp(stderr)
}
