package cli

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
	"github.com/napisani/muxsy/internal/ui/present"
)

// parse reads flags wherever they are among the arguments, which the flag
// package stops at, and returns the others.
func parse(set *flag.FlagSet, args []string) ([]string, error) {
	var positional []string
	for {
		if err := set.Parse(args); err != nil {
			return nil, err
		}
		args = set.Args()
		if len(args) == 0 {
			return positional, nil
		}
		positional, args = append(positional, args[0]), args[1:]
	}
}

// call connects to the daemon and runs one call.
func call[T any](env Env, timeout time.Duration, run func(context.Context, *apiclient.Client) (T, error)) (T, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	var zero T
	client, err := env.Connect(ctx)
	if err != nil {
		return zero, err
	}
	defer func() { _ = client.Close() }()
	return run(ctx, client)
}

// directory is dir on host: made absolute here, or the working directory;
// another host's directory is passed as given, a leading "~" for that host's
// home, which only its daemon knows.
func directory(host, dir string) (string, error) {
	switch {
	case host != "" && dir == "":
		return "", fmt.Errorf("name a directory on %s", host)
	case host != "":
		return dir, nil
	case dir == "":
		return os.Getwd()
	}
	return filepath.Abs(dir)
}

// oneDirectory is the optional DIR argument.
func oneDirectory(host string, args []string) (string, error) {
	switch len(args) {
	case 0:
		return directory(host, "")
	case 1:
		return directory(host, args[0])
	}
	return "", errors.New("give at most one directory")
}

// hostFlag is a command's --host: the host it acts on, this one by default.
func hostFlag(set *flag.FlagSet) *string {
	return set.String("host", "", "act on this linked host instead of this one")
}

func warn(env Env, warnings []string) {
	for _, warning := range warnings {
		_, _ = fmt.Fprintln(env.Stderr, "muxsy: "+present.Printable(warning))
	}
}

func bindRepoList(set *flag.FlagSet) handler {
	on := hostFlag(set)
	asJSON := set.Bool("json", false, "print the repos as JSON")
	return func(env Env, args []string) int {
		if positional, err := parse(set, args); err != nil || len(positional) > 0 {
			_, _ = fmt.Fprintln(env.Stderr, "usage: muxsy repo list [--host HOST] [--json]")
			return 2
		}
		repos, err := call(env, connectTimeout, func(ctx context.Context, client *apiclient.Client) (api.Repos, error) {
			return client.RepoList(ctx, api.RepoListParams{Host: *on})
		})
		if err != nil {
			return fail(env, err)
		}
		if *asJSON {
			printJSON(env, repos.Repos)
			return 0
		}
		for _, repo := range repos.Repos {
			_, _ = fmt.Fprintf(env.Stdout, "%s\t%s\t%s\n", repo.Name, repo.Root, repo.Config.State)
		}
		return 0
	}
}

func bindRepoStatus(set *flag.FlagSet) handler {
	on := hostFlag(set)
	asJSON := set.Bool("json", false, "print the repo as JSON")
	return func(env Env, args []string) int {
		positional, err := parse(set, args)
		if err != nil || len(positional) > 1 {
			_, _ = fmt.Fprintln(env.Stderr, "usage: muxsy repo status [DIR] [--host HOST] [--json]")
			return 2
		}
		dir, err := oneDirectory(*on, positional)
		if err != nil {
			return fail(env, err)
		}
		repo, err := call(env, connectTimeout, func(ctx context.Context, client *apiclient.Client) (api.Repo, error) {
			return client.RepoStatus(ctx, api.RepoParams{Host: *on, Dir: dir})
		})
		if err != nil {
			return fail(env, err)
		}
		if *asJSON {
			printJSON(env, repo)
			return 0
		}
		_, _ = fmt.Fprint(env.Stdout, describeRepo(repo))
		return 0
	}
}

