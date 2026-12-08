package worktrees

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/repoconfig"
	"github.com/napisani/muxsy/internal/store"
	"github.com/napisani/muxsy/internal/vcs"
)

// RemoveRequest names a worktree to remove. Force discards its changes and
// goes on past a failing teardown; Line, when set, overrides the repo's
// line policy.
type RemoveRequest struct {
	Ref   string
	Force bool
	Line  repoconfig.LinePolicy
}

// RemoveResult is what a removal did.
type RemoveResult struct {
	Path string
	// Line is what became of the line; empty when the policy kept it.
	Line           vcs.DeleteOutcome
	ClosedSessions []mux.SessionID
	Warnings       []string
}

// Remove closes the worktree's sessions, tears it down and discards it.
func (m *Manager) Remove(ctx context.Context, request RemoveRequest) (RemoveResult, error) {
	if err := m.requireMutations(); err != nil {
		return RemoveResult{}, err
	}
	entry, err := m.Find(ctx, request.Ref)
	if err != nil {
		return RemoveResult{}, err
	}
	if entry.Origin == store.Supplied {
		return RemoveResult{}, ErrSupplied
	}
	if resolved(entry.Path) == resolved(entry.RepoRoot) {
		return RemoveResult{}, ErrMainCheckout
	}
	unlock := m.lock(entry.RepoRoot)
	defer unlock()
	return m.remove(ctx, entry, request, true)
}

// remove runs the removal from its check for changes. closeSessions is
// false when the last session is already gone.
func (m *Manager) remove(ctx context.Context, entry Entry, request RemoveRequest, closeSessions bool) (RemoveResult, error) {
	result := RemoveResult{Path: entry.Path}
	keep := func(reason string) (RemoveResult, error) {
		m.restoreState(ctx, entry.Path, store.Kept, reason)
		return result, &KeptError{Reason: reason}
	}
	onDisk := exists(entry.Path)
	if onDisk && !request.Force {
		changes, err := m.deps.VCS.Changes(ctx, entry.Path)
		switch {
		case err != nil:
			return keep("cannot tell whether it has changes: " + err.Error())
		case !changes.Clean():
			return keep("it has changes; commit them, or remove it with --force")
		}
	}
	previous := entry.State
	if err := m.setState(ctx, entry.Path, store.Removing, ""); err != nil {
		return result, err
	}
	if closeSessions {
		closed, err := m.closeSessions(ctx, entry)
		result.ClosedSessions = closed
		if err != nil {
			m.restoreState(ctx, entry.Path, previous, entry.Reason)
			return result, err
		}
	}
	return m.discard(ctx, entry, request, result, onDisk)
}

// discard tears the worktree down, removes it and applies the line policy.
func (m *Manager) discard(ctx context.Context, entry Entry, request RemoveRequest, result RemoveResult, onDisk bool) (RemoveResult, error) {
	keep := func(reason string) (RemoveResult, error) {
		// Recovery needs the removing record to know where to look.
		if err := ctx.Err(); err != nil {
			return result, fmt.Errorf("the removal stopped and will be checked again on daemon restart: %w", err)
		}
		m.restoreState(ctx, entry.Path, store.Kept, reason)
		return result, &KeptError{Reason: reason}
	}
	repo, err := m.Repo(ctx, entry.RepoRoot)
	if err != nil {
		return keep(err.Error())
	}
	cfg, cfgErr := repo.config()
	profile := repoconfig.Profile{}
	if cfgErr == nil {
		if profile, err = cfg.Profile(entry.Profile); err != nil {
			profile = repoconfig.Profile{}
			result.Warnings = append(result.Warnings, err.Error())
		}
	}
	// A veto comes before teardown, which would otherwise dismantle a
	// worktree that stays.
	answer := RemovingEvent.Fire(m.deps.Hooks, subject(entry.Path, entry.Worktree))[0]
	result.Warnings = append(result.Warnings, answer.Warnings...)
	if answer.Veto != "" {
		return keep("a worktree.removing hook kept it: " + answer.Veto)
	}
	if onDisk && profile.Teardown.Or(true) {
		switch {
		case cfgErr != nil && !request.Force:
			return keep(fmt.Sprintf("its teardown cannot run: %v", cfgErr))
		case cfgErr != nil:
			result.Warnings = append(result.Warnings, fmt.Sprintf("no teardown ran: %v", cfgErr))
		default:
			for _, line := range cfg.Teardown.Commands {
				output, err := m.shell(ctx, entry.Path, line, env(entry.Path, entry.Worktree, profile.Env))
				if err == nil {
					continue
				}
				reason := fmt.Sprintf("its teardown %q failed: %v%s", line, err, lastLines(output))
				if !request.Force {
					return keep(reason)
				}
				result.Warnings = append(result.Warnings, reason)
			}
		}
	}
	// A checkout already gone still leaves the repository's record of it.
	if err := m.deps.VCS.Remove(ctx, entry.RepoRoot, entry.Path, request.Force, m.stillFree(ctx, entry)); err != nil {
		return keep(err.Error())
	}
	policy := request.Line
	if policy == "" && cfgErr == nil {
		policy = cfg.Worktree.OnRemoveLine
	}
	if entry.Line != "" && policy != "" && policy != repoconfig.Keep {
		outcome, err := m.deps.VCS.DeleteLine(ctx, entry.RepoRoot, entry.Line, policy == repoconfig.DeleteMerged)
		if err != nil {
			result.Warnings = append(result.Warnings, fmt.Sprintf("the line %s stays: %v", entry.Line, err))
		}
		result.Line = outcome
		if outcome == vcs.Unmerged {
			result.Warnings = append(result.Warnings, fmt.Sprintf("the line %s has unmerged work, so it stays", entry.Line))
		}
	}
	if err := m.drop(ctx, entry.Path); err != nil {
		return result, err
	}
	m.deps.Logger.Info("worktree.removed", "path", entry.Path, "line", string(result.Line))
	result.Warnings = append(result.Warnings, RemovedEvent.Fire(m.deps.Hooks, subject(entry.Path, entry.Worktree))[0].Warnings...)
	return result, nil
}

