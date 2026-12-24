package worktrees

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"

	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/command"
	"github.com/napisani/muxsy/internal/hook"
	"github.com/napisani/muxsy/internal/layout"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/repoconfig"
	"github.com/napisani/muxsy/internal/store"
)

// reopen answers a create for a worktree that exists: its live session, or
// a new one laid out for it.
func (m *Manager) reopen(ctx context.Context, path string, worktree store.Worktree, cfg *repoconfig.Config, request CreateRequest) (Created, error) {
	if request.Profile == "" {
		request.Profile = worktree.Profile
	}
	profile, err := cfg.Profile(request.Profile)
	if err != nil {
		return Created{}, err
	}
	live, err := m.liveSessions(ctx)
	if err != nil {
		return Created{}, err
	}
	for _, session := range worktree.Sessions {
		if worktree.Instance != m.deps.Backend.Instance() || !live[session] {
			continue
		}
		created := Created{Entry: Entry{Path: path, Worktree: worktree}, Session: session, Reused: true}
		if request.Agent != nil {
			if err := m.agentWindow(ctx, &created, path, worktree, profile, request); err != nil {
				return created, err
			}
		}
		return created, nil
	}
	// Its sessions are all gone, though no removal said so, as when the
	// multiplexer itself killed them.
	worktree.Sessions = nil
	if err := m.update(ctx, path, func(record *store.Worktree) { record.Sessions = nil }); err != nil {
		return Created{}, err
	}
	created, err := m.open(ctx, path, worktree, cfg, profile, request, "open")
	created.Reused = true
	return created, err
}

// agentWindow starts the requested agent in a new window of a worktree's
// live session.
func (m *Manager) agentWindow(ctx context.Context, created *Created, path string, worktree store.Worktree, profile repoconfig.Profile, request CreateRequest) error {
	start := AgentStart{
		AgentRequest: *request.Agent, Session: string(created.Session), Dir: path,
		Worktree: &agents.LaunchWorktree{Path: path, Profile: request.Profile}, Env: env(path, worktree, profile.Env),
	}
	started, warnings, err := m.deps.Agents.Start([]AgentStart{start}, func(launches []Launch) ([]mux.PaneID, error) {
		argv := launches[0].Command
		if awaitsSetup(worktree.State) {
			argv = m.await(path, argv)
		}
		pane, err := m.deps.Backend.Spawn(ctx, mux.SpawnSpec{
			Session: created.Session, Dir: path, Command: argv, Env: launches[0].Env,
		})
		return []mux.PaneID{pane}, err
	})
	created.Warnings = append(created.Warnings, warnings...)
	if err != nil {
		return err
	}
	created.Agent, created.AgentPane, created.Send = started[0].Agent, started[0].Pane, started[0].Send
	return nil
}

// planned is one pane of a layout, ready to start.
type planned struct {
	window int
	pane   layout.Pane
	name   string
	dir    string
	argv   []string
	env    map[string]string
	// start is the agent the pane runs, whose command it gets once launched.
	start *AgentStart
	// setup runs the worktree's setup before the pane's command.
	setup  bool
	paneID mux.PaneID
}

