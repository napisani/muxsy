// Package git is muxsy's only source-control implementation and the only
// code in muxsy that runs git. It runs none of a repository's hooks: they are
// code the repository supplies.
package git

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/napisani/muxsy/internal/command"
	"github.com/napisani/muxsy/internal/vcs"
)

// Git runs git through a Runner, so reading state works on any host. Adding
// and removing working copies touch the local filesystem, so they work only
// where the Runner is local.
type Git struct {
	run command.Runner
}

func New(run command.Runner) Git { return Git{run: run} }

func (Git) Kind() vcs.Kind { return vcs.Git }

// noHooks keeps a repository's own hooks, such as post-checkout or
// pre-commit, from running.
var noHooks = []string{"-c", "core.hooksPath=" + os.DevNull}

func (g Git) git(ctx context.Context, dir string, args ...string) (string, error) {
	output, err := g.run.Run(ctx, "git", append([]string{"-C", dir}, args...)...)
	return strings.TrimSpace(string(output)), err
}

func (g Git) quiet(ctx context.Context, dir string, args ...string) (string, error) {
	return g.git(ctx, dir, append(slices.Clone(noHooks), args...)...)
}

func (g Git) Find(ctx context.Context, dir string) (vcs.Checkout, error) {
	output, err := g.git(ctx, dir, "rev-parse", "--path-format=absolute", "--git-common-dir", "--show-toplevel")
	if err != nil {
		if errors.Is(err, command.ErrUnreachable) {
			return vcs.Checkout{}, err
		}
		return vcs.Checkout{}, fmt.Errorf("%s %w", dir, vcs.ErrNotARepo)
	}
	common, top, _ := strings.Cut(output, "\n")
	if filepath.Base(common) != ".git" {
		return vcs.Checkout{}, fmt.Errorf("%s is in a bare repository, which has no main checkout", dir)
	}
	checkout := vcs.Checkout{Root: filepath.Dir(common)}
	if top = strings.TrimSpace(top); top != "" && !samePath(top, checkout.Root) {
		checkout.Worktree = top
	}
	return checkout, nil
}

func (g Git) Identity(ctx context.Context, root string) (vcs.Identity, error) {
	var identity vcs.Identity
	identity.RemoteURL, _ = g.git(ctx, root, "remote", "get-url", "origin")
	identity.DefaultLine = g.defaultLine(ctx, root)
	return identity, nil
}

func (g Git) defaultLine(ctx context.Context, root string) string {
	if head, err := g.git(ctx, root, "symbolic-ref", "--quiet", "--short", "refs/remotes/origin/HEAD"); err == nil {
		return strings.TrimPrefix(head, "origin/")
	}
	for _, line := range []string{"main", "master"} {
		if g.HasLine(ctx, root, line) {
			return line
		}
	}
	return ""
}

func (g Git) State(ctx context.Context, dir string) (vcs.State, bool, error) {
	remoteURL, err := g.git(ctx, dir, "remote", "get-url", "origin")
	if err != nil {
		return vcs.State{}, false, unreachableOnly(err)
	}
	line, err := g.git(ctx, dir, "branch", "--show-current")
	if err != nil {
		return vcs.State{}, false, unreachableOnly(err)
	}
	state := vcs.State{RemoteURL: remoteURL, Line: line}
	if line == "" {
		return state, true, nil
	}
	state.DefaultLine = g.defaultLine(ctx, dir)
	state.UpstreamRemote, state.UpstreamRef, err = g.upstream(ctx, dir, line)
	return state, true, err
}

func (g Git) upstream(ctx context.Context, dir, line string) (string, string, error) {
	ref, err := g.git(ctx, dir, "config", "--get-all", "branch."+line+".merge")
	if err != nil {
		if code, ok := command.ExitCode(err); ok && code == 1 {
			return "", "", nil
		}
		return "", "", err
	}
	if strings.Contains(ref, "\n") {
		return "", "", errors.New("multiple upstream references")
	}
	remote, err := g.git(ctx, dir, "config", "--get", "branch."+line+".remote")
	if err != nil {
		return "", "", err
	}
	if remote == "." {
		return "", ref, nil
	}
	remoteURL, err := g.git(ctx, dir, "remote", "get-url", remote)
	if err != nil {
		if strings.Contains(remote, ":") {
			return remote, ref, nil
		}
		return "", "", err
	}
	return remoteURL, ref, nil
}

func unreachableOnly(err error) error {
	if errors.Is(err, command.ErrUnreachable) {
		return err
	}
	return nil
}