// stillFree refuses to discard the checkout, already moved aside, when a
// session works in it by either path: one may have opened in it while the
// teardown ran, after its sessions were closed.
func (m *Manager) stillFree(ctx context.Context, entry Entry) func(moved string) error {
	return func(moved string) error {
		panes, err := m.panes(ctx)
		if err != nil {
			return fmt.Errorf("cannot tell whether a session uses it: %w", err)
		}
		for _, path := range []string{entry.Path, moved} {
			at := entry
			at.Path = path
			if users := m.users(at, "", panes); len(users) > 0 {
				return fmt.Errorf("the session %s opened in it during the removal", users[0])
			}
		}
		return nil
	}
}

// closeSessions removes every session linked to the worktree or with a
// pane in it.
func (m *Manager) closeSessions(ctx context.Context, entry Entry) ([]mux.SessionID, error) {
	panes, err := m.panes(ctx)
	if err != nil {
		return nil, err
	}
	var closed []mux.SessionID
	for _, session := range m.users(entry, "", panes) {
		// Unlinked first: the session's removal releases the worktrees it is
		// linked to, which would remove this one a second time.
		linked := slices.Contains(entry.Sessions, session)
		if linked {
			if err := m.link(ctx, entry.Path, session, false); err != nil {
				return closed, err
			}
		}
		if err := m.deps.Sessions.Remove(ctx, session); err != nil {
			if linked {
				_ = m.link(ctx, entry.Path, session, true)
			}
			return closed, fmt.Errorf("the session %s stays, so the worktree does: %w", session, err)
		}
		closed = append(closed, session)
	}
	return closed, nil
}

// link links session to the worktree at path, or unlinks it.
func (m *Manager) link(ctx context.Context, path string, session mux.SessionID, on bool) error {
	return m.update(ctx, path, func(record *store.Worktree) {
		record.Sessions = slices.DeleteFunc(record.Sessions, func(id mux.SessionID) bool { return id == session })
		if on {
			record.Sessions = append(record.Sessions, session)
		}
	})
}

// panes are the working directories of every live session's panes, read
// once for a whole pass over the worktrees.
func (m *Manager) panes(ctx context.Context) (map[mux.SessionID][]string, error) {
	read, err := m.deps.Backend.Snapshot(ctx)
	if err != nil {
		return nil, err
	}
	sessions, err := mux.SessionsOf(m.deps.Backend)
	if err != nil {
		return nil, err
	}
	panes := make(map[mux.SessionID][]string)
	for _, session := range read.Sessions {
		if _, seen := panes[session.ID]; seen {
			continue
		}
		paths, err := sessions.PanePaths(ctx, session.ID)
		switch {
		case errors.Is(err, mux.ErrSessionGone):
			// It went in the meantime, so it uses nothing.
			continue
		case err != nil:
			// Users that cannot be read cannot be ruled out.
			return nil, fmt.Errorf("read the panes of session %s: %w", session.ID, err)
		}
		panes[session.ID] = paths
	}
	return panes, nil
}