// describeRepo is a repo and what its file sets, a line each.
func describeRepo(repo api.Repo) string {
	var out strings.Builder
	fmt.Fprintf(&out, "repo      %s (%s)\n", repo.Name, repo.Root)
	if repo.DefaultLine != "" {
		fmt.Fprintf(&out, "default   %s\n", repo.DefaultLine)
	}
	fmt.Fprintf(&out, "config    %s: %s\n", repo.Config.Path, repo.Config.State)
	if repo.Config.Problem != "" {
		fmt.Fprintf(&out, "problem   %s\n", repo.Config.Problem)
	}
	if repo.Config.State != "trusted" {
		return out.String()
	}
	fmt.Fprintf(&out, "base      %s\n", repo.Config.Base)
	for label, values := range map[string][]string{"setup": repo.Config.Setup, "teardown": repo.Config.Teardown, "copy": repo.Config.Copy, "symlink": repo.Config.Symlink} {
		if len(values) > 0 {
			fmt.Fprintf(&out, "%-9s %s\n", label, strings.Join(values, "; "))
		}
	}
	if len(repo.Config.Profiles) > 0 {
		fmt.Fprintf(&out, "profiles  %s\n", strings.Join(repo.Config.Profiles, ", "))
	}
	if repo.Config.Layout {
		fmt.Fprintln(&out, "layout    its own prepare_layout")
	}
	return out.String()
}

// runRepoTrust shows the repo's file, with what changed since it was last
// trusted, and records it as trusted once the user agrees.
func bindRepoTrust(set *flag.FlagSet) handler {
	on := hostFlag(set)
	yes := set.Bool("yes", false, "trust it without asking")
	return func(env Env, args []string) int {
		positional, err := parse(set, args)
		if err != nil || len(positional) > 1 {
			_, _ = fmt.Fprintln(env.Stderr, "usage: muxsy repo trust [DIR] [--host HOST] [--yes]")
			return 2
		}
		dir, err := oneDirectory(*on, positional)
		if err != nil {
			return fail(env, err)
		}
		repo, err := call(env, connectTimeout, func(ctx context.Context, client *apiclient.Client) (api.Repo, error) {
			return client.RepoStatus(ctx, api.RepoParams{Host: *on, Dir: dir})
		})
		if err != nil {
			return fail(env, err)
		}
		switch repo.Config.State {
		case "absent":
			return fail(env, fmt.Errorf("%s has no .muxsy.lua", repo.Root))
		case "trusted":
			_, _ = fmt.Fprintf(env.Stdout, "%s is trusted as it is\n", repo.Config.Path)
			return 0
		}
		if repo.Config.Previous != "" {
			_, _ = fmt.Fprintf(env.Stdout, "%s changed since you trusted it:\n%s\n", repo.Config.Path, present.Printable(Diff(repo.Config.Previous, repo.Config.Content)))
		} else {
			_, _ = fmt.Fprintf(env.Stdout, "%s runs code muxsy reads only once you trust it:\n%s\n", repo.Config.Path, present.Printable(repo.Config.Content))
		}
		if !*yes {
			_, _ = fmt.Fprint(env.Stdout, "Trust this file? [y/N] ")
			if env.Stdin == nil {
				return fail(env, errors.New("no terminal to ask; pass --yes"))
			}
			answer, _ := bufio.NewReader(env.Stdin).ReadString('\n')
			if strings.ToLower(strings.TrimSpace(answer)) != "y" {
				_, _ = fmt.Fprintln(env.Stdout, "not trusted")
				return 1
			}
		}
		trusted, err := call(env, connectTimeout, func(ctx context.Context, client *apiclient.Client) (api.Repo, error) {
			return client.RepoTrust(ctx, api.RepoTrustParams{Host: *on, Dir: dir, Hash: repo.Config.Hash})
		})
		if err != nil {
			return fail(env, err)
		}
		_, _ = fmt.Fprintf(env.Stdout, "trusted %s\n", trusted.Config.Path)
		if trusted.Config.State == "invalid" {
			return fail(env, fmt.Errorf("but it does not load: %s", trusted.Config.Problem))
		}
		return 0
	}
}

// startFlags are the flags that say what a new worktree checks out.
type startFlags struct {
	base, remote, profile *string
	existing, open        *bool
	review                *string
	noFiles, noSetup      *bool
}

func addStartFlags(set *flag.FlagSet) startFlags {
	return startFlags{
		base:     set.String("base", "", "start a new line from this revision; the repo's base by default"),
		existing: set.Bool("existing", false, "check out the existing line NAME"),
		remote:   set.String("remote", "", "fetch NAME from this remote and track it"),
		review:   set.String("review", "", "check out this review, such as a pull request, by its number or address"),
		profile:  set.String("profile", "", "the repo's profile to use, such as review"),
		open:     set.Bool("open-if-exists", false, "open the worktree if it exists"),
		noFiles:  set.Bool("no-files", false, "copy no files into it"),
		noSetup:  set.Bool("no-setup", false, "run no setup in it"),
	}
}