func (g Git) Line(ctx context.Context, dir string) (string, error) {
	return g.git(ctx, dir, "branch", "--show-current")
}

func (g Git) HasLine(ctx context.Context, root, line string) bool {
	_, err := g.git(ctx, root, "rev-parse", "--verify", "--quiet", "refs/heads/"+line)
	return err == nil
}

func (g Git) Resolve(ctx context.Context, root string, start vcs.Start) (vcs.Resolved, error) {
	switch start.Kind {
	case vcs.StartNew:
		if err := g.validLine(ctx, root, start.Line); err != nil {
			return vcs.Resolved{}, err
		}
		if g.HasLine(ctx, root, start.Line) {
			if start.NewOnly {
				return vcs.Resolved{}, fmt.Errorf("%s: %w", start.Line, vcs.ErrLineExists)
			}
			return vcs.Resolved{Line: start.Line, Base: start.From}, nil
		}
		from := start.From
		if from == "" {
			from = "HEAD"
		}
		if _, err := g.git(ctx, root, "rev-parse", "--verify", "--quiet", from+"^{commit}"); err != nil {
			return vcs.Resolved{}, fmt.Errorf("the base %q is no revision of the repository", start.From)
		}
		return vcs.Resolved{Line: start.Line, Create: true, NoTrack: start.NewOnly, From: from, Base: cmp.Or(start.Base, start.From)}, nil
	case vcs.StartExisting:
		if !g.HasLine(ctx, root, start.Line) {
			return vcs.Resolved{}, fmt.Errorf("the line %q does not exist", start.Line)
		}
		return vcs.Resolved{Line: start.Line}, nil
	case vcs.StartRemote:
		if err := g.validLine(ctx, root, start.Line); err != nil {
			return vcs.Resolved{}, err
		}
		tracking := start.Remote + "/" + start.Line
		if _, err := g.git(ctx, root, "fetch", start.Remote, "+refs/heads/"+start.Line+":refs/remotes/"+tracking); err != nil {
			return vcs.Resolved{}, fmt.Errorf("fetch %s from %s: %w", start.Line, start.Remote, err)
		}
		if g.HasLine(ctx, root, start.Line) {
			return vcs.Resolved{Line: start.Line}, nil
		}
		if _, err := g.git(ctx, root, "branch", "--track", start.Line, tracking); err != nil {
			return vcs.Resolved{}, err
		}
		return vcs.Resolved{Line: start.Line, Made: true}, nil
	case vcs.StartPullRequest:
		return g.resolvePullRequest(ctx, root, start)
	}
	return vcs.Resolved{}, fmt.Errorf("unknown start %q", start.Kind)
}

func (g Git) validLine(ctx context.Context, root, line string) error {
	if _, err := g.git(ctx, root, "check-ref-format", "--branch", line); err != nil {
		return fmt.Errorf("%q is not a valid line name", line)
	}
	return nil
}

// resolvePullRequest fetches a pull request's head into a local line that
// tracks the head repository's line, so a push goes to the pull request.
// A fork's line is named after its owner, as two forks may share a name.
func (g Git) resolvePullRequest(ctx context.Context, root string, start vcs.Start) (vcs.Resolved, error) {
	pr := start.PullRequest
	if pr == nil {
		return vcs.Resolved{}, errors.New("a pull request start needs the pull request")
	}
	line := start.Line
	if line == "" {
		line = pr.HeadLine
		if pr.Fork {
			line = pr.HeadOwner + "-" + pr.HeadLine
		}
	}
	if err := g.validLine(ctx, root, line); err != nil {
		return vcs.Resolved{}, err
	}
	resolved := vcs.Resolved{Line: line, Base: pr.BaseLine}
	// The base is what the pull request merges into: fetched so merges and
	// diffs compare against its current tip; a failure leaves the last one.
	if pr.BaseLine != "" {
		_, _ = g.git(ctx, root, "fetch", "origin", "+refs/heads/"+pr.BaseLine+":refs/remotes/origin/"+pr.BaseLine)
	}
	if g.HasLine(ctx, root, line) {
		return resolved, nil
	}
	remote := "origin"
	if pr.Fork {
		var err error
		if remote, err = g.remoteFor(ctx, root, pr.HeadOwner, pr.HeadRemoteURL); err != nil {
			return vcs.Resolved{}, err
		}
	}
	tracking := remote + "/" + pr.HeadLine
	if _, err := g.git(ctx, root, "fetch", remote, "+refs/heads/"+pr.HeadLine+":refs/remotes/"+tracking); err != nil {
		// The head line may be deleted while the pull request's ref remains.
		if _, prErr := g.git(ctx, root, "fetch", "origin", fmt.Sprintf("refs/pull/%d/head", pr.Number)); prErr != nil {
			return vcs.Resolved{}, fmt.Errorf("fetch pull request %d: %w", pr.Number, err)
		}
		if _, err := g.git(ctx, root, "branch", line, "FETCH_HEAD"); err != nil {
			return vcs.Resolved{}, err
		}
		resolved.Made = true
		return resolved, nil
	}
	if _, err := g.git(ctx, root, "branch", "--track", line, tracking); err != nil {
		return vcs.Resolved{}, err
	}
	resolved.Made = true
	return resolved, nil
}

