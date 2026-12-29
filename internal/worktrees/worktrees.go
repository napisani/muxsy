// Package worktrees owns a worktree's lifecycle: making one (resolving what
// to check out, checking it out, copying files, opening its session and
// setting it up), merging its line, and removing it (closing its sessions,
// tearing it down, discarding it and applying the line policy). Source
// control goes through vcs, the repo's settings through repoconfig.
package worktrees

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/command"
	"github.com/napisani/muxsy/internal/forge"
	"github.com/napisani/muxsy/internal/hook"
	"github.com/napisani/muxsy/internal/host"
	"github.com/napisani/muxsy/internal/lifecycle"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/repoconfig"
	"github.com/napisani/muxsy/internal/store"
	"github.com/napisani/muxsy/internal/vcs"
)

// hookTimeout bounds a worktree hook; worktree.creating may make the
// worktree itself.
const hookTimeout = 2 * time.Minute

// The worktree Events: worktree.creating may veto or supply the worktree's
// path, worktree.removing may veto its removal.
var (
	CreatingEvent = event("worktree.creating", hook.Supply)
	CreatedEvent  = event("worktree.created", hook.None)
	RemovingEvent = event("worktree.removing", hook.Veto)
	RemovedEvent  = event("worktree.removed", hook.None)
)

// Events lists every worktree Event, for the engine to accept.
var Events = []hook.Spec{CreatingEvent.Spec, CreatedEvent.Spec, RemovingEvent.Spec, RemovedEvent.Spec}

func event(name string, answer hook.Answer) hook.Event[Subject, Subject] {
	return hook.NewEvent(hook.Spec{Name: name, Answer: answer, Timeout: hookTimeout}, func(subject Subject) Subject { return subject })
}

// Subject is what a worktree hook's ev holds.
type Subject struct {
	Repo     string `lua:"repo"`
	RepoRoot string `lua:"repo_root"`
	Name     string `lua:"name"`
	Path     string `lua:"path"`
	Line     string `lua:"line"`
	Base     string `lua:"base"`
	Profile  string `lua:"profile"`
}

func subject(path string, worktree store.Worktree) Subject {
	return Subject{
		Repo: worktree.Repo, RepoRoot: worktree.RepoRoot, Name: worktree.Name, Path: path,
		Line: worktree.Line, Base: worktree.Base, Profile: worktree.Profile,
	}
}

// Launch is an agent about to start in a pane: its id, and how the pane
// starts it.
type Launch struct {
	ID      string
	Kind    agents.Kind
	Command []string
	Env     map[string]string
	// Session and Dir are where it starts, for the hooks.
	Session, Dir string
}

// AgentStart is an agent to start, and the session and directory its pane
// goes in.
type AgentStart struct {
	AgentRequest
	Session, Dir string
	Worktree     *agents.LaunchWorktree
	Env          map[string]string
	// Resume starts the agent on a conversation it had; it and Fork are not
	// both set.
	Resume *agents.Conversation
}

// Started is an agent running in its pane, with its first prompt's send id.
type Started struct {
	Agent string
	Pane  mux.PaneID
	Send  string
}

// PaneMaker makes the panes that run launches, one each and in their order,
// and returns their ids.
type PaneMaker func(launches []Launch) ([]mux.PaneID, error)

// Launcher starts agents in panes their caller makes.
type Launcher interface {
	// Start runs the spawn.creating hooks of every start, any of which may
	// veto them all before a pane exists, then has makePanes make the panes,
	// then tracks each agent, runs its spawn.created hooks and queues its
	// prompt. A failed prompt is a warning: the agent runs either way.
	Start(starts []AgentStart, makePanes PaneMaker) ([]Started, []string, error)
}

// Sessions are the session operations a worktree needs.
type Sessions interface {
	// Remove removes a session as a client would, with its hooks.
	Remove(ctx context.Context, id mux.SessionID) error
	// Categorize files a session under category.
	Categorize(ctx context.Context, id mux.SessionID, category string) error
}

