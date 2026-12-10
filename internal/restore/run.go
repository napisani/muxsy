package restore

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/worktrees"
)

// ErrNoSnapshot reports that no layout is pinned: the multiplexer has not
// restarted since muxsy saved one, or a restore was discarded.
var ErrNoSnapshot = errors.New("no saved layout is pinned: the multiplexer has not restarted, or the last one was discarded")

// Report is what a restore did, or with a dry run would do.
type Report struct {
	// Source is when the snapshot it used was taken.
	Source time.Time
	// Restored are the sessions made, and Skipped the saved ones whose name
	// is live.
	Restored, Skipped []string
	Started           []Started
	// Fallbacks are panes left as a shell though their program was listed.
	Fallbacks []Fallback
	Failed    []Failure
	Warnings  []string
}

// Started is a program or agent started again; Agent is the new agent's id,
// empty for a program and for a dry run.
type Started struct{ Session, Program, Agent string }

// Fallback is a pane left as a shell, and why.
type Fallback struct{ Session, Window, Program, Reason string }

// Failure is a session restore could not make.
type Failure struct{ Session, Err string }

// Deps are what a restore works with.
type Deps struct {
	Backend   mux.Backend
	Snapshots Snapshots
	// Launcher starts agents; nil starts none.
	Launcher worktrees.Launcher
	Agents   agents.Programs
	// Resolve checks a pinned conversation against the owning host's records.
	Resolve func(context.Context, SavedAgent) (agents.Conversation, error)
	// Programs are init.lua's restore.programs.
	Programs func() map[string]Program
	// Settle applies a saved session's settings to the session made for it.
	Settle func(ctx context.Context, id mux.SessionID, saved SavedSession) error
	Logger *slog.Logger
}

// action is what a restore does with one saved pane. The zero action leaves a
// shell in the pane's directory.
type action struct {
	// agent is the agent to start, on resume.
	agent  agents.Kind
	resume agents.Conversation
	// command is typed into the pane's shell.
	command string
}

type Options struct {
	DryRun, LayoutOnly bool
}

type conversationKey struct {
	kind agents.Kind
	id   string
}

// Run rebuilds the sessions of the pinned snapshot that are not live, or with
// dry only reports what it would do (ADR 0022).
func (d Deps) Run(ctx context.Context, options Options) (Report, error) {
	sessions, err := mux.SessionsOf(d.Backend)
	if err != nil {
		return Report{}, err
	}
	splitter, err := mux.SplitterOf(d.Backend)
	if err != nil {
		return Report{}, err
	}
	saved, ok, err := d.Snapshots.Previous(ctx)
	if err != nil {
		return Report{}, err
	}
	if !ok {
		return Report{}, ErrNoSnapshot
	}
	live, err := d.Backend.Snapshot(ctx)
	if err != nil {
		return Report{}, err
	}
	taken := make(map[string]bool, len(live.Sessions))
	for _, session := range live.Sessions {
		taken[session.Name] = true
	}
	report := Report{Source: saved.TakenAt}
	if options.LayoutOnly {
		d.Programs = nil
	}
	builder := builder{Deps: d, sessions: sessions, splitter: splitter, claimed: make(map[conversationKey]string)}
	for _, session := range saved.Sessions {
		if taken[session.Name] {
			report.Skipped = append(report.Skipped, session.Name)
			continue
		}
		if !valid(session) {
			report.Failed = append(report.Failed, Failure{Session: session.Name, Err: "its saved layout is damaged"})
			continue
		}
		started, err := builder.session(ctx, session, options.DryRun, &report)
		if err != nil {
			report.Failed = append(report.Failed, Failure{Session: session.Name, Err: err.Error()})
			continue
		}
		report.Restored = append(report.Restored, session.Name)
		report.Started = append(report.Started, started...)
	}
	return report, nil
}

func valid(session SavedSession) bool {
	return len(session.Windows) > 0 && !slices.ContainsFunc(session.Windows, func(window SavedWindow) bool { return !window.Layout.Valid() })
}

// Plan one window at a time so a later window can use a conversation a launcher refused.
func (b builder) plan(ctx context.Context, session string, window SavedWindow, report *Report) map[*SavedPane]action {
	if b.Programs == nil {
		return nil
	}
	configured := b.Programs()
	actions := make(map[*SavedPane]action)
	for _, pane := range window.Layout.Panes() {
		if pane.Agent != nil {
			// A tracked agent follows its own rule, not its process name's.
			kind := pane.Agent.Kind
			if program := configured[string(kind)]; program.Resume {
				conversation, reason := b.resolvePane(ctx, session, *pane.Agent)
				if reason != "" {
					report.Fallbacks = append(report.Fallbacks, Fallback{Session: session, Window: window.Name, Program: string(kind), Reason: reason})
					continue
				}
				actions[pane] = action{agent: kind, resume: conversation}
			}
			continue
		}
		if program := configured[pane.Program]; program.Command != "" {
			actions[pane] = action{command: program.Command}
		}
	}
	return actions
}

