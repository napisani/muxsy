package worktrees

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/gitidentity"
	"github.com/napisani/muxsy/internal/hook"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/repoconfig"
	"github.com/napisani/muxsy/internal/store"
	"github.com/napisani/muxsy/internal/vcs"
)

// ErrRelativePath is a worktree.creating hook supplying a relative path,
// after the path.
var ErrRelativePath = errors.New("which is not an absolute path")

// CreateRequest asks for a worktree, and a session in it.
type CreateRequest struct {
	// Dir is any directory of the repo.
	Dir string
	// Name is the worktree's; empty takes it from the line.
	Name  string
	Start vcs.Start
	// Derive names the source of a strictly new Start.Line.
	Derive *api.CheckoutSource
	// SessionName lets a source checkout and its new session have different names.
	SessionName string
	forkPR      int
	// PullRequest, when set, checks out that pull request; Start.Line may
	// name its local line.
	PullRequest  int
	Profile      string
	OpenIfExists bool
	// Agent, when set, starts in the layout's agent pane.
	Agent     *AgentRequest
	SkipFiles bool
	SkipSetup bool
}

// AgentRequest is what an agent starts as, wherever its pane goes: its kind
// and tuning, its first prompt, and the conversation it forks, if any.
type AgentRequest struct {
	Kind agents.Kind
	// Tuning is the model and effort it starts on; an empty field is
	// init.lua's for the kind, else the agent's own.
	Tuning agents.Tuning
	// Prompt, when set, is the agent's first message, and Cause the
	// automation it comes from, if any.
	Prompt string
	Cause  string
	// Fork starts the agent on a copy of this conversation, leaving it as it
	// was, when set.
	Fork *agents.Conversation
	// Initiator is who asked for the agent, and Labels its labels, which
	// its identity keeps across runs.
	Initiator agents.Initiator
	Labels    agents.Labels
}

// Created is what Create made or found.
type Created struct {
	Entry
	Session     mux.SessionID
	SessionName string
	// Agent and AgentPane are the requested agent's; Send is its prompt's.
	Agent     string
	AgentPane mux.PaneID
	Send      string
	Reused    bool
	Warnings  []string
}

// Create makes the worktree request asks for and opens a session in it.
func (m *Manager) Create(ctx context.Context, request CreateRequest) (Created, error) {
	if err := m.requireMutations(); err != nil {
		return Created{}, err
	}
	if err := m.requireAgentLaunch(request.Agent); err != nil {
		return Created{}, err
	}
	repo, err := m.Repo(ctx, request.Dir)
	if err != nil {
		return Created{}, err
	}
	cfg, err := repo.config()
	if err != nil {
		return Created{}, err
	}
	unlock := m.lock(repo.Root)
	defer unlock()
	return m.create(ctx, repo, cfg, request)
}

