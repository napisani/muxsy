package worktrees

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"github.com/napisani/muxsy/internal/hook"
	"github.com/napisani/muxsy/internal/layout"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/mux/muxtest"
	"github.com/napisani/muxsy/internal/repoconfig"
	"github.com/napisani/muxsy/internal/store"
	"github.com/napisani/muxsy/internal/vcs"
)

func TestNamesComeFromLinesAndPathsFromTheTemplate(t *testing.T) {
	if got := worktreePath(repoconfig.DefaultDir, "/code/app", "feat"); got != "/code/app__worktrees/feat" {
		t.Fatalf("default=%q", got)
	}
	if got := worktreePath("{repo_name}-trees/{name}", "/code/app", "feat"); got != "/code/app-trees/feat" {
		t.Fatalf("relative=%q", got)
	}
}

func TestCompleteGivesTheAgentAndSetupAPaneEach(t *testing.T) {
	shell := layout.Layout{Panes: []layout.Pane{{Command: "nvim"}}}
	windows, warnings := complete(shell, true, true)
	if len(windows) != 1 || len(windows[0].Panes) != 2 || !windows[0].Panes[1].Agent.Wanted || windows[0].Panes[1].Split != "horizontal" || len(warnings) != 1 {
		t.Fatalf("windows=%+v warnings=%v", windows, warnings)
	}
	if !windows[0].Panes[0].Setup {
		t.Fatal("setup did not go to the first pane that is not the agent's")
	}
	if len(shell.Panes) != 1 {
		t.Fatal("complete changed the layout it was given")
	}
	agentOnly := layout.Layout{Panes: []layout.Pane{{Agent: layout.Agent{Wanted: true}}}}
	windows, _ = complete(agentOnly, true, true)
	if len(windows) != 2 || windows[1].Name != "setup" || !windows[1].Panes[0].Setup {
		t.Fatalf("windows=%+v", windows)
	}
	if windows, _ = complete(agentOnly, true, false); len(windows) != 1 {
		t.Fatalf("no setup needs no setup window: %+v", windows)
	}
}

// caller answers prepare_layout as init.lua would.
type caller struct {
	answer hook.Value
	err    error
}

func (c caller) Call(hook.Callback, hook.Table) (hook.Value, bool, error) {
	return c.answer, c.answer != nil, c.err
}

func TestTheRepoLayoutBeatsInitLuasWhichBeatsTheBuiltIn(t *testing.T) {
	manager := New(Deps{Logger: slog.New(slog.DiscardHandler)})
	initLua := map[string]hook.Value{"panes": []hook.Value{map[string]hook.Value{"command": "nvim"}}}
	repo, err := repoconfig.Parse("", `return { prepare_layout = function(ev)
		local panes = ev.default.panes
		panes[#panes + 1] = { agent = true, split = "horizontal" }
		return { panes = panes }
	end }`)
	if err != nil {
		t.Fatal(err)
	}
	manager.deps.Layouts = caller{answer: initLua}
	chosen, warnings := manager.layout(hook.Table{}, repo)
	if len(chosen.Panes) != 2 || chosen.Panes[0].Command != "nvim" || len(warnings) != 0 {
		t.Fatalf("chosen=%+v warnings=%v", chosen, warnings)
	}
	if chosen, _ = manager.layout(hook.Table{}, repoconfig.Defaults()); len(chosen.Panes) != 1 || chosen.Panes[0].Command != "nvim" {
		t.Fatalf("init.lua's: %+v", chosen)
	}
	broken, err := repoconfig.Parse("", `return { prepare_layout = function() return { panes = {{}, {}} } end }`)
	if err != nil {
		t.Fatal(err)
	}
	chosen, warnings = manager.layout(hook.Table{}, broken)
	if chosen.Panes[0].Command != "nvim" || len(warnings) != 1 {
		t.Fatalf("a broken repo layout: %+v %v", chosen, warnings)
	}
	manager.deps.Layouts = caller{err: errors.New("boom")}
	chosen, warnings = manager.layout(hook.Table{}, repoconfig.Defaults())
	if !chosen.Panes[0].Agent.Wanted || len(warnings) != 1 {
		t.Fatalf("a failing init.lua: %+v %v", chosen, warnings)
	}
}

