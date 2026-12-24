// Package vcs is the seam between muxsy and source control. A Repo is a
// source-controlled codebase; a Worktree is an additional working copy of it
// in its own directory; a Line is the named line of work a Worktree tracks.
// Git (package vcs/git) is the only implementation, and the only code in
// muxsy that runs a source-control program.
package vcs

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// Kind names a source-control system.
type Kind string

const Git Kind = "git"

// ErrNotARepo is a directory in no repository muxsy can work with.
var ErrNotARepo = errors.New("is not in a repository")

// ErrLineExists refuses to derive a new line over an existing one.
var ErrLineExists = errors.New("the branch already exists")

// Checkout is where a directory sits: its repository's main checkout and,
// when the directory is in a linked worktree, that worktree's root.
type Checkout struct {
	Root     string
	Worktree string
}

// Identity is what a repository says about itself.
type Identity struct {
	// RemoteURL is origin's URL, empty without one.
	RemoteURL string
	// DefaultLine is origin's HEAD, else main, else master, read locally.
	DefaultLine string
}

// State is the source-control state of a checkout directory.
type State struct {
	RemoteURL string
	Line      string
	// UpstreamRemote is the upstream remote's URL, or its name when the name
	// is itself a URL; it is empty for an upstream in the same repository.
	UpstreamRemote string
	// UpstreamRef is the line's merge ref, such as refs/pull/12/head, or
	// empty when the line tracks nothing.
	UpstreamRef string
	// DefaultLine is the repository's, as Identity gives it.
	DefaultLine string
}

// Changes is what a worktree holds that its line does not.
type Changes struct {
	Uncommitted bool
	Untracked   bool
	// Unpushed counts commits its upstream lacks; zero without an upstream.
	Unpushed int
}

// Clean reports whether discarding the worktree loses nothing uncommitted.
func (c Changes) Clean() bool { return !c.Uncommitted && !c.Untracked }

// DiffQuery selects an exact path or searches the after side of changed files.
type DiffQuery struct {
	FullContext bool
	Path        string
	Contains    *regexp.Regexp
}

// Baseline identifies an immutable version in a particular checkout.
// Only its source-control backend interprets Version.
type Baseline struct {
	Root    string
	Version string
}

// Range compares the base to either a fixed version or the live checkout.
// A missing version never implicitly selects the checkout.
type Range struct {
	Base  Baseline
	After string
	Live  bool
}

// Diff holds changed files and the count a content search could not inspect.
type Diff struct {
	Files      []FileDiff
	Unsearched int
}

// FileDiff is one changed path, including files without a text patch.
type FileDiff struct {
	PreviousPath string
	Path         string
	Status       string
	Patch        string
	Problem      string
	Deferred     bool
}

// StartKind is what a new Worktree checks out.
type StartKind string

const (
	// StartNew makes Line from From, or checks Line out when it exists.
	StartNew StartKind = "new"
	// StartExisting checks out Line, which must exist.
	StartExisting StartKind = "existing"
	// StartRemote fetches Remote's Line and makes a local Line tracking it.
	StartRemote StartKind = "remote"
	// StartPullRequest checks out a pull request's head.
	StartPullRequest StartKind = "pull_request"
)

// Start is what a new Worktree checks out.
type Start struct {
	Kind   StartKind
	Line   string
	From   string
	Remote string
	// NewOnly refuses an existing Line and starts without upstream tracking.
	NewOnly bool
	// Base, when set, is kept instead of From for merges and diffs.
	Base string
	// PullRequest is the forge's description of the pull request, for
	// StartPullRequest; Line, when set, overrides the local line's name.
	PullRequest *PullRequest
}

