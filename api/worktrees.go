package api

import (
	"regexp"
	"strings"
)

// The repo and worktree methods. worktree.setup and worktree.setup_done
// bracket a setup a terminal runs: the setup pane, or `worktree setup`.
const (
	MethodRepoList          = "repo.list"
	MethodRepoStatus        = "repo.status"
	MethodRepoTrust         = "repo.trust"
	MethodRepoOpen          = "repo.open"
	MethodWorktreeList      = "worktree.list"
	MethodWorktreeCreate    = "worktree.create"
	MethodWorktreeRemove    = "worktree.remove"
	MethodWorktreeMerge     = "worktree.merge"
	MethodWorktreeAdopt     = "worktree.adopt"
	MethodWorktreePrune     = "worktree.prune"
	MethodWorktreeSetup     = "worktree.setup"
	MethodWorktreeSetupDone = "worktree.setup_done"
)

// Repo is a source-controlled codebase with a main checkout on this host.
type Repo struct {
	Name string `json:"name"`
	Root string `json:"root"`
	VCS  string `json:"vcs"`
	// RemoteURL is origin's; DefaultLine origin's HEAD, else main or master.
	RemoteURL   string `json:"remote_url,omitempty"`
	DefaultLine string `json:"default_line,omitempty"`
	// ReviewNoun is what the repository's review host calls a review, such as
	// pull request; without one a review cannot be checked out.
	ReviewNoun string     `json:"review_noun,omitempty"`
	Config     RepoConfig `json:"config"`
}

// RepoConfig is where a repo's .muxsy.lua stands: absent, invalid,
// untrusted or trusted.
type RepoConfig struct {
	State   string `json:"state"`
	Path    string `json:"path"`
	Hash    string `json:"hash,omitempty"`
	Problem string `json:"problem,omitempty"`
	// Content is the file, and Previous the content last trusted, so a
	// client can show what changed before the user trusts it.
	Content  string `json:"content,omitempty"`
	Previous string `json:"previous,omitempty"`
	// What a trusted file sets.
	Base     string   `json:"base,omitempty"`
	Setup    []string `json:"setup,omitempty"`
	Teardown []string `json:"teardown,omitempty"`
	Copy     []string `json:"copy,omitempty"`
	Symlink  []string `json:"symlink,omitempty"`
	Profiles []string `json:"profiles,omitempty"`
	Layout   bool     `json:"layout,omitempty"`
}

// RepoParams names a repo by any directory of it.
type RepoParams struct {
	// Host is the host it is for; empty is the daemon's own.
	Host string `json:"host,omitempty"`
	Dir  string `json:"dir"`
}

// RepoListParams lists the repos of a host.
type RepoListParams struct {
	// Host is the host it is for; empty is the daemon's own.
	Host string `json:"host,omitempty"`
}

// RepoTrustParams trusts the repo file of Dir, which must still hash to
// Hash: the content the user was shown.
type RepoTrustParams struct {
	// Host is the host it is for; empty is the daemon's own.
	Host string `json:"host,omitempty"`
	Dir  string `json:"dir"`
	Hash string `json:"hash"`
}

type Repos struct {
	Repos []Repo `json:"repos"`
}

// Worktree is an additional working copy of a Repo.
type Worktree struct {
	Repo     string `json:"repo"`
	RepoRoot string `json:"repo_root"`
	Name     string `json:"name"`
	Path     string `json:"path"`
	Line     string `json:"line,omitempty"`
	Base     string `json:"base,omitempty"`
	// Origin is made, adopted or supplied (by a hook; muxsy leaves it be).
	Origin  string `json:"origin"`
	Profile string `json:"profile,omitempty"`
	// State is creating, setting_up, ready, setup_failed, merging, removing
	// or kept; Reason says why it failed or is kept.
	State    string   `json:"state"`
	Reason   string   `json:"reason,omitempty"`
	Sessions []string `json:"sessions,omitempty"`
}

type Worktrees struct {
	Worktrees []Worktree `json:"worktrees"`
}