func (b builder) resolvePane(ctx context.Context, session string, saved SavedAgent) (agents.Conversation, string) {
	conversation := agents.Conversation{ID: saved.Conversation, Transcript: saved.Transcript}
	if b.Resolve != nil {
		var err error
		conversation, err = b.Resolve(ctx, saved)
		if err != nil {
			return agents.Conversation{}, err.Error()
		}
	}
	if reason := b.cannotResume(saved.Kind, conversation); reason != "" {
		return agents.Conversation{}, reason
	}
	key := conversationKey{kind: saved.Kind, id: conversation.ID}
	if _, taken := b.claimed[key]; taken {
		return agents.Conversation{}, "another pane already claims this conversation"
	}
	b.claimed[key] = session
	return conversation, ""
}

// cannotResume says why an agent cannot be started on a conversation, or is
// empty when it can.
func (d Deps) cannotResume(kind agents.Kind, conversation agents.Conversation) string {
	switch program, known := d.Agents[kind]; {
	case d.Launcher == nil:
		return "this daemon starts no agents"
	case !known || !agents.CanResume(program, conversation):
		return "muxsy knows no conversation of it to resume"
	}
	if conversation.ID == "" || !filepath.IsAbs(conversation.Transcript) {
		return "no exact conversation and session file are known"
	}
	if info, err := os.Stat(conversation.Transcript); err != nil || !info.Mode().IsRegular() {
		return "its session file is gone"
	}
	return ""
}

func plannedStarts(session string, window SavedWindow, actions map[*SavedPane]action) []Started {
	var started []Started
	for _, pane := range window.Layout.Panes() {
		switch act := actions[pane]; {
		case act.agent != "":
			started = append(started, Started{Session: session, Program: string(act.agent)})
		case act.command != "":
			started = append(started, Started{Session: session, Program: pane.Program})
		}
	}
	return started
}

// builder makes the sessions of a restore.
type builder struct {
	Deps
	sessions mux.Sessions
	splitter mux.Splitter
	claimed  map[conversationKey]string
}

// session makes one saved session. A session it cannot finish is killed, so
// a second restore makes it whole.
func (b builder) session(ctx context.Context, saved SavedSession, dry bool, report *Report) (started []Started, err error) {
	var id mux.SessionID
	defer func() {
		if err == nil {
			return
		}
		if id == "" {
			// A create error may have lost the reply, not the session.
			live, readErr := b.Backend.Snapshot(ctx)
			if readErr != nil || slices.ContainsFunc(live.Sessions, func(s mux.Session) bool { return s.Name == saved.Name }) {
				return
			}
		} else {
			if killErr := b.sessions.KillSession(context.WithoutCancel(ctx), id); killErr != nil {
				err = fmt.Errorf("%w; the half-made session %s still runs: %v", err, id, killErr)
				return
			}
		}
		for key, owner := range b.claimed {
			if owner == saved.Name {
				delete(b.claimed, key)
			}
		}
	}()
	panes := make(map[*SavedPane]mux.PaneID)
	commands := make(map[*SavedPane]string)
	for index, window := range saved.Windows {
		actions := b.plan(ctx, saved.Name, window, report)
		if dry {
			started = append(started, plannedStarts(saved.Name, window, actions)...)
			continue
		}
		for pane, act := range actions {
			if act.command != "" {
				commands[pane] = act.command
			}
		}
		made := func(launched map[*SavedPane]worktrees.Launch) error {
			root, err := b.window(ctx, saved, index, window, launched, &id)
			if err != nil {
				return err
			}
			return b.lay(ctx, window.Layout, root, launched, panes)
		}
		agentPanes, starts := agentStarts(saved, window, actions)
		built := false
		launched := make(map[*SavedPane]worktrees.Launch)
		if len(starts) > 0 {
			result, warnings, err := b.Launcher.Start(starts, func(launches []worktrees.Launch) ([]mux.PaneID, error) {
				built = true
				for position, pane := range agentPanes {
					launched[pane] = launches[position]
				}
				if err := made(launched); err != nil {
					return nil, err
				}
				ids := make([]mux.PaneID, len(agentPanes))
				for position, pane := range agentPanes {
					ids[position] = panes[pane]
				}
				return ids, nil
			})
			report.Warnings = append(report.Warnings, warnings...)
			switch {
			case err != nil && built:
				return nil, err
			case err != nil:
				// Nothing was made: the window comes back with shells.
				for _, pane := range agentPanes {
					report.Fallbacks = append(report.Fallbacks, Fallback{Session: saved.Name, Window: window.Name, Program: string(actions[pane].agent), Reason: err.Error()})
					act := actions[pane]
					delete(b.claimed, conversationKey{kind: act.agent, id: act.resume.ID})
				}
				clear(launched)
			default:
				for position, start := range result {
					started = append(started, Started{Session: saved.Name, Program: string(starts[position].Kind), Agent: start.Agent})
				}
			}
		}
		if !built {
			if err := made(launched); err != nil {
				return nil, err
			}
		}
	}
	if dry {
		return started, nil
	}
	for _, window := range saved.Windows {
		for _, pane := range window.Layout.Panes() {
			command := commands[pane]
			if command == "" {
				continue
			}
			if err := b.Backend.Type(ctx, panes[pane], command); err != nil {
				report.Warnings = append(report.Warnings, fmt.Sprintf("%s: type %q: %v", saved.Name, command, err))
				continue
			}
			if err := b.Backend.Submit(ctx, panes[pane]); err != nil {
				report.Warnings = append(report.Warnings, fmt.Sprintf("%s: run %q: %v", saved.Name, command, err))
				continue
			}
			started = append(started, Started{Session: saved.Name, Program: pane.Program})
		}
	}
	b.focus(ctx, saved, panes, report)
	if b.Settle != nil {
		if err := b.Settle(ctx, id, saved); err != nil {
			report.Warnings = append(report.Warnings, fmt.Sprintf("%s: restore its settings: %v", saved.Name, err))
		}
	}
	return started, nil
}

