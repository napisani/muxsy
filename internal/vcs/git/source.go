package git

import (
	"context"
	"fmt"
	"strings"

	"github.com/napisani/muxsy/internal/vcs"
)

func (g Git) SourceTip(ctx context.Context, root string, source vcs.Source) (vcs.SourceTip, error) {
	if source.PullRequest > 0 {
		// FETCH_HEAD is shared with other commands in this repository.
		ref := fmt.Sprintf("refs/muxsy/pull/%d", source.PullRequest)
		fetch := fmt.Sprintf("+refs/pull/%d/head:%s", source.PullRequest, ref)
		if _, err := g.quiet(ctx, root, "fetch", "--no-tags", "--no-write-fetch-head", "--refmap=", "origin", fetch); err != nil {
			return vcs.SourceTip{}, fmt.Errorf("fetch pull request %d: %w", source.PullRequest, err)
		}
		commit, err := g.sourceCommit(ctx, root, ref)
		return vcs.SourceTip{Commit: commit}, err
	}

	name := source.Branch
	if ref, explicit := strings.CutPrefix(name, "refs/remotes/"); explicit {
		remote, branch, ok := strings.Cut(ref, "/")
		if !ok {
			return vcs.SourceTip{}, fmt.Errorf("%q does not name a remote branch", name)
		}
		return g.remoteSource(ctx, root, remote, branch)
	}
	if branch, explicit := strings.CutPrefix(name, "origin/"); explicit {
		return g.remoteSource(ctx, root, "origin", branch)
	}
	line := strings.TrimPrefix(name, "refs/heads/")
	if commit, err := g.sourceCommit(ctx, root, "refs/heads/"+line); err == nil {
		return vcs.SourceTip{LocalLine: line, Commit: commit}, nil
	}
	if name != line {
		return vcs.SourceTip{}, fmt.Errorf("no local branch %q", line)
	}
	return g.remoteSource(ctx, root, "origin", name)
}

func (g Git) remoteSource(ctx context.Context, root, remote, branch string) (vcs.SourceTip, error) {
	from, to := "refs/heads/"+branch, "refs/remotes/"+remote+"/"+branch
	if _, err := g.git(ctx, root, "check-ref-format", from); err != nil {
		return vcs.SourceTip{}, fmt.Errorf("%q is not a branch name", branch)
	}
	if _, err := g.git(ctx, root, "remote", "get-url", "--", remote); err != nil {
		return vcs.SourceTip{}, fmt.Errorf("find remote %q: %w", remote, err)
	}
	if _, err := g.quiet(ctx, root, "fetch", "--no-tags", "--no-write-fetch-head", "--refmap=", "--", remote, "+"+from+":"+to); err != nil {
		return vcs.SourceTip{}, fmt.Errorf("fetch %s from %s: %w", branch, remote, err)
	}
	commit, err := g.sourceCommit(ctx, root, to)
	return vcs.SourceTip{Commit: commit, RemoteRef: to}, err
}

func (g Git) sourceCommit(ctx context.Context, root, ref string) (string, error) {
	if _, err := g.git(ctx, root, "check-ref-format", ref); err != nil {
		return "", err
	}
	return g.git(ctx, root, "rev-parse", "--verify", "--end-of-options", ref+"^{commit}")
}