// WorktreeListParams lists one repo's worktrees, or every one.
type WorktreeListParams struct {
	// Host is the host it is for; empty is the daemon's own.
	Host string `json:"host,omitempty"`
	Repo string `json:"repo,omitempty"`
}

// CheckoutSource identifies a line or review of the selected repo. Set exactly
// one field; Review accepts its label or its address.
type CheckoutSource struct {
	Line   string `json:"line,omitempty"`
	Review string `json:"review,omitempty"`
}

// RepoOpenParams opens a new session in a checkout of Source, making an
// isolated worktree when there is no matching checkout.
type RepoOpenParams struct {
	Host   string         `json:"host,omitempty"`
	Dir    string         `json:"dir"`
	Name   string         `json:"name"`
	Source CheckoutSource `json:"source"`
	Agent  string         `json:"agent,omitempty"`
	Prompt string         `json:"prompt,omitempty"`
	AgentTuning
}

// RepoOpened says where the new session opened and whether that checkout existed.
type RepoOpened struct {
	Session     string   `json:"session"`
	SessionName string   `json:"session_name"`
	Path        string   `json:"path"`
	Line        string   `json:"line"`
	Reused      bool     `json:"reused"`
	Agent       string   `json:"agent,omitempty"`
	Send        string   `json:"send,omitempty"`
	Warnings    []string `json:"warnings,omitempty"`
}

// Start is what a new worktree checks out: exactly one field is set.
type Start struct {
	New      *StartNew      `json:"new,omitempty"`
	Derive   *StartDerive   `json:"derive,omitempty"`
	Existing *StartExisting `json:"existing,omitempty"`
	Remote   *StartRemote   `json:"remote,omitempty"`
	Review   *StartReview   `json:"review,omitempty"`
}

// StartNew makes Line from From, the repo's base when empty, or checks out
// Line when it exists.
type StartNew struct {
	Line string `json:"line"`
	From string `json:"from,omitempty"`
}

// StartDerive creates a new Line at Source, without making it track Source.
// It refuses a name that is already a line in the repository.
type StartDerive struct {
	Line   string         `json:"line"`
	Source CheckoutSource `json:"source"`
}

type StartExisting struct {
	Line string `json:"line"`
}

// StartRemote fetches Remote's Line and makes a local line tracking it.
type StartRemote struct {
	Remote string `json:"remote"`
	Line   string `json:"line"`
}

// StartReview checks out a review, named by its label or address; Line names
// its local line.
type StartReview struct {
	Review string `json:"review"`
	Line   string `json:"line,omitempty"`
}

// CreateWorktree is a worktree to make: of the repo of the request's
// directory, named Name or after its line.
type CreateWorktree struct {
	Name         string `json:"name,omitempty"`
	Start        Start  `json:"start"`
	Profile      string `json:"profile,omitempty"`
	OpenIfExists bool   `json:"open_if_exists,omitempty"`
	NoFiles      bool   `json:"no_files,omitempty"`
	NoSetup      bool   `json:"no_setup,omitempty"`
}

// WorktreeTarget is the worktree an agent spawns into: one to create, or an
// existing one as "<repo>/<name>", a name, or a path.
type WorktreeTarget struct {
	Create   *CreateWorktree `json:"create,omitempty"`
	Existing string          `json:"existing,omitempty"`
}

// WorktreeCreateParams makes a worktree of Dir's repo and opens its
// session, with Agent in its agent pane when set.
type WorktreeCreateParams struct {
	// Host is the host it is for; empty is the daemon's own.
	Host string `json:"host,omitempty"`
	Dir  string `json:"dir"`
	CreateWorktree
	Agent  string `json:"agent,omitempty"`
	Prompt string `json:"prompt,omitempty"`
	// AgentTuning tunes Agent, as agent.spawn's does.
	AgentTuning
}

// WorktreeCreated is the worktree and its session; Reused when it existed.
type WorktreeCreated struct {
	Worktree    Worktree `json:"worktree"`
	Session     string   `json:"session"`
	SessionName string   `json:"session_name,omitempty"`
	Agent       string   `json:"agent,omitempty"`
	Send        string   `json:"send,omitempty"`
	Reused      bool     `json:"reused,omitempty"`
	Warnings    []string `json:"warnings,omitempty"`
}

