package git

import (
	"context"
	"fmt"
	"strings"

	"github.com/napisani/muxsy/internal/vcs"
)

func (g Git) SourceTip(ctx context.Context, root string, source vcs.Source) (vcs.SourceTip, error) {
	if source.Ref != "" {
		published, ok := strings.CutPrefix(source.Ref, "refs/")
		if !ok {
			return vcs.SourceTip{}, fmt.Errorf("%q is no ref", source.Ref)
		}
		// FETCH_HEAD is shared with other commands in this repository.
		ref := "refs/muxsy/" + published
		if _, err := g.quiet(ctx, root, "fetch", "--no-tags", "--no-write-fetch-head", "--refmap=", "origin", "+"+source.Ref+":"+ref); err != nil {
			return vcs.SourceTip{}, fmt.Errorf("fetch %s: %w", source.Ref, err)
		}
		commit, err := g.sourceCommit(ctx, root, ref)
		return vcs.SourceTip{Commit: commit}, err
	}

	name := source.Line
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
	line, explicit := strings.CutPrefix(name, "refs/heads/")
	if commit, err := g.sourceCommit(ctx, root, "refs/heads/"+line); err == nil {
		return vcs.SourceTip{LocalLine: line, Commit: commit}, nil
	}
	if explicit || source.Local {
		return vcs.SourceTip{}, fmt.Errorf("no local branch %q", line)
	}
	return g.remoteSource(ctx, root, "origin", name)
}

func (Git) Remote(base string) bool { return strings.HasPrefix(base, "refs/remotes/") }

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
	return vcs.SourceTip{Commit: commit, RemoteLine: branch, RemoteRef: to}, err
}

func (g Git) sourceCommit(ctx context.Context, root, ref string) (string, error) {
	if _, err := g.git(ctx, root, "check-ref-format", ref); err != nil {
		return "", err
	}
	return g.git(ctx, root, "rev-parse", "--verify", "--end-of-options", ref+"^{commit}")
}