// Deps are what the Manager works with.
type Deps struct {
	VCS vcs.VCS
	// Worktrees keeps the worktrees, and RepoTrust the repo files trusted.
	Worktrees store.Worktrees
	RepoTrust store.RepoTrust
	Backend   mux.Backend
	Hooks     hook.Runner
	// Settings are init.lua's, which name the repos.
	Settings hook.Settings
	// Layouts answers init.lua's prepare_layout.
	Layouts             hook.Caller
	Forges              forge.Set
	Agents              Launcher
	MutationsDisabled   bool
	AgentLaunchDisabled bool
	// Names hands out free session names, shared with the session lifecycle
	// so the two cannot pick one name; one of its own when nil.
	Names    *lifecycle.Names
	Sessions Sessions
	// Runner runs teardown and merge checks in the user's shell.
	Runner command.Runner
	// Self starts this binary, for the commands a pane runs to set a
	// worktree up or wait for it.
	Self   []string
	Host   string
	Logger *slog.Logger
	// Changed reports a worktree's new state, or its removal when worktree
	// is nil.
	Changed func(path string, worktree *store.Worktree)
}

// Manager runs the worktree pipelines.
type Manager struct {
	deps Deps

	mu    sync.Mutex
	locks map[string]*sync.Mutex
}

func New(deps Deps) *Manager {
	if deps.Changed == nil {
		deps.Changed = func(string, *store.Worktree) {}
	}
	if deps.Names == nil {
		deps.Names = lifecycle.NewNames(deps.Backend)
	}
	return &Manager{deps: deps, locks: make(map[string]*sync.Mutex)}
}

func (m *Manager) requireMutations() error {
	if m.deps.MutationsDisabled {
		return api.Disabled("managed worktrees")
	}
	return nil
}

func (m *Manager) requireAgentLaunch(request *AgentRequest) error {
	if request != nil && m.deps.AgentLaunchDisabled {
		return api.Disabled("agent launch")
	}
	return nil
}

// SetSessions binds the session operations, which are made after the
// Manager since removing a session releases its worktrees.
func (m *Manager) SetSessions(sessions Sessions) { m.deps.Sessions = sessions }

// lock serialises changes to one repo's worktrees and lines.
func (m *Manager) lock(root string) func() {
	lock := m.repoLock(root)
	lock.Lock()
	return lock.Unlock
}

func (m *Manager) repoLock(root string) *sync.Mutex {
	m.mu.Lock()
	defer m.mu.Unlock()
	lock, ok := m.locks[root]
	if !ok {
		lock = &sync.Mutex{}
		m.locks[root] = lock
	}
	return lock
}

// tryLock is lock, unless a change to root's worktrees is under way.
func (m *Manager) tryLock(root string) (func(), bool) {
	lock := m.repoLock(root)
	if !lock.TryLock() {
		return nil, false
	}
	return lock.Unlock, true
}

// The errors a caller may tell apart.
var (
	ErrNotFound     = errors.New("no such worktree")
	ErrMainCheckout = errors.New("it is the repo's main checkout, which muxsy never removes")
	ErrSupplied     = errors.New("a hook supplied it, so muxsy leaves it alone")
	ErrNoLine       = errors.New("it has no line to merge")
	ErrDetached     = errors.New("the checkout is on no line to branch from")
	ErrLineTaken    = errors.New("a fork needs a line the repo does not have")
	ErrNeedsMessage = errors.New("a squash needs a commit message")
)

// UntrustedError is a repo whose .muxsy.lua the user has not trusted as it
// is now.
type UntrustedError struct{ Path string }

func (e *UntrustedError) Error() string {
	return fmt.Sprintf("%s is not trusted; read it, then run `muxsy repo trust`", e.Path)
}

// InvalidConfigError is a trusted .muxsy.lua that does not load.
type InvalidConfigError struct{ Path, Problem string }

func (e *InvalidConfigError) Error() string { return e.Path + ": " + e.Problem }