// WorktreeRemoveParams removes a worktree; Line is keep, delete_merged or
// delete, overriding the repo's policy.
type WorktreeRemoveParams struct {
	// Host is the host it is for; empty is the daemon's own.
	Host     string `json:"host,omitempty"`
	Worktree string `json:"worktree"`
	Force    bool   `json:"force,omitempty"`
	Line     string `json:"line,omitempty"`
}

// WorktreeRemoved is what a removal did: Line is deleted, unmerged or
// absent when the policy touched the line.
type WorktreeRemoved struct {
	Path           string   `json:"path"`
	Line           string   `json:"line,omitempty"`
	ClosedSessions []string `json:"closed_sessions,omitempty"`
	Warnings       []string `json:"warnings,omitempty"`
}

// WorktreeMergeParams merges a worktree's line: into Into, else the repo's
// setting (its base by default); by Strategy merge, rebase or squash, where
// a squash requires Message.
type WorktreeMergeParams struct {
	// Host is the host it is for; empty is the daemon's own.
	Host     string `json:"host,omitempty"`
	Worktree string `json:"worktree"`
	Into     string `json:"into,omitempty"`
	Strategy string `json:"strategy,omitempty"`
	Message  string `json:"message,omitempty"`
	Keep     bool   `json:"keep,omitempty"`
	NoChecks bool   `json:"no_checks,omitempty"`
}

type WorktreeMerged struct {
	Path     string           `json:"path"`
	Into     string           `json:"into"`
	Commit   string           `json:"commit"`
	Removed  *WorktreeRemoved `json:"removed,omitempty"`
	Warnings []string         `json:"warnings,omitempty"`
}

// ConflictData is a CodeConflict error's data: the conflicting files, and
// the worktree to resolve them in when a rebase left them there.
type ConflictData struct {
	Files     []string `json:"files"`
	ResolveIn string   `json:"resolve_in,omitempty"`
}

// WorktreeAdoptParams adopts the worktree holding Dir, or with All every
// worktree of Dir's repo muxsy does not know.
type WorktreeAdoptParams struct {
	// Host is the host it is for; empty is the daemon's own.
	Host string `json:"host,omitempty"`
	Dir  string `json:"dir"`
	All  bool   `json:"all,omitempty"`
}

// WorktreePruneParams removes Dir's repo's worktrees whose line's upstream
// was deleted.
type WorktreePruneParams struct {
	// Host is the host it is for; empty is the daemon's own.
	Host string `json:"host,omitempty"`
	Dir  string `json:"dir"`
}

type WorktreePruned struct {
	Removed []string `json:"removed"`
	Kept    []string `json:"kept"`
}

// WorktreeSetupParams starts a worktree's setup, copying its files again
// when Files.
type WorktreeSetupParams struct {
	Worktree string `json:"worktree"`
	Files    bool   `json:"files,omitempty"`
}

// WorktreeSetup is the setup to run: Commands in Path, with Env.
type WorktreeSetup struct {
	Path     string            `json:"path"`
	Commands []string          `json:"commands"`
	Env      map[string]string `json:"env,omitempty"`
	Warnings []string          `json:"warnings,omitempty"`
}

// WorktreeSetupDoneParams ends a setup; Failure says why it failed.
type WorktreeSetupDoneParams struct {
	Worktree string `json:"worktree"`
	Failure  string `json:"failure,omitempty"`
}

// unsafeWorktreeName are the characters a worktree's name, which names its
// directory and session too, does not keep.
var unsafeWorktreeName = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// WorktreeName is the name a worktree made on line takes when none is given:
// worktree.create's rule, which a client shows before it asks.
func WorktreeName(line string) string {
	return strings.Trim(unsafeWorktreeName.ReplaceAllString(strings.ReplaceAll(line, "/", "-"), "-"), "-.")
}