// open lays out a new session for the worktree at path.
func (m *Manager) open(ctx context.Context, path string, worktree store.Worktree, cfg *repoconfig.Config, profile repoconfig.Profile, request CreateRequest, reason string) (Created, error) {
	if request.forkPR > 0 && request.forkPR != worktree.ForkPR {
		worktree.ForkPR, worktree.ForkReviewed = request.forkPR, false
		if err := m.update(ctx, path, func(record *store.Worktree) {
			record.ForkPR, record.ForkReviewed = worktree.ForkPR, false
		}); err != nil {
			return Created{}, err
		}
	}
	created := Created{Entry: Entry{Path: path, Worktree: worktree}}
	var chosen layout.Layout
	var warnings []string
	input := agents.LaunchLayout{Reason: reason}
	if request.Agent != nil {
		input.Requested = request.Agent.Kind
		input.Prompt = request.Agent.Prompt != ""
	}
	reviewPending := worktree.ForkPR > 0 && !worktree.ForkReviewed
	if reviewPending {
		chosen = layout.Layout{Panes: []layout.Pane{{Agent: layout.Agent{Wanted: request.Agent != nil}}}}
		warnings = append(warnings, fmt.Sprintf("pull request %d comes from a fork; automatic layout, setup and copied files wait. Review it, then run `muxsy worktree setup --files %s`", worktree.ForkPR, worktree.Name))
	} else {
		chosen, warnings = m.layout(m.layoutEvent(path, worktree, input), cfg)
	}
	created.Warnings = append(created.Warnings, warnings...)
	settingUp := worktree.State == store.SettingUp && !reviewPending
	windows, fallbacks := complete(chosen, request.Agent != nil, settingUp)
	created.Warnings = append(created.Warnings, fallbacks...)

	// Claimed through the spawn.creating hooks, which see the name, until the
	// session exists.
	name, release, err := m.deps.Names.Claim(ctx, cmp.Or(request.SessionName, worktree.Name))
	if err != nil {
		return created, err
	}
	defer release()
	plan := m.plan(path, worktree, profile, request, input, windows, name, m.userShell(ctx), settingUp)
	var starts []AgentStart
	var agentItems []*planned
	for index := range plan {
		if item := &plan[index]; item.start != nil {
			starts, agentItems = append(starts, *item.start), append(agentItems, item)
		}
	}
	var session mux.SessionID
	var buildErr error
	makePanes := func(launches []Launch) ([]mux.PaneID, error) {
		for index, launch := range launches {
			m.launched(agentItems[index], launch, path, worktree.State)
		}
		session, buildErr = m.build(ctx, name, plan)
		release()
		if buildErr != nil {
			return nil, buildErr
		}
		panes := make([]mux.PaneID, 0, len(agentItems))
		for _, item := range agentItems {
			panes = append(panes, item.paneID)
		}
		return panes, nil
	}
	var started []Started
	if len(starts) == 0 {
		_, err = makePanes(nil)
	} else {
		started, warnings, err = m.deps.Agents.Start(starts, makePanes)
		created.Warnings = append(created.Warnings, warnings...)
	}
	switch {
	case buildErr != nil:
		m.unopened(ctx, path, settingUp, buildErr)
		return created, fmt.Errorf("open a session for %s: %w; the worktree stays", path, buildErr)
	case err != nil:
		m.unopened(ctx, path, settingUp, err)
		return created, &planError{err: err}
	}
	created.Session, created.SessionName = session, name
	if request.Agent != nil && len(started) > 0 {
		created.Agent, created.AgentPane, created.Send = started[0].Agent, started[0].Pane, started[0].Send
	}
	if err := m.update(ctx, path, func(record *store.Worktree) {
		if !slices.Contains(record.Sessions, session) {
			record.Sessions = append(record.Sessions, session)
		}
		record.Instance = m.deps.Backend.Instance()
	}); err != nil {
		created.Warnings = append(created.Warnings, fmt.Sprintf("the session is not linked to its worktree: %v", err))
	}
	if profile.Category != "" && m.deps.Sessions != nil {
		if err := m.deps.Sessions.Categorize(ctx, session, profile.Category); err != nil {
			created.Warnings = append(created.Warnings, fmt.Sprintf("file the session under %s: %v", profile.Category, err))
		}
	}
	record, ok, err := m.deps.Worktrees.Get(ctx, path)
	if err != nil {
		return created, err
	}
	if ok {
		created.Worktree = record
	}
	return created, nil
}

// planError is a session that could not be planned, so nothing of it was
// made: an agent unknown, or vetoed.
type planError struct{ err error }

func (e *planError) Error() string { return e.err.Error() }

func (e *planError) Unwrap() error { return e.err }

// unopened records that a worktree waiting for its setup got no session to
// run it in.
func (m *Manager) unopened(ctx context.Context, path string, settingUp bool, err error) {
	if settingUp {
		m.restoreState(ctx, path, store.SetupFailed, "its session did not open: "+err.Error())
	}
}

func (m *Manager) layoutEvent(path string, worktree store.Worktree, input agents.LaunchLayout) hook.Table {
	ev := hook.Table{
		"host":     m.deps.Host,
		"repo":     hook.Table{"name": worktree.Repo, "root": worktree.RepoRoot},
		"worktree": hook.Table{"name": worktree.Name, "path": path, "line": worktree.Line, "base": worktree.Base},
		"reason":   input.Reason,
	}
	if worktree.Profile != "" {
		ev["profile"] = worktree.Profile
	}
	if input.Requested != "" {
		ev["agent"] = hook.Table{"kind": string(input.Requested), "prompt": input.Prompt}
	}
	return ev
}

var decodeLayout = hook.Decode(func(chosen layout.Layout) (layout.Layout, error) { return chosen, nil })