func manager(t *testing.T, backend *muxtest.Backend) *Manager {
	t.Helper()
	return New(Deps{Worktrees: &memoryWorktrees{}, RepoTrust: &memoryTrust{}, Backend: backend, Logger: slog.New(slog.DiscardHandler)})
}

// memoryWorktrees keeps the records in memory; the database's are tested in
// store/sqlite, which this package cannot import.
type memoryWorktrees struct {
	mu   sync.Mutex
	byID map[string]store.Worktree
}

func (m *memoryWorktrees) All(context.Context) (map[string]store.Worktree, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return maps.Clone(m.byID), nil
}

func (m *memoryWorktrees) Get(_ context.Context, path string) (store.Worktree, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	worktree, ok := m.byID[path]
	return worktree, ok, nil
}

func (m *memoryWorktrees) Put(_ context.Context, path string, worktree store.Worktree) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.byID == nil {
		m.byID = map[string]store.Worktree{}
	}
	m.byID[path] = worktree
	return nil
}

func (m *memoryWorktrees) Update(_ context.Context, path string, change func(*store.Worktree)) (store.Worktree, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	worktree, ok := m.byID[path]
	if !ok {
		return store.Worktree{}, store.ErrNotFound
	}
	change(&worktree)
	m.byID[path] = worktree
	return worktree, nil
}

func (m *memoryWorktrees) Delete(_ context.Context, path string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.byID, path)
	return nil
}

type memoryTrust struct{ byPath map[string]store.Trust }

func (m *memoryTrust) Get(_ context.Context, path string) (store.Trust, bool, error) {
	trust, ok := m.byPath[path]
	return trust, ok, nil
}

func (m *memoryTrust) Put(_ context.Context, path string, trust store.Trust) error {
	if m.byPath == nil {
		m.byPath = map[string]store.Trust{}
	}
	m.byPath[path] = trust
	return nil
}

