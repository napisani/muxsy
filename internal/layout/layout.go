// Package layout declares a worktree session's windows and panes, as
// prepare_layout answers them from init.lua or a repo's .muxsy.lua, and checks
// one before muxsy builds it.
package layout

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/napisani/muxsy/internal/hook"
)

// PrepareLayout is the callback that answers a worktree session's Layout:
// init.lua's is the default, and a repo's file overrides it.
var PrepareLayout = hook.NewCallback[Event, Layout]("prepare_layout")

// Event is what prepare_layout's ev holds; muxsy builds it as a hook.Table.
type Event struct {
	Host     string        `lua:"host"`
	Repo     RepoEvent     `lua:"repo"`
	Worktree WorktreeEvent `lua:"worktree"`
	Profile  string        `lua:"profile,optional"`
	Agent    AgentEvent    `lua:"agent,optional"`
	// Reason is "create" for a new worktree, "open" for one reopened.
	Reason string `lua:"reason,enum=create|open"`
	// Default is init.lua's answer, given to a repo's prepare_layout only.
	Default Layout `lua:"default,optional"`
}

type RepoEvent struct {
	Name string `lua:"name"`
	Root string `lua:"root"`
}

type WorktreeEvent struct {
	Name string `lua:"name"`
	Path string `lua:"path"`
	Line string `lua:"line,optional"`
	Base string `lua:"base,optional"`
}

// AgentEvent is the agent asked for, if any, and whether it has a prompt.
type AgentEvent struct {
	Kind   string `lua:"kind"`
	Prompt bool   `lua:"prompt"`
}

// Layout is a session's panes in one window, or its windows.
type Layout struct {
	Panes   []Pane   `lua:"panes,optional"`
	Windows []Window `lua:"windows,optional"`
}

type Window struct {
	Name  string `lua:"name,optional"`
	Panes []Pane `lua:"panes"`
}

// Pane is one pane: a command, the agent, or a login shell.
type Pane struct {
	// Command runs in the user's interactive shell, as if typed, which stays
	// when it ends.
	Command string `lua:"command,optional"`
	Agent   Agent  `lua:"agent,optional"`
	// Split is how the pane divides its target: horizontal puts them side by
	// side. Every pane but a window's first has one.
	Split string `lua:"split,optional,enum=horizontal|vertical"`
	// Target is the number, from 1, of the earlier pane of its window to
	// split; zero is the pane before it.
	Target int `lua:"target,optional"`
	// Size is the percent of the target's width or height the pane takes.
	Size  int  `lua:"size,optional"`
	Focus bool `lua:"focus,optional"`
	Zoom  bool `lua:"zoom,optional"`
	// Setup runs the repo's setup commands here before the pane's own.
	Setup bool `lua:"setup,optional"`
	// Dir is where the pane starts, relative to the worktree.
	Dir string            `lua:"dir,optional"`
	Env map[string]string `lua:"env,optional"`
}

// Agent is true for the requested agent, or the kind of agent to start when
// none was requested.
type Agent struct {
	Wanted bool
	Kind   string
}

func (a *Agent) FromBool(wanted bool) { a.Wanted = wanted }

func (a *Agent) FromString(kind string) { a.Wanted, a.Kind = true, kind }

// Builtin is the layout without a prepare_layout: one pane for the agent,
// where setup runs first.
var Builtin = Layout{Panes: []Pane{{Agent: Agent{Wanted: true}, Focus: true, Setup: true}}}

// Normal is the layout as its windows.
func (l Layout) Normal() []Window {
	if len(l.Panes) > 0 {
		return []Window{{Panes: l.Panes}}
	}
	return l.Windows
}

// MaxPanes bounds a window, which a terminal could not split much further.
const MaxPanes = 8

// The rules a Layout's shape cannot express, which Validate names.
var (
	ErrPanesOrWindows  = errors.New("set panes or windows, not both and not neither")
	ErrPaneCount       = fmt.Errorf("a window has 1 to %d panes", MaxPanes)
	ErrFirstPaneSplit  = errors.New("a window's first pane splits nothing, so it has no split, target or size")
	ErrSplitRequired   = errors.New("split is required after a window's first pane")
	ErrTarget          = errors.New("target is not an earlier pane of the window")
	ErrSize            = errors.New("size is a percent from 1 to 99")
	ErrAgentAndCommand = errors.New("a pane runs the agent or a command, not both")
	ErrOutsideWorktree = errors.New("dir leaves the worktree")
	ErrTwoFocused      = errors.New("only one pane may have focus or zoom")
	ErrTwoSetupPanes   = errors.New("only one pane may run setup")
)

func (l *Layout) Validate() error {
	if (len(l.Panes) == 0) == (len(l.Windows) == 0) {
		return ErrPanesOrWindows
	}
	focus, setup := 0, 0
	for windowIndex, window := range l.Normal() {
		where := func(paneIndex int) string {
			if len(l.Panes) > 0 {
				return fmt.Sprintf("panes[%d]", paneIndex+1)
			}
			return fmt.Sprintf("windows[%d].panes[%d]", windowIndex+1, paneIndex+1)
		}
		if len(window.Panes) == 0 || len(window.Panes) > MaxPanes {
			return fmt.Errorf("windows[%d] has %d panes: %w", windowIndex+1, len(window.Panes), ErrPaneCount)
		}
		for paneIndex, pane := range window.Panes {
			if err := pane.check(paneIndex); err != nil {
				return fmt.Errorf("%s: %w", where(paneIndex), err)
			}
			if pane.Focus || pane.Zoom {
				focus++
			}
			if pane.Setup {
				setup++
			}
		}
	}
	if focus > 1 {
		return ErrTwoFocused
	}
	if setup > 1 {
		return ErrTwoSetupPanes
	}
	return nil
}

func (p Pane) check(index int) error {
	switch {
	case index == 0 && (p.Split != "" || p.Target != 0 || p.Size != 0):
		return ErrFirstPaneSplit
	case index > 0 && p.Split == "":
		return ErrSplitRequired
	case p.Target < 0 || p.Target > index:
		return fmt.Errorf("%w: %d", ErrTarget, p.Target)
	case p.Size < 0 || p.Size > 99:
		return ErrSize
	case p.Agent.Wanted && p.Command != "":
		return ErrAgentAndCommand
	case p.Dir != "" && !Within(p.Dir):
		return fmt.Errorf("%w: %q", ErrOutsideWorktree, p.Dir)
	}
	return nil
}

// Within reports whether the relative path rel stays inside its root.
func Within(rel string) bool {
	if filepath.IsAbs(rel) {
		return false
	}
	clean := filepath.Clean(rel)
	return clean != ".." && !strings.HasPrefix(clean, ".."+string(filepath.Separator))
}
