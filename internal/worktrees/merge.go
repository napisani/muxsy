package worktrees

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/napisani/muxsy/internal/command"
	"github.com/napisani/muxsy/internal/repoconfig"
	"github.com/napisani/muxsy/internal/store"
	"github.com/napisani/muxsy/internal/vcs"
)

// ErrMergeTargetNeeded means a remote source does not supply a local merge target.
var ErrMergeTargetNeeded = errors.New("name a local branch with --into")

// MergeRequest merges a worktree's line. Empty fields take the repo's merge
// settings.
type MergeRequest struct {
	Ref      string
	Into     string
	Strategy repoconfig.Strategy
	// Message is the squash commit's, which a squash requires.
	Message  string
	Keep     bool
	NoChecks bool
}

// Merged is what a merge did.
type Merged struct {
	Path     string
	Into     string
	Commit   string
	Removed  *RemoveResult
	Warnings []string
}

// Merge merges the worktree's line into its target line, then removes the
// worktree when the repo says so. It never switches a checkout's line and
// never commits the worktree's changes: one with changes is refused.
func (m *Manager) Merge(ctx context.Context, request MergeRequest) (Merged, error) {
	if err := m.requireMutations(); err != nil {
		return Merged{}, err
	}
	if request.Strategy == repoconfig.Squash && request.Message == "" {
		return Merged{}, ErrNeedsMessage
	}
	entry, err := m.Find(ctx, request.Ref)
	if err != nil {
		return Merged{}, err
	}
	if entry.Line == "" {
		return Merged{}, ErrNoLine
	}
	if strings.HasPrefix(entry.Base, "refs/remotes/") && (request.Into == "" || request.Into == "base") {
		return Merged{}, fmt.Errorf("%s started from %s: %w", entry.Name, entry.Base, ErrMergeTargetNeeded)
	}
	// A worktree being set up has agents waiting for it, and one whose setup
	// failed is not ready to merge from.
	if entry.State != store.Ready && entry.State != store.Kept {
		return Merged{}, fmt.Errorf("%s is %s; merge it once it is ready", entry.Path, entry.State)
	}
	repo, err := m.Repo(ctx, entry.RepoRoot)
	if err != nil {
		return Merged{}, err
	}
	cfg, err := repo.config()
	if err != nil {
		return Merged{}, err
	}
	strategy := request.Strategy
	if strategy == "" {
		strategy = cfg.Merge.Strategy
	}
	if strategy == repoconfig.Squash && request.Message == "" {
		return Merged{}, ErrNeedsMessage
	}
	if strategy != repoconfig.Squash && request.Message != "" {
		return Merged{}, errors.New("a message is only for a squash")
	}
	into := request.Into
	if into == "" {
		into = cfg.Merge.Into
	}
	if into == "base" {
		into = entry.Base
		if into == "" {
			into = repo.Identity.DefaultLine
		}
	}
	if into == "" || into == entry.Line {
		return Merged{}, fmt.Errorf("no line to merge %s into; name one with --into", entry.Line)
	}
	merged := Merged{Path: entry.Path, Into: into}
	changes, err := m.deps.VCS.Changes(ctx, entry.Path)
	if err != nil {
		return merged, err
	}
	if !changes.Clean() {
		return merged, fmt.Errorf("%s has changes; commit or stash them first", entry.Path)
	}

	unlock := m.lock(entry.RepoRoot)
	commit, err := m.merge(ctx, entry, cfg, into, strategy, request)
	unlock()
	if err != nil {
		return merged, err
	}
	merged.Commit = commit
	m.deps.Logger.Info("worktree.merged", "path", entry.Path, "into", into, "strategy", string(strategy), "commit", commit)
	if request.Keep || !cfg.Merge.RemoveAfter.Or(true) {
		return merged, nil
	}
	// A squash leaves the line's own commits unmerged, though its work is
	// in the target now.
	policy := repoconfig.DeleteMerged
	if strategy == repoconfig.Squash {
		policy = repoconfig.Delete
	}
	removed, err := m.Remove(ctx, RemoveRequest{Ref: entry.Path, Line: policy})
	merged.Removed = &removed
	if err != nil {
		merged.Warnings = append(merged.Warnings, fmt.Sprintf("merged, but the worktree stays: %v", err))
	}
	return merged, nil
}

func (m *Manager) merge(ctx context.Context, entry Entry, cfg *repoconfig.Config, into string, strategy repoconfig.Strategy, request MergeRequest) (string, error) {
	if err := m.setState(ctx, entry.Path, store.Merging, ""); err != nil {
		return "", err
	}
	defer func() { m.restoreState(ctx, entry.Path, entry.State, entry.Reason) }()
	if !request.NoChecks {
		for _, line := range cfg.Merge.Commands {
			output, err := m.shell(ctx, entry.Path, line, env(entry.Path, entry.Worktree))
			if err != nil {
				code, _ := command.ExitCode(err)
				return "", &ChecksFailedError{Command: line, Code: code, Output: lastLines(output)}
			}
		}
	}
	line, err := m.deps.VCS.Line(ctx, entry.Path)
	if err != nil {
		return "", err
	}
	if line != entry.Line {
		return "", fmt.Errorf("cannot merge %s: %s is no longer on that line", entry.Line, entry.Path)
	}
	if strategy == repoconfig.Rebase {
		if err := m.deps.VCS.Rebase(ctx, entry.Path, into); err != nil {
			var conflict *vcs.ConflictError
			if errors.As(err, &conflict) {
				return "", &ConflictError{Strategy: strategy, Files: conflict.Files, ResolveIn: entry.Path}
			}
			return "", err
		}
	}
	target, cleanup, err := m.target(ctx, entry.RepoRoot, into)
	if err != nil {
		return "", err
	}
	defer cleanup()
	changes, err := m.deps.VCS.Changes(ctx, target)
	if err != nil {
		return "", err
	}
	if changes.Uncommitted {
		return "", fmt.Errorf("%s, where %s is checked out, has uncommitted changes", target, into)
	}
	commit, err := m.deps.VCS.Merge(ctx, target, entry.Line, strategy == repoconfig.Squash, request.Message)
	var conflict *vcs.ConflictError
	if errors.As(err, &conflict) {
		return "", &ConflictError{Strategy: strategy, Files: conflict.Files}
	}
	return commit, err
}

// target is where line is checked out, or a temporary worktree of it that
// cleanup removes.
func (m *Manager) target(ctx context.Context, root, line string) (string, func(), error) {
	onDisk, err := m.deps.VCS.List(ctx, root)
	if err != nil {
		return "", nil, err
	}
	for _, entry := range onDisk {
		if entry.Line == line {
			return entry.Path, func() {}, nil
		}
	}
	parent, err := os.MkdirTemp("", "muxsy-merge-")
	if err != nil {
		return "", nil, err
	}
	path := filepath.Join(parent, "target")
	if err := m.deps.VCS.Add(ctx, root, path, vcs.Resolved{Line: line}); err != nil {
		_ = os.RemoveAll(parent)
		return "", nil, fmt.Errorf("check out %s to merge into: %w", line, err)
	}
	return path, func() {
		if err := m.deps.VCS.Remove(context.WithoutCancel(ctx), root, path, true, nil); err != nil {
			m.deps.Logger.Warn("worktree.merge", "temporary", path, "err", err.Error())
		}
		_ = os.RemoveAll(parent)
	}, nil
}