func storedWorktrees(t *testing.T, m *Manager) map[string]store.Worktree {
	t.Helper()
	all, err := m.deps.Worktrees.All(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return all
}

func TestPanesThatCannotBeReadRuleNoUserOut(t *testing.T) {
	backend := muxtest.New(muxtest.Session("$1", "work"))
	m := manager(t, backend)
	backend.Errs = map[string]error{"paths": errors.New("tmux timed out")}
	if _, err := m.panes(context.Background()); err == nil {
		t.Fatal("an unreadable session counted as using nothing")
	}
	backend.Errs = map[string]error{"paths": mux.ErrSessionGone}
	if panes, err := m.panes(context.Background()); err != nil || len(panes) != 0 {
		t.Fatalf("a session gone in the meantime: panes=%v err=%v", panes, err)
	}
}

func TestASetupWithNoSessionLeftToRunItHasFailedAtStart(t *testing.T) {
	backend := muxtest.New(muxtest.Session("$1", "work"))
	m := manager(t, backend)
	for path, sessions := range map[string][]mux.SessionID{"/w/orphan": {"$9"}, "/w/running": {"$1"}} {
		if err := m.record(context.Background(), path, store.Worktree{Name: filepath.Base(path), State: store.SettingUp, Instance: backend.Instance(), Sessions: sessions}); err != nil {
			t.Fatal(err)
		}
	}
	m.Reconcile(context.Background())
	worktrees := storedWorktrees(t, m)
	if worktrees["/w/orphan"].State != store.SetupFailed || worktrees["/w/running"].State != store.SettingUp {
		t.Fatalf("worktrees=%+v", worktrees)
	}
}

func TestARemovalResumedAtStartKeepsACheckoutASessionUses(t *testing.T) {
	path := t.TempDir()
	backend := muxtest.New(muxtest.Session("$1", "work"))
	backend.Paths = map[mux.SessionID][]string{"$1": {path}}
	m := manager(t, backend)
	worktree := store.Worktree{Name: "feat", State: store.Removing, Instance: backend.Instance(), Origin: store.Made}
	if err := m.record(context.Background(), path, worktree); err != nil {
		t.Fatal(err)
	}
	if err := m.resumeRemoval(context.Background(), Entry{Path: path, Worktree: worktree}); err != nil {
		t.Fatal(err)
	}
	if got := storedWorktrees(t, m)[path]; got.State != store.Kept {
		t.Fatalf("a removal resumed over a live session: %+v", got)
	}
}

func TestASetupIsOrphanedWhenNoSessionIsLeftToRunIt(t *testing.T) {
	backend := muxtest.New(muxtest.Session("$1", "work"))
	m := manager(t, backend)
	for path, worktree := range map[string]store.Worktree{
		"/w/orphan":  {State: store.SettingUp, Sessions: []mux.SessionID{"$9"}},
		"/w/running": {State: store.SettingUp, Sessions: []mux.SessionID{"$1"}},
		"/w/ready":   {State: store.Ready, Sessions: []mux.SessionID{"$9"}},
	} {
		worktree.Name, worktree.Instance = filepath.Base(path), backend.Instance()
		if err := m.record(context.Background(), path, worktree); err != nil {
			t.Fatal(err)
		}
	}
	orphaned, err := m.Orphaned(context.Background())
	if err != nil || len(orphaned) != 1 || orphaned[0].Path != "/w/orphan" {
		t.Fatalf("orphaned=%+v err=%v", orphaned, err)
	}
	if storedWorktrees(t, m)["/w/orphan"].State != store.SettingUp {
		t.Fatal("finding it changed its state")
	}
	unlock := m.lock("")
	defer unlock()
	if orphaned, err := m.Orphaned(context.Background()); err != nil || len(orphaned) != 0 {
		t.Fatalf("a worktree of a repo being changed counted: orphaned=%+v err=%v", orphaned, err)
	}
}

func TestACopyIsRefusedThroughASymlinkInTheCheckout(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "config")); err != nil {
		t.Fatal(err)
	}
	if err := noLinkBetween(root, filepath.Join(root, "config", "app")); err == nil {
		t.Fatal("a directory reached through a symlink was taken")
	}
	if err := noLinkBetween(root, filepath.Join(root, "apps", "web")); err != nil {
		t.Fatalf("a directory still to make: %v", err)
	}
}