// ExistsError is a worktree that is already there: on Line, which differs
// from the Wanted one when a request would reopen it for another line.
type ExistsError struct {
	Path         string
	Line, Wanted string
}

func (e *ExistsError) Error() string {
	if e.Wanted != "" {
		return fmt.Sprintf("the worktree %s is on %s, not %s; give the new one another name", e.Path, e.Line, e.Wanted)
	}
	return fmt.Sprintf("the worktree %s exists; open it with --open-if-exists", e.Path)
}

// KeptError is a removal refused, with why; the worktree is kept.
type KeptError struct{ Reason string }

func (e *KeptError) Error() string { return "the worktree is kept: " + e.Reason }

// ChecksFailedError is a merge check that failed.
type ChecksFailedError struct {
	Command string
	Code    int
	Output  string
}

func (e *ChecksFailedError) Error() string {
	return fmt.Sprintf("the merge check %q failed with status %d: %s", e.Command, e.Code, e.Output)
}

// ConflictError is a merge or rebase that stopped on conflicts, and where
// to resolve them, when anywhere.
type ConflictError struct {
	Strategy  repoconfig.Strategy
	Files     []string
	ResolveIn string
}

func (e *ConflictError) Error() string {
	text := fmt.Sprintf("the %s stopped on conflicts in %s", e.Strategy, strings.Join(e.Files, ", "))
	if e.ResolveIn != "" {
		return text + "; resolve them in " + e.ResolveIn + ", then merge again"
	}
	return text + "; nothing was merged"
}

// Entry is a worktree with its path.
type Entry struct {
	Path string
	store.Worktree
}

// List is the worktrees muxsy knows, of repo when it is not empty, by path.
func (m *Manager) List(ctx context.Context, repo string) ([]Entry, error) {
	records, err := m.deps.Worktrees.All(ctx)
	if err != nil {
		return nil, err
	}
	var entries []Entry
	for path, worktree := range records {
		if repo == "" || worktree.Repo == repo {
			entries = append(entries, Entry{Path: path, Worktree: worktree})
		}
	}
	slices.SortFunc(entries, func(a, b Entry) int { return strings.Compare(a.Path, b.Path) })
	return entries, nil
}

// Find is the worktree ref names: "<repo>/<name>", a name unique across
// repos, or a directory in it.
func (m *Manager) Find(ctx context.Context, ref string) (Entry, error) {
	records, err := m.deps.Worktrees.All(ctx)
	if err != nil {
		return Entry{}, err
	}
	if filepath.IsAbs(ref) {
		ref = resolved(ref)
		var best Entry
		for path, worktree := range records {
			if within(ref, resolved(path)) && len(path) > len(best.Path) {
				best = Entry{Path: path, Worktree: worktree}
			}
		}
		if best.Path == "" {
			return Entry{}, fmt.Errorf("%s: %w", ref, ErrNotFound)
		}
		return best, nil
	}
	repo, name, qualified := strings.Cut(ref, "/")
	if !qualified {
		repo, name = "", ref
	}
	var found []Entry
	for path, worktree := range records {
		if worktree.Name == name && (repo == "" || worktree.Repo == repo) {
			found = append(found, Entry{Path: path, Worktree: worktree})
		}
	}
	switch len(found) {
	case 0:
		return Entry{}, fmt.Errorf("%s: %w", ref, ErrNotFound)
	case 1:
		return found[0], nil
	}
	return Entry{}, fmt.Errorf("%q names worktrees of several repos; write it as <repo>/%s", ref, name)
}

// Repo is a repo as muxsy sees it from one of its directories.
type Repo struct {
	Name     string
	Root     string
	VCS      vcs.Kind
	Identity vcs.Identity
	// ReviewNoun is what a Review of it that can be checked out is called, or
	// empty when none can.
	ReviewNoun string
	Config     repoconfig.State
}

// forkNames bounds the names ForkStart tries before giving up.
const forkNames = 100