// create is the worktree the flags and line ask for.
func (f startFlags) create(line string) (api.CreateWorktree, error) {
	chosen := 0
	for _, set := range []bool{*f.base != "", *f.existing, *f.remote != "", *f.review != ""} {
		if set {
			chosen++
		}
	}
	if chosen > 1 {
		return api.CreateWorktree{}, errors.New("give one of --base, --existing, --remote and --review")
	}
	create := api.CreateWorktree{Profile: *f.profile, OpenIfExists: *f.open, NoFiles: *f.noFiles, NoSetup: *f.noSetup}
	switch {
	case *f.review != "":
		create.Start.Review = &api.StartReview{Review: *f.review, Line: line}
	case line == "":
		return api.CreateWorktree{}, errors.New("name the worktree's line")
	case *f.existing:
		create.Start.Existing = &api.StartExisting{Line: line}
	case *f.remote != "":
		create.Start.Remote = &api.StartRemote{Remote: *f.remote, Line: line}
	default:
		create.Start.New = &api.StartNew{Line: line, From: *f.base}
	}
	return create, nil
}

const createUsage = "usage: muxsy worktree create [NAME] [--host HOST] [--dir DIR] [--base REV | --existing | --remote REMOTE | --review ID] [--profile P] [--open-if-exists] [--no-files] [--no-setup] [--agent KIND [--prompt TEXT|-] [--model MODEL] [--effort LEVEL]] [--json]"

func bindWorktreeCreate(set *flag.FlagSet) handler {
	on := hostFlag(set)
	dirFlag := set.String("dir", "", "a directory of the repo; the current one by default")
	start := addStartFlags(set)
	agent := set.String("agent", "", "start this agent in the worktree's agent pane")
	promptFlag := set.String("prompt", "", "the agent's first prompt; - reads it from standard input")
	model, effort := addTuningFlags(set)
	asJSON := set.Bool("json", false, "print the worktree as JSON")
	return func(env Env, args []string) int {
		positional, err := parse(set, args)
		if err != nil || len(positional) > 1 || ((*promptFlag != "" || *model != "" || *effort != "") && *agent == "") {
			_, _ = fmt.Fprintln(env.Stderr, createUsage)
			return 2
		}
		line := ""
		if len(positional) == 1 {
			line = positional[0]
		}
		create, err := start.create(line)
		if err != nil {
			_, _ = fmt.Fprintln(env.Stderr, err)
			_, _ = fmt.Fprintln(env.Stderr, createUsage)
			return 2
		}
		dir, err := directory(*on, *dirFlag)
		if err != nil {
			return fail(env, err)
		}
		prompt, err := messageText(env, []string{*promptFlag})
		if err != nil {
			return fail(env, err)
		}
		created, err := call(env, api.WorktreeTimeout, func(ctx context.Context, client *apiclient.Client) (api.WorktreeCreated, error) {
			return client.WorktreeCreate(ctx, api.WorktreeCreateParams{Host: *on, Dir: dir, CreateWorktree: create, Agent: *agent, Prompt: prompt, AgentTuning: api.AgentTuning{Model: *model, Effort: *effort}})
		})
		warn(env, created.Warnings)
		if err != nil {
			return fail(env, err)
		}
		if *asJSON {
			printJSON(env, created)
			return 0
		}
		verb := "made"
		if created.Reused {
			verb = "opened"
		}
		line = fmt.Sprintf("%s %s at %s", verb, created.Worktree.Name, created.Worktree.Path)
		if created.Worktree.Line != "" {
			line += " on " + created.Worktree.Line
		}
		if created.Agent != "" {
			line += "; agent " + created.Agent
		}
		_, _ = fmt.Fprintln(env.Stdout, line)
		return 0
	}
}

func bindWorktreeList(set *flag.FlagSet) handler {
	on := hostFlag(set)
	asJSON := set.Bool("json", false, "print the worktrees as JSON")
	return func(env Env, args []string) int {
		positional, err := parse(set, args)
		if err != nil || len(positional) > 1 {
			_, _ = fmt.Fprintln(env.Stderr, "usage: muxsy worktree list [REPO] [--host HOST] [--json]")
			return 2
		}
		repo := ""
		if len(positional) == 1 {
			repo = positional[0]
		}
		listed, err := call(env, connectTimeout, func(ctx context.Context, client *apiclient.Client) (api.Worktrees, error) {
			return client.WorktreeList(ctx, api.WorktreeListParams{Host: *on, Repo: repo})
		})
		if err != nil {
			return fail(env, err)
		}
		if *asJSON {
			printJSON(env, listed.Worktrees)
			return 0
		}
		for _, worktree := range listed.Worktrees {
			state := worktree.State
			if worktree.Reason != "" {
				state += " (" + present.Printable(worktree.Reason) + ")"
			}
			_, _ = fmt.Fprintf(env.Stdout, "%s/%s\t%s\t%s\tbase %s\t%s\n", worktree.Repo, worktree.Name, worktree.Line, worktree.Path, orDash(worktree.Base), state)
		}
		return 0
	}
}