func TestReposAreTheNamedDirsAndTheConfiguredCheckoutsUnderRoots(t *testing.T) {
	code := t.TempDir()
	checkout := func(path string, configured bool, linked bool) {
		t.Helper()
		if err := os.MkdirAll(path, 0o755); err != nil {
			t.Fatal(err)
		}
		if linked {
			write(t, filepath.Join(path, ".git"), "gitdir: elsewhere\n")
		} else if err := os.Mkdir(filepath.Join(path, ".git"), 0o755); err != nil {
			t.Fatal(err)
		}
		if configured {
			write(t, filepath.Join(path, repoconfig.FileName), "return {}")
		}
	}
	checkout(filepath.Join(code, "monorepo"), true, false)
	checkout(filepath.Join(code, "loancrate", "loancrate"), true, false)
	checkout(filepath.Join(code, "plain"), false, false)
	checkout(filepath.Join(code, "monorepo__worktrees", "feat"), true, true)
	checkout(filepath.Join(code, "a", "b", "deep"), true, false)
	got := configuredUnder(code)
	slices.Sort(got)
	want := []string{filepath.Join(code, "loancrate", "loancrate"), filepath.Join(code, "monorepo")}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// findOnly is a VCS that knows the repos at its roots and nothing else;
// onFind runs on every lookup.
type findOnly struct {
	vcs.VCS
	roots  []string
	onFind func()
}

func (f findOnly) Kind() vcs.Kind { return "git" }

func (f findOnly) Find(ctx context.Context, dir string) (vcs.Checkout, error) {
	if f.onFind != nil {
		f.onFind()
	}
	if err := ctx.Err(); err != nil {
		return vcs.Checkout{}, err
	}
	if !slices.Contains(f.roots, dir) {
		return vcs.Checkout{}, errors.New("not a repository")
	}
	return vcs.Checkout{Root: dir}, nil
}

func (f findOnly) Identity(context.Context, string) (vcs.Identity, error) { return vcs.Identity{}, nil }

type reposSetting RepoDirs

func (r reposSetting) Setting(name string) (hook.Value, bool) {
	return RepoDirs(r), name == ReposSetting.Name
}

func TestReposAreTheNamedDirsThatAreRepos(t *testing.T) {
	m := manager(t, muxtest.New())
	m.deps.VCS = findOnly{roots: []string{"/code/b", "/code/a"}}
	m.deps.Settings = reposSetting{Dirs: []string{"/code/b", "/code/notes", "/code/a", "/code/a"}}
	repos, err := m.Repos(context.Background())
	if err != nil || len(repos) != 2 || repos[0].Name != "a" || repos[1].Name != "b" {
		t.Fatalf("repos=%+v err=%v", repos, err)
	}
}

func TestAReposScanCutShortFailsWhole(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	m := manager(t, muxtest.New())
	m.deps.VCS = findOnly{roots: []string{"/code/a", "/code/b"}, onFind: cancel}
	m.deps.Settings = reposSetting{Dirs: []string{"/code/a", "/code/b"}}
	if repos, err := m.Repos(ctx); !errors.Is(err, context.Canceled) || repos != nil {
		t.Fatalf("repos=%+v err=%v", repos, err)
	}
}

// lines is a repo at root with lines, its checkouts each on the line in
// checkedOut.
type lines struct {
	findOnly
	lines      []string
	checkedOut map[string]string
}

func (l lines) Line(_ context.Context, dir string) (string, error) { return l.checkedOut[dir], nil }

func (l lines) HasLine(_ context.Context, _, line string) bool { return slices.Contains(l.lines, line) }

// A fork branches from its checkout's line under a line the repo does not
// have: the next free name when it picks, else a refusal, since checking out
// an existing line would not start from the checkout's.
func TestAForkStartsANewLineFromItsCheckoutsLine(t *testing.T) {
	m := manager(t, muxtest.New())
	m.deps.VCS = lines{
		findOnly:   findOnly{roots: []string{"/code/app", "/code/app__worktrees/feat"}},
		lines:      []string{"main", "feat", "web-fork", "web-fork-2"},
		checkedOut: map[string]string{"/code/app__worktrees/feat": "feat"},
	}
	ctx := context.Background()
	start, err := m.ForkStart(ctx, "/code/app__worktrees/feat", "web-fork", true)
	if err != nil || start != (vcs.Start{Kind: vcs.StartNew, Line: "web-fork-3", From: "feat"}) {
		t.Fatalf("start=%+v err=%v", start, err)
	}
	if _, err := m.ForkStart(ctx, "/code/app__worktrees/feat", "web-fork", false); !errors.Is(err, ErrLineTaken) {
		t.Fatalf("a name the repo has: %v", err)
	}
	if start, err := m.ForkStart(ctx, "/code/app__worktrees/feat", "try-redis", false); err != nil || start.Line != "try-redis" || start.From != "feat" {
		t.Fatalf("a free name: start=%+v err=%v", start, err)
	}
	if _, err := m.ForkStart(ctx, "/code/app", "web-fork", true); !errors.Is(err, ErrDetached) {
		t.Fatalf("a checkout on no line: %v", err)
	}
}