// ForkStart is where a fork of the checkout at dir starts: a new line from
// the line dir has checked out. With pick, name is only the first choice, and
// the first of it, name-2, name-3… the repo has no line called is taken;
// without, a name the repo has is refused, since checking that line out would
// not start the fork from dir's.
func (m *Manager) ForkStart(ctx context.Context, dir, name string, pick bool) (vcs.Start, error) {
	checkout, err := m.deps.VCS.Find(ctx, dir)
	if err != nil {
		return vcs.Start{}, err
	}
	from, err := m.deps.VCS.Line(ctx, dir)
	if err != nil {
		return vcs.Start{}, err
	}
	if from == "" {
		return vcs.Start{}, ErrDetached
	}
	line := name
	for n := 2; m.deps.VCS.HasLine(ctx, checkout.Root, line); n++ {
		if !pick {
			return vcs.Start{}, fmt.Errorf("the line %s exists: %w", name, ErrLineTaken)
		}
		if n > forkNames {
			return vcs.Start{}, fmt.Errorf("the lines %s to %s-%d all exist; name the fork", name, name, forkNames)
		}
		line = fmt.Sprintf("%s-%d", name, n)
	}
	return vcs.Start{Kind: vcs.StartNew, Line: line, From: from}, nil
}

// Repo finds the repo of dir and loads its file.
func (m *Manager) Repo(ctx context.Context, dir string) (Repo, error) {
	checkout, err := m.deps.VCS.Find(ctx, dir)
	if err != nil {
		return Repo{}, err
	}
	identity, err := m.deps.VCS.Identity(ctx, checkout.Root)
	if err != nil {
		return Repo{}, err
	}
	// Load asks for the trust of the repo file it finds, which has no way to
	// fail, so a failed read is kept and refuses the repo here.
	var trustErr error
	trusted := func(path string) (string, bool) {
		trust, ok, err := m.deps.RepoTrust.Get(ctx, path)
		trustErr = cmp.Or(trustErr, err)
		return trust.Hash, ok
	}
	state := repoconfig.Load(checkout.Root, trusted)
	if trustErr != nil {
		return Repo{}, trustErr
	}
	name := filepath.Base(checkout.Root)
	if state.Config != nil && state.Config.Name != "" {
		name = state.Config.Name
	}
	return Repo{Name: name, Root: checkout.Root, VCS: m.deps.VCS.Kind(), Identity: identity, ReviewNoun: m.deps.Forges.HeadNoun(identity.RemoteURL), Config: state}, nil
}

// config is the repo's usable configuration: its trusted file, or the
// defaults when it has none.
func (r Repo) config() (*repoconfig.Config, error) {
	switch r.Config.Kind {
	case repoconfig.Absent:
		return repoconfig.Defaults(), nil
	case repoconfig.Untrusted:
		return nil, &UntrustedError{Path: r.Config.Path}
	case repoconfig.Invalid:
		return nil, &InvalidConfigError{Path: r.Config.Path, Problem: r.Config.Problem}
	}
	return r.Config.Config, nil
}

// Trust records hash as the trusted content of dir's repo file, provided
// the file still has it.
func (m *Manager) Trust(ctx context.Context, dir, hash string) (Repo, error) {
	repo, err := m.Repo(ctx, dir)
	if err != nil {
		return Repo{}, err
	}
	if repo.Config.Kind == repoconfig.Absent {
		return Repo{}, fmt.Errorf("%s has no %s to trust", repo.Root, repoconfig.FileName)
	}
	if repo.Config.Hash != hash {
		return Repo{}, fmt.Errorf("%s changed since it was shown; read it again", repo.Config.Path)
	}
	if err := m.deps.RepoTrust.Put(ctx, repo.Config.Path, store.Trust{Hash: hash, Content: repo.Config.Content}); err != nil {
		return Repo{}, err
	}
	return m.Repo(ctx, dir)
}

// Previous is the content last trusted for the repo file at path, if the
// store kept it.
func (m *Manager) Previous(ctx context.Context, path string) (string, error) {
	trust, _, err := m.deps.RepoTrust.Get(ctx, path)
	return trust.Content, err
}