// agentStarts are the panes of window that start an agent, in layout order,
// and the starts for them.
func agentStarts(saved SavedSession, window SavedWindow, actions map[*SavedPane]action) ([]*SavedPane, []worktrees.AgentStart) {
	var panes []*SavedPane
	var starts []worktrees.AgentStart
	for _, pane := range window.Layout.Panes() {
		act := actions[pane]
		if act.agent == "" {
			continue
		}
		resume := act.resume
		panes = append(panes, pane)
		starts = append(starts, worktrees.AgentStart{AgentRequest: worktrees.AgentRequest{Kind: act.agent}, Session: saved.Name, Dir: pane.Dir, Resume: &resume})
	}
	return panes, starts
}

// window makes the window's first pane: the session itself for the first
// window, else a window of it. id is the session's, set once it exists.
func (b builder) window(ctx context.Context, saved SavedSession, index int, window SavedWindow, launched map[*SavedPane]worktrees.Launch, id *mux.SessionID) (mux.PaneID, error) {
	first := firstPane(window.Layout)
	dir, command, env := b.spec(first, launched)
	if index > 0 {
		return b.Backend.Spawn(ctx, mux.SpawnSpec{Session: *id, Name: window.Name, Dir: dir, Command: command, Env: env})
	}
	width, height := saved.size()
	made, _, err := b.sessions.CreateSession(ctx, mux.SessionSpec{Name: saved.Name, Window: window.Name, Dir: dir, Command: command, Env: env, Width: width, Height: height})
	if err != nil {
		return "", fmt.Errorf("make session %q: %w", saved.Name, err)
	}
	*id = made
	snapshot, err := b.Backend.Snapshot(ctx)
	if err != nil {
		return "", err
	}
	if pane, ok := snapshot.FirstPane(made); ok {
		return pane, nil
	}
	return "", fmt.Errorf("the session %q made has no pane", saved.Name)
}

// lay makes the panes of node, whose first pane is already there, by
// splitting; panes records the pane made for each saved one.
func (b builder) lay(ctx context.Context, node PaneNode, pane mux.PaneID, launched map[*SavedPane]worktrees.Launch, panes map[*SavedPane]mux.PaneID) error {
	if node.Pane != nil {
		panes[node.Pane] = pane
		return nil
	}
	dir, command, env := b.spec(firstPane(*node.Second), launched)
	second, err := b.splitter.SplitPane(ctx, pane, mux.SplitSpec{Horizontal: node.Horizontal, Size: node.Percent, Dir: dir, Command: command, Env: env})
	if err != nil {
		return err
	}
	if err := b.lay(ctx, *node.First, pane, launched, panes); err != nil {
		return err
	}
	return b.lay(ctx, *node.Second, second, launched, panes)
}

// spec is where and how the pane for saved starts: its directory when it is
// still there, and an agent's command when it starts one.
func (b builder) spec(saved *SavedPane, launched map[*SavedPane]worktrees.Launch) (dir string, command []string, env map[string]string) {
	if info, err := os.Stat(saved.Dir); err == nil && info.IsDir() {
		dir = saved.Dir
	}
	if launch, ok := launched[saved]; ok {
		return dir, launch.Command, launch.Env
	}
	return dir, nil, nil
}

// focus selects each window's saved active pane, the saved active window's
// last, so the session shows what it showed.
func (b builder) focus(ctx context.Context, saved SavedSession, panes map[*SavedPane]mux.PaneID, report *Report) {
	order := slices.Clone(saved.Windows)
	slices.SortStableFunc(order, func(a, b SavedWindow) int {
		switch {
		case a.Active == b.Active:
			return 0
		case a.Active:
			return 1
		}
		return -1
	})
	for _, window := range order {
		pane := activePane(window.Layout)
		if err := b.splitter.SelectPane(ctx, panes[pane], false); err != nil {
			report.Warnings = append(report.Warnings, fmt.Sprintf("%s: select a pane: %v", saved.Name, err))
		}
	}
}

func activePane(node PaneNode) *SavedPane {
	for _, pane := range node.Panes() {
		if pane.Active {
			return pane
		}
	}
	return firstPane(node)
}

// firstPane is the pane that stays where a split began.
func firstPane(node PaneNode) *SavedPane {
	for node.Pane == nil && node.First != nil {
		node = *node.First
	}
	return node.Pane
}
