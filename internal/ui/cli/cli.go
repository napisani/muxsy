// Package cli is muxsy's command line over the daemon's API: the session,
// agent, host, repo, worktree and automation commands, each a few calls to
// the local daemon.
package cli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
)

// Env is everything the commands need from outside the process.
type Env struct {
	Stdout io.Writer
	Stderr io.Writer
	// Stdin is where a message given as "-" is read from; nil has none.
	Stdin io.Reader
	// Connect reaches the local daemon, starting one when none runs.
	Connect func(context.Context) (*apiclient.Client, error)
	// Hello is how the running local daemon describes itself.
	Hello func(context.Context) (api.Hello, error)
	// Caller is the terminal the command runs in.
	Caller api.Caller
	// Usage prints every command's usage.
	Usage func()
	// Version is this muxsy's build, which muxsy doctor compares with the
	// daemons'.
	Version string
}

// connectTimeout bounds reaching the daemon, which may have to start first.
const connectTimeout = 8 * time.Second

// Command is one command of the command line: `muxsy NOUN VERB ...`, or
// `muxsy VERB ...` with no Noun, and what runs it with the arguments after
// the verb.
type Command struct {
	Noun, Verb string
	Run        func(env Env, args []string) int
}

// Name is the command as typed after muxsy.
func (c Command) Name() string {
	if c.Noun == "" {
		return c.Verb
	}
	return c.Noun + " " + c.Verb
}

// Commands are every command this package serves. cmd/muxsy's parity test
// holds them, the MCP tools and the daemon's methods to one table.
var Commands = []Command{
	{"", "doctor", runDoctor},
	{"", "restore", runRestore},
	{"", "web", runWeb},
	{"session", "list", runList},
	{"session", "kill", exactly(1, func(env Env, args []string) int { return runKill(env, args[0]) })},
	{"session", "set", exactly(3, func(env Env, args []string) int { return runSet(env, args[0], args[1], args[2]) })},
	{"agent", "list", runAgents},
	{"agent", "send", runSend},
	{"agent", "spawn", runSpawn},
	{"agent", "fork", runFork},
	{"agent", "models", runModels},
	{"agent", "wait", runWait},
	{"agent", "read", runRead},
	{"agent", "input", runInput},
	{"agent", "mark", runMark},
	{"agent", "log", runLog},
	{"host", "pair", pairVerb("pair")},
	{"host", "pairings", pairVerb("pairings")},
	{"host", "revoke", pairVerb("revoke")},
	{"repo", "list", runRepoList},
	{"repo", "status", runRepoStatus},
	{"repo", "trust", runRepoTrust},
	{"worktree", "create", runWorktreeCreate},
	{"worktree", "list", runWorktreeList},
	{"worktree", "remove", runWorktreeRemove},
	{"worktree", "merge", runWorktreeMerge},
	{"worktree", "adopt", runWorktreeAdopt},
	{"worktree", "prune", runWorktreePrune},
	{"automation", "list", runAutomationList},
	{"automation", "add", runAutomationAdd},
	{"automation", "runs", runAutomationRuns},
	{"automation", "remove", automationVerb("remove")},
	{"automation", "pause", automationVerb("pause")},
	{"automation", "resume", automationVerb("resume")},
	{"automation", "run", automationVerb("run")},
}

// Run runs the command verb args[0] of noun.
func Run(env Env, noun string, args []string) int {
	if len(args) > 0 {
		for _, command := range Commands {
			if command.Noun == noun && command.Verb == args[0] {
				return command.Run(env, args[1:])
			}
		}
	}
	env.Usage()
	return 2
}

// exactly runs run with exactly count arguments, and shows the usage
// otherwise.
func exactly(count int, run func(Env, []string) int) func(Env, []string) int {
	return func(env Env, args []string) int {
		if len(args) != count {
			env.Usage()
			return 2
		}
		return run(env, args)
	}
}

func pairVerb(verb string) func(Env, []string) int {
	return func(env Env, args []string) int { return runPair(env, append([]string{verb}, args...)) }
}

func automationVerb(verb string) func(Env, []string) int {
	return func(env Env, args []string) int { return runAutomationVerb(env, verb, args) }
}

// flags is a command's flag set, reporting to stderr.
func flags(env Env, name string) *flag.FlagSet {
	set := flag.NewFlagSet(name, flag.ContinueOnError)
	set.SetOutput(env.Stderr)
	return set
}

func printJSON[T any](env Env, value T) {
	encoder := json.NewEncoder(env.Stdout)
	encoder.SetIndent("", "  ")
	_ = encoder.Encode(value)
}

func fail(env Env, err error) int {
	_, _ = fmt.Fprintln(env.Stderr, err)
	return 1
}