// ReposSetting is init.lua's repos: the repos a client offers, as directories
// and as roots holding them.
var ReposSetting = hook.NewSetting("repos", func(dirs RepoDirs) (RepoDirs, error) { return dirs, nil })

// RepoDirs name repos. A "~" is the home directory of the host reading them.
type RepoDirs struct {
	// Roots hold repos: the main checkouts holding a .muxsy.lua, one or two
	// levels down.
	Roots []string `lua:"roots,optional"`
	// Dirs are repos whether or not they hold one.
	Dirs []string `lua:"dirs,optional"`
}

// Repos are the repos init.lua's repos names, each once, by name. A
// directory that is no repo is left out; a scan cut short fails whole rather
// than answer with fewer repos.
func (m *Manager) Repos(ctx context.Context) ([]Repo, error) {
	named, _ := ReposSetting.Get(m.deps.Settings)
	var candidates []string
	for _, root := range named.Roots {
		dir, err := host.Path(root)
		if err != nil {
			m.deps.Logger.Warn("repos.root", "root", root, "err", err.Error())
			continue
		}
		candidates = append(candidates, configuredUnder(dir)...)
	}
	for _, dir := range named.Dirs {
		path, err := host.Path(dir)
		if err != nil {
			m.deps.Logger.Warn("repos.dir", "dir", dir, "err", err.Error())
			continue
		}
		candidates = append(candidates, path)
	}
	seen := make(map[string]bool)
	var repos []Repo
	for _, dir := range candidates {
		repo, err := m.Repo(ctx, dir)
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		if err != nil {
			m.deps.Logger.Warn("repos.dir", "dir", dir, "err", err.Error())
			continue
		}
		if !seen[repo.Root] {
			seen[repo.Root] = true
			repos = append(repos, repo)
		}
	}
	slices.SortFunc(repos, func(a, b Repo) int { return strings.Compare(a.Name, b.Name) })
	return repos, nil
}

// configuredUnder are the main checkouts one or two levels under root that
// hold a repo file. A linked worktree holds the committed file too, but its
// .git is a file, not the repository's directory.
func configuredUnder(root string) []string {
	var dirs []string
	for _, pattern := range []string{"*", filepath.Join("*", "*")} {
		matches, _ := filepath.Glob(filepath.Join(root, pattern, repoconfig.FileName))
		for _, match := range matches {
			dir := filepath.Dir(match)
			if info, err := os.Stat(filepath.Join(dir, ".git")); err == nil && info.IsDir() {
				dirs = append(dirs, dir)
			}
		}
	}
	return dirs
}

// update changes the record at path and reports the new state.
func (m *Manager) update(ctx context.Context, path string, change func(*store.Worktree)) error {
	changed, err := m.deps.Worktrees.Update(ctx, path, change)
	if errors.Is(err, store.ErrNotFound) {
		return fmt.Errorf("%s: %w", path, ErrNotFound)
	}
	if err == nil {
		m.deps.Changed(path, &changed)
	}
	return err
}

func (m *Manager) setState(ctx context.Context, path string, state store.WorktreeState, reason string) error {
	m.deps.Logger.Info("worktree.state", "path", path, "state", string(state), "reason", reason)
	return m.update(ctx, path, func(worktree *store.Worktree) { worktree.State, worktree.Reason = state, reason })
}

// settleTimeout bounds a state change made as a request ends.
const settleTimeout = 10 * time.Second

// restoreState records a state as an operation ends or fails. The request may
// be what ended it, so the write outlives its cancellation: a worktree left
// merging or removing is what a restart acts on.
func (m *Manager) restoreState(ctx context.Context, path string, state store.WorktreeState, reason string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), settleTimeout)
	defer cancel()
	_ = m.setState(ctx, path, state, reason)
}

func (m *Manager) record(ctx context.Context, path string, worktree store.Worktree) error {
	err := m.deps.Worktrees.Put(ctx, path, worktree)
	if err == nil {
		m.deps.Changed(path, &worktree)
	}
	return err
}