// create runs with the repo locked, including when a session needs a checkout.
func (m *Manager) create(ctx context.Context, repo Repo, cfg *repoconfig.Config, request CreateRequest) (Created, error) {
	profile, err := cfg.Profile(request.Profile)
	if err != nil {
		return Created{}, err
	}
	start := request.Start
	if request.Derive != nil {
		from, err := m.source(ctx, repo, *request.Derive)
		if err != nil {
			return Created{}, err
		}
		start = from.derive(start.Line)
		request.forkPR = from.forkPR()
	}
	if request.PullRequest > 0 {
		pr, err := m.deps.Forge.PullRequestCheckout(repo.Identity.RemoteURL, gitidentity.RepositoryPath(repo.Identity.RemoteURL), request.PullRequest)
		if err != nil {
			return Created{}, fmt.Errorf("pull request %d: %w", request.PullRequest, err)
		}
		start = vcs.Start{Kind: vcs.StartPullRequest, Line: start.Line, PullRequest: &pr}
		if pr.Fork {
			request.forkPR = pr.Number
		}
	}
	line := start.Line
	if start.NewOnly && m.deps.VCS.HasLine(ctx, repo.Root, line) {
		return Created{}, fmt.Errorf("%s: %w", line, vcs.ErrLineExists)
	}
	if start.Kind == vcs.StartPullRequest && line == "" {
		line = start.PullRequest.HeadLine
		if start.PullRequest.Fork {
			line = start.PullRequest.HeadOwner + "-" + line
		}
	}
	name := request.Name
	if name == "" {
		name = api.WorktreeName(line)
	}
	if name == "" || api.WorktreeName(name) != name {
		return Created{}, fmt.Errorf("%q is not a worktree name: use letters, digits, '.', '_' and '-'", name)
	}
	if start.Kind == vcs.StartNew && start.From == "" {
		if start.From, err = m.base(ctx, repo, cfg); err != nil {
			return Created{}, err
		}
	}
	path := worktreePath(cfg.Worktree.Dir, repo.Root, name)
	worktree := store.Worktree{
		Repo: repo.Name, RepoRoot: repo.Root, Name: name, Line: line, Profile: request.Profile, ForkPR: request.forkPR,
		Origin: store.Made, State: store.Creating, Instance: m.deps.Backend.Instance(),
	}

	canReopen := func(foundLine string) error {
		if !request.OpenIfExists {
			return &ExistsError{Path: path}
		}
		// Two lines can normalize to the same worktree name.
		if foundLine != "" && line != "" && foundLine != line {
			return &ExistsError{Path: path, Line: foundLine, Wanted: line}
		}
		return nil
	}
	existing, ok, err := m.deps.Worktrees.Get(ctx, path)
	if err != nil {
		return Created{}, err
	}
	if ok {
		if err := canReopen(existing.Line); err != nil {
			return Created{}, err
		}
		if existing.Origin != store.Supplied && line != "" {
			current, err := m.deps.VCS.Line(ctx, path)
			if err != nil {
				return Created{}, err
			}
			if current != line {
				return Created{}, &ExistsError{Path: path, Line: current, Wanted: line}
			}
		}
		return m.reopen(ctx, path, existing, cfg, request)
	}
	onDisk, err := m.deps.VCS.List(ctx, repo.Root)
	if err != nil {
		return Created{}, err
	}
	for _, entry := range onDisk {
		switch {
		case resolved(entry.Path) == resolved(path):
			if err := canReopen(entry.Line); err != nil {
				return Created{}, err
			}
			worktree.Origin, worktree.State, worktree.Line = store.Adopted, store.Ready, entry.Line
			if err := m.record(ctx, path, worktree); err != nil {
				return Created{}, err
			}
			return m.reopen(ctx, path, worktree, cfg, request)
		case line != "" && entry.Line == line:
			return Created{}, fmt.Errorf("the line %s is checked out at %s; open that worktree instead", line, entry.Path)
		}
	}

	answer := CreatingEvent.Fire(m.deps.Hooks, subject(path, worktree))[0]
	warnings := answer.Warnings
	if answer.Veto != "" {
		return Created{Warnings: warnings}, &hook.VetoError{Reason: answer.Veto}
	}
	// A fork's code is not the trusted repo's: its setup scripts, and the
	// files copied in for them, wait until the user has read it.
	if worktree.ForkPR > 0 {
		request.SkipSetup, request.SkipFiles = true, true
	}
	if answer.Supplied != "" {
		if start.NewOnly || request.SessionName != "" {
			return Created{Warnings: warnings}, fmt.Errorf("a worktree.creating hook supplied %q; a source checkout must be made by muxsy", answer.Supplied)
		}
		if !filepath.IsAbs(answer.Supplied) {
			return Created{Warnings: warnings}, fmt.Errorf("a worktree.creating hook supplied %q, %w", answer.Supplied, ErrRelativePath)
		}
		path = answer.Supplied
		worktree.Origin, worktree.State = store.Supplied, store.Ready
		if err := m.record(ctx, path, worktree); err != nil {
			return Created{Warnings: warnings}, err
		}
		created, err := m.open(ctx, path, worktree, cfg, profile, request, "create")
		created.Warnings = append(warnings, created.Warnings...)
		return created, err
	}

	resolvedStart, err := m.deps.VCS.Resolve(ctx, repo.Root, start)
	if err != nil {
		return Created{Warnings: warnings}, err
	}
	worktree.Line, worktree.Base = resolvedStart.Line, resolvedStart.Base
	worktree.CreatedLine = resolvedStart.Create || resolvedStart.Made
	if err := m.record(ctx, path, worktree); err != nil {
		return Created{Warnings: warnings}, err
	}
	m.deps.Logger.Info("worktree.create", "repo", repo.Name, "name", name, "line", worktree.Line, "path", path)
	if err := m.deps.VCS.Add(ctx, repo.Root, path, resolvedStart); err != nil {
		// A concurrent Git command may have made the line between Resolve and Add.
		if start.NewOnly {
			worktree.CreatedLine = false
		}
		return Created{Warnings: warnings}, m.rollback(ctx, path, worktree, false, fmt.Errorf("check out %s: %w", worktree.Line, err))
	}
	if !request.SkipFiles && profile.Files.Or(true) {
		copied, err := m.provision(ctx, repo.Root, path, cfg.Files)
		warnings = append(warnings, copied...)
		if err != nil {
			return Created{Warnings: warnings}, m.rollback(ctx, path, worktree, true, fmt.Errorf("copy files: %w", err))
		}
	}
	warnings = append(warnings, CreatedEvent.Fire(m.deps.Hooks, subject(path, worktree))[0].Warnings...)
	worktree.State = store.Ready
	if len(cfg.Setup.Commands) > 0 && !request.SkipSetup && profile.Setup.Or(true) {
		worktree.State = store.SettingUp
	}
	if err := m.update(ctx, path, func(record *store.Worktree) { record.State = worktree.State }); err != nil {
		return Created{Warnings: warnings}, err
	}
	created, err := m.open(ctx, path, worktree, cfg, profile, request, "create")
	created.Warnings = append(warnings, created.Warnings...)
	// An agent that cannot start stops the creation, which has no session yet.
	var unplanned *planError
	if errors.As(err, &unplanned) {
		return created, m.rollback(ctx, path, worktree, true, unplanned.err)
	}
	return created, err
}