func orDash(text string) string {
	if text == "" {
		return "-"
	}
	return text
}

func bindWorktreeRemove(set *flag.FlagSet) handler {
	on := hostFlag(set)
	force := set.Bool("force", false, "discard its changes, delete an unmerged line, and go on past a failing teardown")
	keepLine := set.Bool("keep-line", false, "keep its line")
	deleteLine := set.Bool("delete-line", false, "delete its line if merged; with --force, even if not")
	asJSON := set.Bool("json", false, "print what happened as JSON")
	return func(env Env, args []string) int {
		positional, err := parse(set, args)
		if err != nil || len(positional) != 1 || (*keepLine && *deleteLine) {
			_, _ = fmt.Fprintln(env.Stderr, "usage: muxsy worktree remove WORKTREE [--host HOST] [--force] [--keep-line | --delete-line] [--json]")
			return 2
		}
		params := api.WorktreeRemoveParams{Host: *on, Worktree: reference(*on, positional[0]), Force: *force}
		switch {
		case *keepLine:
			params.Line = "keep"
		case *deleteLine && *force:
			params.Line = "delete"
		case *deleteLine:
			params.Line = "delete_merged"
		}
		removed, err := call(env, api.WorktreeTimeout, func(ctx context.Context, client *apiclient.Client) (api.WorktreeRemoved, error) {
			return client.WorktreeRemove(ctx, params)
		})
		warn(env, removed.Warnings)
		if err != nil {
			return fail(env, err)
		}
		if *asJSON {
			printJSON(env, removed)
			return 0
		}
		line := "removed " + removed.Path
		if removed.Line != "" {
			line += "; its line: " + removed.Line
		}
		_, _ = fmt.Fprintln(env.Stdout, line)
		return 0
	}
}

// reference is a worktree argument: a name, or a path made absolute here;
// another host's is passed as given.
func reference(host, arg string) string {
	if host != "" {
		return arg
	}
	if strings.HasPrefix(arg, ".") || strings.HasPrefix(arg, "/") || strings.HasPrefix(arg, "~") {
		if abs, err := filepath.Abs(arg); err == nil {
			return abs
		}
	}
	return arg
}

func bindWorktreeMerge(set *flag.FlagSet) handler {
	on := hostFlag(set)
	into := set.String("into", "", "the line to merge into; the worktree's base by default")
	mergeFlag := set.Bool("merge", false, "merge with a merge commit, or a fast-forward")
	rebase := set.Bool("rebase", false, "rebase onto the target, then fast-forward it")
	squash := set.Bool("squash", false, "squash into one commit; needs --message")
	message := set.String("message", "", "the squash commit's message")
	keep := set.Bool("keep", false, "keep the worktree and its line")
	noChecks := set.Bool("no-checks", false, "skip the repo's merge checks")
	asJSON := set.Bool("json", false, "print what happened as JSON")
	return func(env Env, args []string) int {
		positional, err := parse(set, args)
		strategies := 0
		for _, chosen := range []bool{*mergeFlag, *rebase, *squash} {
			if chosen {
				strategies++
			}
		}
		if err != nil || len(positional) > 1 || strategies > 1 {
			_, _ = fmt.Fprintln(env.Stderr, "usage: muxsy worktree merge [WORKTREE] [--host HOST] [--into LINE] [--merge | --rebase | --squash --message TEXT] [--keep] [--no-checks] [--json]")
			return 2
		}
		params := api.WorktreeMergeParams{Host: *on, Into: *into, Message: *message, Keep: *keep, NoChecks: *noChecks}
		switch {
		case *mergeFlag:
			params.Strategy = "merge"
		case *rebase:
			params.Strategy = "rebase"
		case *squash:
			params.Strategy = "squash"
		}
		if *squash && *message == "" {
			return fail(env, errors.New("--squash needs --message"))
		}
		if len(positional) == 1 {
			params.Worktree = reference(*on, positional[0])
		} else if params.Worktree, err = directory(*on, ""); err != nil {
			return fail(env, err)
		}
		merged, err := call(env, api.WorktreeTimeout, func(ctx context.Context, client *apiclient.Client) (api.WorktreeMerged, error) {
			return client.WorktreeMerge(ctx, params)
		})
		if merged.Removed != nil {
			warn(env, merged.Removed.Warnings)
		}
		warn(env, merged.Warnings)
		if err != nil {
			return fail(env, err)
		}
		if *asJSON {
			printJSON(env, merged)
			return 0
		}
		line := fmt.Sprintf("merged into %s at %s", merged.Into, shortCommit(merged.Commit))
		if merged.Removed != nil && merged.Removed.Path != "" {
			line += "; removed " + merged.Removed.Path
		}
		_, _ = fmt.Fprintln(env.Stdout, line)
		return 0
	}
}