// users are the live sessions, of panes, linked to the worktree or with a
// pane in it, but not gone.
func (m *Manager) users(entry Entry, gone mux.SessionID, panes map[mux.SessionID][]string) []mux.SessionID {
	path := resolved(entry.Path)
	linked := entry.Instance == m.deps.Backend.Instance()
	var users []mux.SessionID
	for _, session := range slices.Sorted(maps.Keys(panes)) {
		if session == gone {
			continue
		}
		if linked && slices.Contains(entry.Sessions, session) {
			users = append(users, session)
			continue
		}
		for _, dir := range panes[session] {
			if within(resolved(dir), path) {
				users = append(users, session)
				break
			}
		}
	}
	return users
}

// Released removes the worktrees whose last session was gone, unless they
// have changes, in which case they are kept; it reports what it did.
func (m *Manager) Released(ctx context.Context, gone mux.SessionID) []string {
	if m.deps.MutationsDisabled {
		return nil
	}
	var notes []string
	instance := m.deps.Backend.Instance()
	entries, err := m.List(ctx, "")
	if err != nil {
		return []string{fmt.Sprintf("the worktrees could not be read: %v", err)}
	}
	for _, entry := range entries {
		if entry.Instance != instance || !slices.Contains(entry.Sessions, gone) {
			continue
		}
		removed, err := m.release(ctx, entry.Path, entry.RepoRoot, gone)
		switch {
		case err != nil:
			notes = append(notes, fmt.Sprintf("%s stays: %v", entry.Path, err))
		case removed:
			notes = append(notes, fmt.Sprintf("removed the worktree %s", entry.Path))
		}
	}
	return notes
}

// release decides, under the repo's lock so no session can be linked
// meanwhile, whether the worktree at path outlives the session gone, and
// removes it when nothing else uses it. The link to gone goes only once that
// is decided, so a release that cannot decide leaves it for the next.
func (m *Manager) release(ctx context.Context, path, root string, gone mux.SessionID) (bool, error) {
	unlock := m.lock(root)
	defer unlock()
	current, ok, err := m.deps.Worktrees.Get(ctx, path)
	if err != nil {
		return false, err
	}
	if !ok || !slices.Contains(current.Sessions, gone) {
		return false, nil
	}
	panes, err := m.panes(ctx)
	if err != nil {
		return false, err
	}
	entry := Entry{Path: path, Worktree: current}
	users := m.users(entry, gone, panes)
	entry.Sessions = slices.DeleteFunc(slices.Clone(current.Sessions), func(id mux.SessionID) bool { return id == gone })
	if err := m.update(ctx, path, func(record *store.Worktree) { record.Sessions = entry.Sessions }); err != nil {
		return false, err
	}
	switch current.State {
	case store.Removing, store.Creating, store.Merging:
		return false, nil
	}
	if current.Origin == store.Supplied || len(users) > 0 {
		return false, nil
	}
	if _, err := m.remove(ctx, entry, RemoveRequest{}, false); err != nil {
		return false, err
	}
	return true, nil
}

// PruneGone removes the repo's worktrees whose line's upstream was deleted,
// with their lines when merged; ones with changes are kept.
func (m *Manager) PruneGone(ctx context.Context, dir string) (removed, kept []string, err error) {
	if err := m.requireMutations(); err != nil {
		return nil, nil, err
	}
	repo, err := m.Repo(ctx, dir)
	if err != nil {
		return nil, nil, err
	}
	gone, err := m.deps.VCS.Gone(ctx, repo.Root)
	if err != nil {
		return nil, nil, err
	}
	entries, err := m.List(ctx, "")
	if err != nil {
		return nil, nil, err
	}
	for _, entry := range entries {
		if entry.RepoRoot != repo.Root || entry.Origin == store.Supplied || !slices.Contains(gone, entry.Line) {
			continue
		}
		unlock := m.lock(repo.Root)
		_, err := m.remove(ctx, entry, RemoveRequest{Line: repoconfig.DeleteMerged}, true)
		unlock()
		if err != nil {
			kept = append(kept, entry.Path+" ("+err.Error()+")")
		} else {
			removed = append(removed, entry.Path)
		}
	}
	return removed, kept, nil
}

