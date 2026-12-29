package git

import (
	"context"
	"strconv"
	"strings"

	"github.com/napisani/muxsy/internal/command"
	"github.com/napisani/muxsy/internal/vcs"
)

// Standing asks no remote: it compares with the branches last fetched.
func (g Git) Standing(ctx context.Context, dir, base, published string) (vcs.Standing, error) {
	// An agent may be committing here, and must not find the index locked.
	status, err := g.git(ctx, dir, "--no-optional-locks", "status", "--porcelain", "--untracked-files=all")
	if err != nil {
		return vcs.Standing{}, err
	}
	var found vcs.Standing
	if status != "" {
		found.Uncommitted = strings.Count(status, "\n") + 1
	}
	if remotes, err := g.git(ctx, dir, "remote"); err != nil || remotes == "" {
		return found, err
	}
	elsewhere := []string{"--not", "--remotes"}
	if published != "" {
		elsewhere = append(elsewhere, published)
	}
	if found.Ahead, err = g.count(ctx, dir, "HEAD", elsewhere...); err != nil {
		return vcs.Standing{}, err
	}
	if base == "" {
		base = g.defaultLine(ctx, dir)
	}
	if found.Base = base; base != "" {
		found.Behind, err = g.count(ctx, dir, "refs/remotes/origin/"+base, "--not", "HEAD")
	}
	return found, err
}

// count is how many commits from has that the rest of revisions exclude, or
// zero when this repository has no from, as before a first commit.
func (g Git) count(ctx context.Context, dir, from string, excluding ...string) (int, error) {
	if _, err := g.git(ctx, dir, "rev-parse", "--verify", "--quiet", from+"^{commit}"); err != nil {
		if code, ok := command.ExitCode(err); ok && code == 1 {
			return 0, nil
		}
		return 0, err
	}
	output, err := g.git(ctx, dir, append([]string{"rev-list", "--count", "--ignore-missing", from}, excluding...)...)
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(output)
}