// remoteFor is the remote with url, or a new one named name.
func (g Git) remoteFor(ctx context.Context, root, name, url string) (string, error) {
	remotes, err := g.git(ctx, root, "remote")
	if err != nil {
		return "", err
	}
	for _, remote := range strings.Fields(remotes) {
		if existing, err := g.git(ctx, root, "remote", "get-url", remote); err == nil && existing == url {
			return remote, nil
		}
	}
	if _, err := g.git(ctx, root, "remote", "add", name, url); err != nil {
		return "", fmt.Errorf("add the remote %s: %w", name, err)
	}
	return name, nil
}

func (g Git) Add(ctx context.Context, root, path string, resolved vcs.Resolved) error {
	args := []string{"worktree", "add"}
	if resolved.Create {
		if resolved.NoTrack {
			args = append(args, "--no-track")
		}
		args = append(args, "-b", resolved.Line, path, resolved.From)
	} else {
		args = append(args, path, resolved.Line)
	}
	_, err := g.quiet(ctx, root, args...)
	return err
}

func (g Git) List(ctx context.Context, root string) ([]vcs.OnDisk, error) {
	output, err := g.git(ctx, root, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, err
	}
	var listed []vcs.OnDisk
	for _, block := range strings.Split(output, "\n\n") {
		var entry vcs.OnDisk
		bare := false
		for _, field := range strings.Split(block, "\n") {
			switch {
			case strings.HasPrefix(field, "worktree "):
				entry.Path = strings.TrimPrefix(field, "worktree ")
			case strings.HasPrefix(field, "branch refs/heads/"):
				entry.Line = strings.TrimPrefix(field, "branch refs/heads/")
			case field == "bare":
				bare = true
			}
		}
		if entry.Path == "" || bare {
			continue
		}
		entry.Main = len(listed) == 0
		listed = append(listed, entry)
	}
	return listed, nil
}

func (g Git) Ignored(ctx context.Context, root string, names []string) ([]string, error) {
	if len(names) == 0 {
		return nil, nil
	}
	input := []byte(strings.Join(names, "\x00") + "\x00")
	output, err := command.RunInput(ctx, g.run, input, "git", "-C", root, "check-ignore", "-z", "--stdin")
	if err != nil {
		// Exit status 1 is check-ignore's "none of them".
		if code, ok := command.ExitCode(err); ok && code == 1 {
			return nil, nil
		}
		return nil, err
	}
	var ignored []string
	for _, name := range bytes.Split(output, []byte{0}) {
		if len(name) > 0 {
			ignored = append(ignored, string(name))
		}
	}
	return ignored, nil
}

func (g Git) Changes(ctx context.Context, path string) (vcs.Changes, error) {
	// A display preference must not hide files from the removal check.
	status, err := g.git(ctx, path, "status", "--porcelain", "--untracked-files=normal")
	if err != nil {
		return vcs.Changes{}, err
	}
	var changes vcs.Changes
	for _, entry := range strings.Split(status, "\n") {
		switch {
		case entry == "":
		case strings.HasPrefix(entry, "??"):
			changes.Untracked = true
		default:
			changes.Uncommitted = true
		}
	}
	if ahead, err := g.git(ctx, path, "rev-list", "--count", "@{upstream}..HEAD"); err == nil {
		changes.Unpushed, _ = strconv.Atoi(ahead)
	}
	return changes, nil
}