// Adopt records worktrees made elsewhere as muxsy's: the one holding dir,
// or with all every linked worktree of dir's repo muxsy does not know.
func (m *Manager) Adopt(ctx context.Context, dir string, all bool) ([]Entry, error) {
	if err := m.requireMutations(); err != nil {
		return nil, err
	}
	repo, err := m.Repo(ctx, dir)
	if err != nil {
		return nil, err
	}
	checkout, err := m.deps.VCS.Find(ctx, dir)
	if err != nil {
		return nil, err
	}
	if !all && checkout.Worktree == "" {
		return nil, fmt.Errorf("%s is in the repo's main checkout; name a worktree, or adopt them all", dir)
	}
	onDisk, err := m.deps.VCS.List(ctx, repo.Root)
	if err != nil {
		return nil, err
	}
	known, err := m.deps.Worktrees.All(ctx)
	if err != nil {
		return nil, err
	}
	panes, err := m.panes(ctx)
	if err != nil {
		return nil, err
	}
	var adopted []Entry
	for _, entry := range onDisk {
		_, recorded := known[entry.Path]
		if entry.Main || recorded || (!all && resolved(entry.Path) != resolved(checkout.Worktree)) {
			continue
		}
		worktree := store.Worktree{
			Repo: repo.Name, RepoRoot: repo.Root, Name: filepath.Base(entry.Path), Line: entry.Line,
			Origin: store.Adopted, State: store.Ready, Instance: m.deps.Backend.Instance(),
		}
		worktree.Sessions = m.users(Entry{Path: entry.Path, Worktree: worktree}, "", panes)
		if err := m.record(ctx, entry.Path, worktree); err != nil {
			return adopted, err
		}
		adopted = append(adopted, Entry{Path: entry.Path, Worktree: worktree})
	}
	return adopted, nil
}

// SetupPlan is a worktree's setup, for a terminal to run.
type SetupPlan struct {
	Path     string
	Commands []string
	Env      map[string]string
	Warnings []string
}

// Setup marks the worktree as setting up, copies its files again when
// files, and returns its setup commands.
func (m *Manager) Setup(ctx context.Context, ref string, files bool) (SetupPlan, error) {
	if err := m.requireMutations(); err != nil {
		return SetupPlan{}, err
	}
	entry, err := m.Find(ctx, ref)
	if err != nil {
		return SetupPlan{}, err
	}
	if entry.Origin == store.Supplied {
		return SetupPlan{}, ErrSupplied
	}
	repo, err := m.Repo(ctx, entry.RepoRoot)
	if err != nil {
		return SetupPlan{}, err
	}
	cfg, err := repo.config()
	if err != nil {
		return SetupPlan{}, err
	}
	profile, err := cfg.Profile(entry.Profile)
	if err != nil {
		return SetupPlan{}, err
	}
	plan := SetupPlan{Path: entry.Path, Env: env(entry.Path, entry.Worktree, profile.Env)}
	if files {
		if plan.Warnings, err = m.provision(ctx, entry.RepoRoot, entry.Path, cfg.Files); err != nil {
			return plan, err
		}
	}
	if profile.Setup.Or(true) {
		plan.Commands = cfg.Setup.Commands
	}
	if len(plan.Commands) > 0 || entry.ForkPR > 0 {
		err = m.update(ctx, entry.Path, func(record *store.Worktree) {
			if record.ForkPR == entry.ForkPR && entry.ForkPR > 0 {
				record.ForkReviewed = true
			}
			if len(plan.Commands) > 0 {
				record.State, record.Reason = store.SettingUp, ""
			}
		})
	}
	return plan, err
}

// SetupDone records the end of a worktree's setup: failure says why it
// failed, and is empty when it succeeded.
func (m *Manager) SetupDone(ctx context.Context, ref, failure string) error {
	if err := m.requireMutations(); err != nil {
		return err
	}
	entry, err := m.Find(ctx, ref)
	if err != nil {
		return err
	}
	if failure != "" {
		return m.setState(ctx, entry.Path, store.SetupFailed, failure)
	}
	return m.setState(ctx, entry.Path, store.Ready, "")
}

// SuspendRemovals keeps pending checkouts for explicit cleanup after a
// startup that disabled management.
func (m *Manager) SuspendRemovals(ctx context.Context) error {
	entries, err := m.List(ctx, "")
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.State == store.Removing {
			if err := m.setState(ctx, entry.Path, store.Kept, "worktree management was disabled; request removal again"); err != nil {
				return err
			}
		}
	}
	return nil
}