// layout is the repo's prepare_layout answer, else init.lua's, else the
// built-in one; a failing one is a warning, and the next is used.
func (m *Manager) layout(ev hook.Table, cfg *repoconfig.Config) (layout.Layout, []string) {
	var warnings []string
	var fallback *layout.Layout
	var rawDefault hook.Value
	if m.deps.Layouts != nil {
		raw, ok, err := m.deps.Layouts.Call(layout.PrepareLayout, ev)
		switch {
		case err != nil:
			warnings = append(warnings, fmt.Sprintf("init.lua's prepare_layout failed, so the built-in layout is used: %v", err))
		case ok:
			decoded, err := decodeLayout(raw)
			if err != nil {
				warnings = append(warnings, fmt.Sprintf("init.lua's prepare_layout: %v; the built-in layout is used", hook.Under("layout", err)))
			} else {
				fallback, rawDefault = &decoded, raw
			}
		}
	}
	repoEv := maps.Clone(ev)
	if rawDefault != nil {
		repoEv["default"] = rawDefault
	}
	raw, ok, err := cfg.Layout(repoEv)
	if err == nil && ok {
		var decoded layout.Layout
		if decoded, err = decodeLayout(raw); err == nil {
			return decoded, warnings
		}
	}
	if err != nil {
		warnings = append(warnings, fmt.Sprintf("%s's prepare_layout: %v; the default layout is used", repoconfig.FileName, err))
	}
	if fallback != nil {
		return *fallback, warnings
	}
	return layout.Builtin, warnings
}

// complete gives a layout what the worktree needs that it lacks: a pane for
// the requested agent, and one for setup.
func complete(chosen layout.Layout, agent, settingUp bool) ([]layout.Window, []string) {
	var warnings []string
	windows := slices.Clone(chosen.Normal())
	for index := range windows {
		windows[index].Panes = slices.Clone(windows[index].Panes)
	}
	hasAgent, hasSetup := false, false
	for _, window := range windows {
		for _, pane := range window.Panes {
			hasAgent = hasAgent || pane.Agent.Wanted
			hasSetup = hasSetup || pane.Setup
		}
	}
	if agent && !hasAgent {
		first := &windows[0]
		first.Panes = append(first.Panes, layout.Pane{Agent: layout.Agent{Wanted: true}, Split: "horizontal"})
		warnings = append(warnings, "the layout has no agent pane, so the agent got one beside the last pane")
	}
	if settingUp && !hasSetup {
		placed := false
		for windowIndex := range windows {
			for paneIndex := range windows[windowIndex].Panes {
				if !placed && !windows[windowIndex].Panes[paneIndex].Agent.Wanted {
					windows[windowIndex].Panes[paneIndex].Setup = true
					placed = true
				}
			}
		}
		if !placed {
			windows = append(windows, layout.Window{Name: "setup", Panes: []layout.Pane{{Setup: true}}})
		}
	}
	return windows, warnings
}

// plan works out every pane, starting no process; an agent pane gets its
// command once its agent is launched.
func (m *Manager) plan(path string, worktree store.Worktree, profile repoconfig.Profile, request CreateRequest, input agents.LaunchLayout, windows []layout.Window, session, shell string, settingUp bool) []planned {
	var plan []planned
	prompted := false
	for windowIndex, window := range windows {
		for paneIndex, pane := range window.Panes {
			item := planned{window: windowIndex, pane: pane, name: window.Name, dir: filepath.Join(path, pane.Dir)}
			item.env = env(path, worktree, profile.Env, pane.Env)
			kind := agents.Kind(pane.Agent.Kind)
			if request.Agent != nil {
				kind = request.Agent.Kind
			}
			item.setup = pane.Setup && settingUp
			switch {
			case pane.Agent.Wanted && kind != "" && !m.deps.AgentLaunchDisabled:
				source := &agents.LaunchWorktree{Path: path, Profile: request.Profile}
				if len(pane.Env) > 0 {
					selected := input
					selected.Window, selected.Pane = windowIndex, paneIndex
					source.Layout = &selected
				}
				item.start = &AgentStart{
					AgentRequest: AgentRequest{Kind: kind}, Session: session, Dir: item.dir,
					Worktree: source, Env: item.env,
				}
				// The first agent pane is the requested agent; the others take its
				// tuning, but not its prompt or the conversation it forks.
				switch {
				case request.Agent != nil && !prompted:
					item.start.AgentRequest, prompted = *request.Agent, true
				case request.Agent != nil:
					item.start.Tuning = request.Agent.Tuning
				}
			case pane.Command != "":
				item.argv = m.setupFirst(item, path, shellArgv(shell, pane.Command))
			default:
				item.argv = m.setupFirst(item, path, []string{shell, "-l"})
			}
			plan = append(plan, item)
		}
	}
	return plan
}

func (m *Manager) retryPaneEnv(entry Entry, cfg *repoconfig.Config, input agents.LaunchLayout, kind agents.Kind, dir string) (map[string]string, error) {
	if entry.ForkPR > 0 && !entry.ForkReviewed {
		return nil, errors.New("review the fork before running its layout")
	}
	chosen, warnings := m.layout(m.layoutEvent(entry.Path, entry.Worktree, input), cfg)
	windows := chosen.Normal()
	// complete only appends fallback panes; none of those supplies variables.
	changed := errors.New("the worktree layout no longer identifies the failed agent's environment")
	if len(warnings) > 0 || input.Window < 0 || input.Window >= len(windows) {
		return nil, changed
	}
	panes := windows[input.Window].Panes
	if input.Pane < 0 || input.Pane >= len(panes) {
		return nil, changed
	}
	pane := panes[input.Pane]
	selected := cmp.Or(input.Requested, agents.Kind(pane.Agent.Kind))
	if !pane.Agent.Wanted || selected != kind || filepath.Join(entry.Path, pane.Dir) != dir || len(pane.Env) == 0 {
		return nil, changed
	}
	return pane.Env, nil
}