func (m *Manager) drop(ctx context.Context, path string) error {
	err := m.deps.Worktrees.Delete(ctx, path)
	if err == nil {
		m.deps.Changed(path, nil)
	}
	return err
}

// RetryEnvironment resolves trusted configuration without repeating setup or
// opening any of the layout's other panes.
func (m *Manager) RetryEnvironment(ctx context.Context, session mux.SessionID, kind agents.Kind, plan agents.LaunchPlan) (map[string]string, error) {
	source := plan.Worktree
	path := source.Path
	if err := m.requireMutations(); err != nil {
		return nil, err
	}
	entry, err := m.Find(ctx, path)
	if err != nil {
		return nil, err
	}
	if entry.Path != path || entry.State != store.Ready || !slices.Contains(entry.Sessions, session) || entry.Instance != m.deps.Backend.Instance() {
		return nil, errors.New("the original worktree is not ready in this session")
	}
	if source.Profile == "" && source.Layout == nil {
		return env(path, entry.Worktree), nil
	}
	repo, err := m.Repo(ctx, entry.RepoRoot)
	if err != nil {
		return nil, err
	}
	cfg, err := repo.config()
	if err != nil {
		return nil, err
	}
	profile, err := cfg.Profile(source.Profile)
	if err != nil {
		return nil, err
	}
	if source.Layout == nil {
		return env(path, entry.Worktree, profile.Env), nil
	}
	paneEnv, err := m.retryPaneEnv(entry, cfg, *source.Layout, kind, plan.Dir)
	if err != nil {
		return nil, err
	}
	return env(path, entry.Worktree, profile.Env, paneEnv), nil
}

// env is what a worktree's panes and commands learn of it.
func env(path string, worktree store.Worktree, extra ...map[string]string) map[string]string {
	vars := map[string]string{
		"MUXSY_WORKTREE": path, "MUXSY_WORKTREE_NAME": worktree.Name,
		"MUXSY_REPO": worktree.Repo, "MUXSY_REPO_ROOT": worktree.RepoRoot,
	}
	if worktree.Line != "" {
		vars["MUXSY_LINE"] = worktree.Line
	}
	if worktree.Base != "" {
		vars["MUXSY_BASE"] = worktree.Base
	}
	for _, more := range extra {
		for key, value := range more {
			vars[key] = value
		}
	}
	return vars
}

// longRun bounds a teardown or a merge check, which may take minutes; the
// command runner would otherwise cut it short.
const longRun = 24 * time.Hour

// shell runs a repo's command in dir with vars, in the user's shell, and
// returns its output.
func (m *Manager) shell(ctx context.Context, dir, line string, vars map[string]string) (string, error) {
	var script strings.Builder
	for _, key := range slices.Sorted(maps.Keys(vars)) {
		fmt.Fprintf(&script, "export %s=%s\n", key, command.Quote(vars[key]))
	}
	fmt.Fprintf(&script, "cd %s || exit\n%s\n", command.Quote(dir), line)
	ctx, cancel := context.WithTimeout(ctx, longRun)
	defer cancel()
	output, err := m.deps.Runner.Run(ctx, m.userShell(ctx), "-lc", script.String())
	return string(output), err
}

// userShell is the shell the multiplexer gives a pane, which the daemon,
// started by the login service, may not have in its environment.
func (m *Manager) userShell(ctx context.Context) string {
	if splitter, err := mux.SplitterOf(m.deps.Backend); err == nil {
		if shell, err := splitter.Shell(ctx); err == nil && shell != "" {
			return shell
		}
	}
	if shell := os.Getenv("SHELL"); shell != "" {
		return shell
	}
	return "/bin/sh"
}

// within reports whether dir is path or inside it.
func within(dir, path string) bool {
	return dir == path || strings.HasPrefix(dir, path+string(filepath.Separator))
}

// resolved is path with its symlinks resolved, or cleaned when it cannot be.
func resolved(path string) string {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real
	}
	return filepath.Clean(path)
}

// exists reports whether path is on disk.
func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}