func shortCommit(commit string) string {
	if len(commit) > 12 {
		return commit[:12]
	}
	return commit
}

func bindWorktreeAdopt(set *flag.FlagSet) handler {
	on := hostFlag(set)
	all := set.Bool("all", false, "adopt every worktree of the repo muxsy does not know")
	asJSON := set.Bool("json", false, "print the adopted worktrees as JSON")
	return func(env Env, args []string) int {
		positional, err := parse(set, args)
		if err != nil || len(positional) > 1 {
			_, _ = fmt.Fprintln(env.Stderr, "usage: muxsy worktree adopt [DIR] [--host HOST] [--all] [--json]")
			return 2
		}
		dir, err := oneDirectory(*on, positional)
		if err != nil {
			return fail(env, err)
		}
		adopted, err := call(env, api.WorktreeTimeout, func(ctx context.Context, client *apiclient.Client) (api.Worktrees, error) {
			return client.WorktreeAdopt(ctx, api.WorktreeAdoptParams{Host: *on, Dir: dir, All: *all})
		})
		if err != nil {
			return fail(env, err)
		}
		if *asJSON {
			printJSON(env, adopted.Worktrees)
			return 0
		}
		for _, worktree := range adopted.Worktrees {
			_, _ = fmt.Fprintf(env.Stdout, "adopted %s/%s at %s\n", worktree.Repo, worktree.Name, worktree.Path)
		}
		return 0
	}
}

func bindWorktreePrune(set *flag.FlagSet) handler {
	on := hostFlag(set)
	gone := set.Bool("gone", false, "remove the worktrees whose line's upstream was deleted")
	asJSON := set.Bool("json", false, "print what happened as JSON")
	return func(env Env, args []string) int {
		positional, err := parse(set, args)
		if err != nil || len(positional) > 1 || !*gone {
			_, _ = fmt.Fprintln(env.Stderr, "usage: muxsy worktree prune --gone [DIR] [--host HOST] [--json]")
			return 2
		}
		dir, err := oneDirectory(*on, positional)
		if err != nil {
			return fail(env, err)
		}
		pruned, err := call(env, api.WorktreeTimeout, func(ctx context.Context, client *apiclient.Client) (api.WorktreePruned, error) {
			return client.WorktreePrune(ctx, api.WorktreePruneParams{Host: *on, Dir: dir})
		})
		if err != nil {
			return fail(env, err)
		}
		if *asJSON {
			printJSON(env, pruned)
			return 0
		}
		for _, path := range pruned.Removed {
			_, _ = fmt.Fprintln(env.Stdout, "removed "+path)
		}
		for _, path := range pruned.Kept {
			_, _ = fmt.Fprintln(env.Stdout, "kept "+present.Printable(path))
		}
		return 0
	}
}

// Diff is a line diff of before and after, "-" for a removed line and "+"
// for an added one, for a file small enough to compare whole.
func Diff(before, after string) string {
	a, b := strings.Split(before, "\n"), strings.Split(after, "\n")
	// common[i][j] is the longest common run of lines of a[i:] and b[j:].
	common := make([][]int, len(a)+1)
	for i := range common {
		common[i] = make([]int, len(b)+1)
	}
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if a[i] == b[j] {
				common[i][j] = common[i+1][j+1] + 1
			} else {
				common[i][j] = max(common[i+1][j], common[i][j+1])
			}
		}
	}
	var out strings.Builder
	i, j := 0, 0
	for i < len(a) || j < len(b) {
		switch {
		case i < len(a) && j < len(b) && a[i] == b[j]:
			out.WriteString("  " + a[i] + "\n")
			i, j = i+1, j+1
		case j < len(b) && (i == len(a) || common[i][j+1] >= common[i+1][j]):
			out.WriteString("+ " + b[j] + "\n")
			j++
		default:
			out.WriteString("- " + a[i] + "\n")
			i++
		}
	}
	return out.String()
}