// Reconcile settles what a stopped daemon left half done: a creation is
// rolled forward to a failed setup when its checkout exists, else dropped; a
// setup with no live session left to run it has failed; a removal resumes
// only when no live session uses the checkout.
func (m *Manager) Reconcile(ctx context.Context) {
	if m.deps.MutationsDisabled {
		return
	}
	entries, err := m.List(ctx, "")
	if err != nil {
		m.deps.Logger.Warn("worktree.reconcile", "err", err.Error())
		return
	}
	panes, panesErr := m.panes(ctx)
	for _, entry := range entries {
		switch entry.State {
		case store.SettingUp:
			// Its setup pane may still run, and report, across the restart.
			if panesErr == nil && m.orphaned(entry, panes) {
				m.restoreState(ctx, entry.Path, store.SetupFailed, "its session went before setup finished; run `muxsy worktree setup`")
			}
		case store.Creating:
			if exists(entry.Path) {
				m.restoreState(ctx, entry.Path, store.SetupFailed, "interrupted while it was made; run `muxsy worktree setup --files`")
			} else {
				_ = m.drop(ctx, entry.Path)
			}
		case store.Merging:
			m.restoreState(ctx, entry.Path, store.Ready, "")
		case store.Removing:
			go func() {
				if err := m.resumeRemoval(ctx, entry); err != nil {
					m.deps.Logger.Warn("worktree.reconcile", "path", entry.Path, "err", err.Error())
				}
			}()
		}
	}
}

func (m *Manager) resumeRemoval(ctx context.Context, entry Entry) error {
	unlock := m.lock(entry.RepoRoot)
	defer unlock()
	current, ok, err := m.deps.Worktrees.Get(ctx, entry.Path)
	if err != nil || !ok || current.State != store.Removing {
		return err
	}
	entry.Worktree = current
	panes, err := m.panes(ctx)
	if err != nil {
		return m.setState(ctx, entry.Path, store.Kept, "cannot tell whether a session uses it: "+err.Error())
	}
	if len(m.users(entry, "", panes)) > 0 {
		return m.setState(ctx, entry.Path, store.Kept, "a live session uses it; request removal again to close it")
	}
	// The stored state does not say which line policy the caller chose.
	_, err = m.discard(ctx, entry, RemoveRequest{Line: repoconfig.Keep}, RemoveResult{Path: entry.Path}, exists(entry.Path))
	return err
}

// Orphaned are the worktrees being set up with no live session left to run
// their setup, which only `muxsy worktree setup` finishes. A repo whose
// worktrees are being changed is passed over: a creation records its setup
// before it opens the session.
func (m *Manager) Orphaned(ctx context.Context) ([]Entry, error) {
	var orphaned []Entry
	listing, err := m.List(ctx, "")
	if err != nil {
		return nil, err
	}
	for _, listed := range listing {
		if listed.State != store.SettingUp {
			continue
		}
		unlock, ok := m.tryLock(listed.RepoRoot)
		if !ok {
			continue
		}
		worktree, found, err := m.deps.Worktrees.Get(ctx, listed.Path)
		var panes map[mux.SessionID][]string
		if err == nil {
			panes, err = m.panes(ctx)
		}
		unlock()
		if err != nil {
			return nil, err
		}
		entry := Entry{Path: listed.Path, Worktree: worktree}
		if found && worktree.State == store.SettingUp && m.orphaned(entry, panes) {
			orphaned = append(orphaned, entry)
		}
	}
	return orphaned, nil
}

func (m *Manager) orphaned(entry Entry, panes map[mux.SessionID][]string) bool {
	return len(m.users(entry, "", panes)) == 0
}

// lastLines are the end of a command's output, to say why it failed.
func lastLines(output string) string {
	lines := strings.Split(strings.TrimSpace(output), "\n")
	if len(lines) == 1 && lines[0] == "" {
		return ""
	}
	return ": " + strings.Join(lines[max(0, len(lines)-5):], " / ")
}

// Link records that session uses the worktree at path, so removing it
// releases the worktree.
func (m *Manager) Link(ctx context.Context, path string, session mux.SessionID) error {
	if err := m.requireMutations(); err != nil {
		return err
	}
	return m.link(ctx, path, session, true)
}