// Remove moves the working copy aside, so its path is free at once, checks
// the moved copy, prunes git's record of it, and deletes it in the
// background: a large tree, such as one with node_modules, takes long to
// delete. The checks run after the move: an edit or a session by the old
// path lands either before them, and is seen, or nowhere.
func (g Git) Remove(ctx context.Context, root, path string, force bool, stillFree func(moved string) error) error {
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		_, err := g.git(ctx, root, "worktree", "prune")
		return err
	}
	// A locked worktree is not pruned.
	_, _ = g.git(ctx, root, "worktree", "unlock", path)
	trash, err := trashName(path)
	if err != nil {
		return err
	}
	if err := os.Rename(path, trash); err != nil {
		return fmt.Errorf("move the worktree aside: %w", err)
	}
	// Put it back, so the worktree is as it was and a retry finds it.
	putBack := func(cause error) error {
		if err := os.Rename(trash, path); err != nil {
			return fmt.Errorf("%w; and it stays at %s: %v", cause, trash, err)
		}
		return cause
	}
	if !force {
		changes, err := g.Changes(ctx, trash)
		if err != nil {
			return putBack(err)
		}
		if !changes.Clean() {
			return putBack(errors.New("it has changes"))
		}
	}
	if stillFree != nil {
		if err := stillFree(trash); err != nil {
			return putBack(err)
		}
	}
	if _, err := g.git(ctx, root, "worktree", "prune"); err != nil {
		return putBack(err)
	}
	go func() { _ = os.RemoveAll(trash) }()
	return nil
}

func trashName(path string) (string, error) {
	random := make([]byte, 4)
	if _, err := rand.Read(random); err != nil {
		return "", err
	}
	return path + ".muxsy-trash-" + hex.EncodeToString(random), nil
}

func (g Git) DeleteLine(ctx context.Context, root, line string, onlyIfMerged bool) (vcs.DeleteOutcome, error) {
	if !g.HasLine(ctx, root, line) {
		return vcs.Absent, nil
	}
	flag := "-D"
	if onlyIfMerged {
		flag = "-d"
	}
	if _, err := g.git(ctx, root, "branch", flag, line); err != nil {
		var exit *command.ExitError
		if onlyIfMerged && errors.As(err, &exit) && strings.Contains(exit.Stderr, "not fully merged") {
			return vcs.Unmerged, nil
		}
		return "", err
	}
	return vcs.Deleted, nil
}

func (g Git) Gone(ctx context.Context, root string) ([]string, error) {
	if _, err := g.git(ctx, root, "fetch", "--all", "--prune"); err != nil {
		return nil, err
	}
	output, err := g.git(ctx, root, "for-each-ref", "--format=%(refname:short)\t%(upstream:track)", "refs/heads")
	if err != nil {
		return nil, err
	}
	var gone []string
	for _, row := range strings.Split(output, "\n") {
		line, track, _ := strings.Cut(row, "\t")
		if track == "[gone]" {
			gone = append(gone, line)
		}
	}
	return gone, nil
}

func (g Git) Rebase(ctx context.Context, path, onto string) error {
	if _, err := g.quiet(ctx, path, "rebase", onto); err != nil {
		if files := g.conflicts(ctx, path); len(files) > 0 {
			return &vcs.ConflictError{Op: "rebase", Files: files}
		}
		return err
	}
	return nil
}

func (g Git) Merge(ctx context.Context, target, line string, squash bool, message string) (string, error) {
	if squash {
		if _, err := g.quiet(ctx, target, "merge", "--squash", line); err != nil {
			files := g.conflicts(ctx, target)
			// The target was clean, so resetting it loses only the attempt.
			_, _ = g.git(ctx, target, "reset", "--hard")
			if len(files) > 0 {
				return "", &vcs.ConflictError{Op: "squash merge", Files: files}
			}
			return "", err
		}
		if _, err := g.quiet(ctx, target, "commit", "-m", message); err != nil {
			_, _ = g.git(ctx, target, "reset", "--hard")
			return "", err
		}
	} else if _, err := g.quiet(ctx, target, "merge", "--no-edit", line); err != nil {
		files := g.conflicts(ctx, target)
		_, _ = g.git(ctx, target, "merge", "--abort")
		if len(files) > 0 {
			return "", &vcs.ConflictError{Op: "merge", Files: files}
		}
		return "", err
	}
	return g.git(ctx, target, "rev-parse", "HEAD")
}

func (g Git) conflicts(ctx context.Context, path string) []string {
	output, err := g.git(ctx, path, "diff", "--name-only", "--diff-filter=U")
	if err != nil || output == "" {
		return nil
	}
	return strings.Split(output, "\n")
}

// samePath compares two paths after resolving symlinks, as git reports real
// paths while a caller may hold a symlinked one, such as macOS's /tmp.
func samePath(a, b string) bool {
	return resolvedPath(a) == resolvedPath(b)
}

func resolvedPath(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	return filepath.Clean(path)
}
