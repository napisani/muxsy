package store

import "github.com/napisani/muxsy/internal/mux"

// Worktree is an additional working copy of a repo that muxsy tracks.
type Worktree struct {
	// Repo is the repo's name, RepoRoot its main checkout.
	Repo     string
	RepoRoot string
	// Name is the worktree's directory name.
	Name string
	Line string
	// Base is what the worktree started from, which a merge goes into.
	Base string
	// Origin is made (by muxsy), adopted (made elsewhere, now owned) or
	// supplied (by a hook; muxsy never removes it).
	Origin WorktreeOrigin
	// CreatedLine reports that muxsy created Line, so a rolled-back
	// creation deletes it.
	CreatedLine bool
	// Fork names the review a fork's code came from, empty for the repo's own.
	// ForkReviewed allows automatic layout commands after a person opts into setup.
	Fork         string
	ForkReviewed bool
	Profile      string
	State        WorktreeState
	// Reason says why it is setupFailed or kept.
	Reason string
	// Instance is the multiplexer server and Sessions the sessions muxsy
	// opened for it there.
	Instance mux.InstanceID
	Sessions []mux.SessionID
}

// WorktreeOrigin is who made a Worktree, which decides who removes it.
type WorktreeOrigin string

const (
	Made     WorktreeOrigin = "made"
	Adopted  WorktreeOrigin = "adopted"
	Supplied WorktreeOrigin = "supplied"
)

// WorktreeState is where a Worktree is in its lifecycle.
type WorktreeState string

const (
	Creating    WorktreeState = "creating"
	SettingUp   WorktreeState = "setting_up"
	Ready       WorktreeState = "ready"
	SetupFailed WorktreeState = "setup_failed"
	Merging     WorktreeState = "merging"
	Removing    WorktreeState = "removing"
	Kept        WorktreeState = "kept"
)

// Trust is a repo file's trusted content, kept to show what changed when it
// is trusted again.
type Trust struct {
	Hash    string
	Content string
}