// base is what a new line starts from when the request names nothing.
func (m *Manager) base(ctx context.Context, repo Repo, cfg *repoconfig.Config) (string, error) {
	switch cfg.Worktree.Base {
	case "current":
		// A main checkout on no line leaves the start to the VCS's default.
		line, err := m.deps.VCS.Line(ctx, repo.Root)
		if err != nil {
			return "", nil
		}
		return line, nil
	case "auto":
		if repo.Identity.DefaultLine == "" {
			return "", fmt.Errorf("%s has no default line to start from; set worktree.base in %s", repo.Name, repoconfig.FileName)
		}
		return repo.Identity.DefaultLine, nil
	}
	return cfg.Worktree.Base, nil
}

// worktreePath fills template; a relative result is beside the repo.
func worktreePath(template, root, name string) string {
	path := strings.NewReplacer("{repo}", root, "{repo_name}", filepath.Base(root), "{name}", name).Replace(template)
	if !filepath.IsAbs(path) {
		path = filepath.Join(filepath.Dir(root), path)
	}
	return filepath.Clean(path)
}

// rollback undoes a creation that failed after its record was made: the
// checkout when made, the line muxsy made, and the record.
func (m *Manager) rollback(ctx context.Context, path string, worktree store.Worktree, checkedOut bool, cause error) error {
	// A creation cut short by a stopping daemon is still undone.
	ctx = context.WithoutCancel(ctx)
	var problems []string
	if checkedOut {
		if err := m.deps.VCS.Remove(ctx, worktree.RepoRoot, path, true, nil); err != nil {
			problems = append(problems, fmt.Sprintf("the checkout at %s stays: %v", path, err))
		}
	}
	if worktree.CreatedLine && worktree.Line != "" {
		if _, err := m.deps.VCS.DeleteLine(ctx, worktree.RepoRoot, worktree.Line, false); err != nil {
			problems = append(problems, fmt.Sprintf("the line %s stays: %v", worktree.Line, err))
		}
	}
	if err := m.drop(ctx, path); err != nil {
		problems = append(problems, err.Error())
	}
	m.deps.Logger.Warn("worktree.rollback", "path", path, "err", cause.Error())
	if len(problems) > 0 {
		return fmt.Errorf("%w; rolling back: %s", cause, strings.Join(problems, "; "))
	}
	return cause
}

// provision copies and links the files the repo names from its main
// checkout into the worktree at path. Only paths the repo ignores qualify:
// a checkout already has every tracked one.
func (m *Manager) provision(ctx context.Context, root, path string, files repoconfig.Files) ([]string, error) {
	var warnings []string
	for _, group := range []struct {
		patterns []string
		place    func(source, target string) error
	}{{files.Copy, copyPath}, {files.Symlink, os.Symlink}} {
		for _, pattern := range group.patterns {
			matches, err := filepath.Glob(filepath.Join(root, pattern))
			if err != nil {
				return warnings, fmt.Errorf("%q: %w", pattern, err)
			}
			names := make([]string, 0, len(matches))
			for _, match := range matches {
				if rel, err := filepath.Rel(root, match); err == nil {
					names = append(names, rel)
				}
			}
			ignored, err := m.deps.VCS.Ignored(ctx, root, names)
			if err != nil {
				return warnings, err
			}
			for _, name := range names {
				if !slices.Contains(ignored, name) {
					warnings = append(warnings, fmt.Sprintf("%s is not ignored, so the checkout has it or should not; not copied", name))
					continue
				}
				target := filepath.Join(path, name)
				if exists(target) {
					continue
				}
				if err := noLinkBetween(path, filepath.Dir(target)); err != nil {
					return warnings, err
				}
				if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
					return warnings, err
				}
				if err := group.place(filepath.Join(root, name), target); err != nil {
					return warnings, err
				}
			}
		}
	}
	return warnings, nil
}

// noLinkBetween refuses a directory reached from root through a symlink: the
// checkout, which a pull request controls, could send a copy outside it.
func noLinkBetween(root, dir string) error {
	rel, err := filepath.Rel(root, dir)
	if err != nil {
		return err
	}
	current := root
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		if part == "." {
			continue
		}
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		switch {
		case errors.Is(err, os.ErrNotExist):
			return nil
		case err != nil:
			return err
		case info.Mode()&fs.ModeSymlink != 0:
			return fmt.Errorf("%s is a symlink, so a file copied through it could land outside the worktree", current)
		}
	}
	return nil
}

// copyPath copies a file or a directory tree, keeping modes and links.
func copyPath(source, target string) error {
	return filepath.WalkDir(source, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		destination := filepath.Join(target, rel)
		info, err := entry.Info()
		if err != nil {
			return err
		}
		switch {
		case entry.IsDir():
			return os.MkdirAll(destination, info.Mode().Perm())
		case info.Mode()&fs.ModeSymlink != 0:
			link, err := os.Readlink(path)
			if err != nil {
				return err
			}
			return os.Symlink(link, destination)
		}
		return copyFile(path, destination, info.Mode().Perm())
	})
}

func copyFile(source, target string, mode fs.FileMode) error {
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}