// PullRequest is what checking out a pull request needs from its forge.
type PullRequest struct {
	Number int
	// HeadLine is the line in the head repository.
	HeadLine string
	// HeadRemoteURL is the head repository's URL, origin's for a pull
	// request from the same repository.
	HeadRemoteURL string
	// HeadOwner is the head repository's owner, which names a fork's line.
	HeadOwner string
	Fork      bool
	// BaseLine is the line the pull request merges into.
	BaseLine string
}

// Resolved is a Start ready to check out: Line, made from From by Add when
// Create. Made reports that resolving made Line itself, as a fetched
// line's local copy.
type Resolved struct {
	Line    string
	Create  bool
	Made    bool
	From    string
	NoTrack bool
	// Base is what the Worktree records as its base, for merges and diffs.
	Base string
}

// Source names a branch or a pull request in a repo.
type Source struct {
	Branch      string
	PullRequest int
}

// SourceTip pins a source to a commit. A branch names either its local line
// or the full remote-tracking ref fetched from the server.
type SourceTip struct {
	Commit    string
	LocalLine string
	RemoteRef string
}

// OnDisk is a working copy the repository knows of.
type OnDisk struct {
	Path string
	Line string
	Main bool
}

// DeleteOutcome is what deleting a line did.
type DeleteOutcome string

const (
	Deleted  DeleteOutcome = "deleted"
	Unmerged DeleteOutcome = "unmerged"
	Absent   DeleteOutcome = "absent"
)

// ConflictError is a merge or rebase that stopped on conflicting files.
type ConflictError struct {
	Op    string
	Files []string
}

func (e *ConflictError) Error() string {
	return fmt.Sprintf("%s stopped on conflicts in %s", e.Op, strings.Join(e.Files, ", "))
}

// VCS is a source-control system.
type VCS interface {
	Kind() Kind
	// Find is where dir sits, or ErrNotARepo.
	Find(ctx context.Context, dir string) (Checkout, error)
	Identity(ctx context.Context, root string) (Identity, error)
	// State reads dir's state; false when dir is no checkout with an origin
	// and a line.
	State(ctx context.Context, dir string) (State, bool, error)
	// Line is the line dir has checked out, empty when none.
	Line(ctx context.Context, dir string) (string, error)
	// HasLine reports whether the repository at root has line.
	HasLine(ctx context.Context, root, line string) bool
	// SourceTip resolves a branch or PR without switching a checkout or moving a local branch.
	SourceTip(ctx context.Context, root string, source Source) (SourceTip, error)
	// Resolve fetches what start needs and says what to check out.
	Resolve(ctx context.Context, root string, start Start) (Resolved, error)
	// Add makes a working copy of root at path; it runs none of the
	// repository's hooks.
	Add(ctx context.Context, root, path string, resolved Resolved) error
	List(ctx context.Context, root string) ([]OnDisk, error)
	// Ignored are the names, relative to root, that the repository ignores.
	Ignored(ctx context.Context, root string, names []string) ([]string, error)
	Changes(ctx context.Context, path string) (Changes, error)
	// Remove discards the working copy at path; force discards changes too.
	// It first moves the copy aside, where nothing can open or edit it by
	// its path, then checks it: for changes unless force, then with
	// stillFree, when given, on the moved copy. A refusal puts it back and is
	// returned. A working copy already gone from disk is forgotten.
	Remove(ctx context.Context, root, path string, force bool, stillFree func(moved string) error) error
	DeleteLine(ctx context.Context, root, line string, onlyIfMerged bool) (DeleteOutcome, error)
	// Gone are the lines whose upstream was deleted, after a fetch.
	Gone(ctx context.Context, root string) ([]string, error)
	// Rebase replays the line checked out at path onto onto. A conflict is
	// left for the user to resolve and returned as a ConflictError.
	Rebase(ctx context.Context, path, onto string) error
	// Merge merges line into the line checked out at target, as one squashed
	// commit with message when squash. A conflict is aborted, leaving target
	// as it was, and returned as a ConflictError.
	Merge(ctx context.Context, target, line string, squash bool, message string) (string, error)
}