// launched gives an agent pane its launch's command and env; the agent waits
// for a worktree that is not set up.
func (m *Manager) launched(item *planned, launch Launch, path string, state store.WorktreeState) {
	item.env = launch.Env
	argv := launch.Command
	if awaitsSetup(state) {
		argv = m.await(path, argv)
	}
	item.argv = m.setupFirst(*item, path, argv)
}

// setupFirst runs the worktree's setup before argv in a setup pane.
func (m *Manager) setupFirst(item planned, path string, argv []string) []string {
	if !item.setup {
		return argv
	}
	return append(append(slices.Clone(m.deps.Self), "internal", "worktree-setup", path, "--"), argv...)
}

// shellArgv runs line in shell, which stays once it ends. The shell is
// interactive, as if line were typed, so the user's functions and aliases work.
func shellArgv(shell, line string) []string {
	return []string{shell, "-lic", line + "\nexec " + command.Quote(shell) + " -l"}
}

// awaitsSetup reports whether an agent in a worktree in state must wait for
// its setup: one being set up, or one whose setup failed, where it gets a
// shell saying so instead.
func awaitsSetup(state store.WorktreeState) bool {
	return state == store.SettingUp || state == store.SetupFailed
}

// await runs argv once the worktree at path is set up.
func (m *Manager) await(path string, argv []string) []string {
	return append(append(slices.Clone(m.deps.Self), "internal", "await-worktree", path, "--"), argv...)
}

// A worktree's session starts with no client, at this size, so its split
// panes are wide enough for an agent's screen to read right; the first client
// to show it resizes it.
const (
	detachedWidth  = 200
	detachedHeight = 50
)

// build makes the session plan describes and focuses its pane.
func (m *Manager) build(ctx context.Context, name string, plan []planned) (mux.SessionID, error) {
	sessions, err := mux.SessionsOf(m.deps.Backend)
	if err != nil {
		return "", err
	}
	splitter, err := mux.SplitterOf(m.deps.Backend)
	if err != nil {
		return "", err
	}
	first := plan[0]
	session, _, err := sessions.CreateSession(ctx, mux.SessionSpec{
		Name: name, Window: first.name, Dir: first.dir, Command: first.argv, Env: first.env, Width: detachedWidth, Height: detachedHeight,
	})
	if err != nil {
		return "", err
	}
	fail := func(err error) (mux.SessionID, error) {
		if killErr := sessions.KillSession(ctx, session); killErr != nil {
			return "", errors.Join(err, killErr)
		}
		return "", err
	}
	read, err := m.deps.Backend.Snapshot(ctx)
	if err != nil {
		return fail(err)
	}
	plan[0].paneID, _ = read.FirstPane(session)
	if plan[0].paneID == "" {
		return fail(fmt.Errorf("the new session %s has no pane", session))
	}
	windowStart := 0
	for index := 1; index < len(plan); index++ {
		item := &plan[index]
		if item.window != plan[index-1].window {
			windowStart = index
			item.paneID, err = m.deps.Backend.Spawn(ctx, mux.SpawnSpec{Session: session, Name: item.name, Dir: item.dir, Command: item.argv, Env: item.env})
		} else {
			target := plan[index-1].paneID
			if item.pane.Target > 0 {
				target = plan[windowStart+item.pane.Target-1].paneID
			}
			item.paneID, err = splitter.SplitPane(ctx, target, mux.SplitSpec{
				Horizontal: item.pane.Split == "horizontal", Size: item.pane.Size, Dir: item.dir, Command: item.argv, Env: item.env,
			})
		}
		if err != nil {
			return fail(err)
		}
	}
	for _, item := range plan {
		if item.pane.Focus || item.pane.Zoom {
			if err := splitter.SelectPane(ctx, item.paneID, item.pane.Zoom); err != nil {
				return fail(err)
			}
		}
	}
	return session, nil
}

// liveSessions are the sessions the multiplexer runs.
func (m *Manager) liveSessions(ctx context.Context) (map[mux.SessionID]bool, error) {
	read, err := m.deps.Backend.Snapshot(ctx)
	if err != nil {
		return nil, err
	}
	live := make(map[mux.SessionID]bool)
	for _, session := range read.Sessions {
		live[session.ID] = true
	}
	return live, nil
}
