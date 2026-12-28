package restore

import (
	"time"

	"github.com/napisani/muxsy/internal/mux"
)

// Settings are the session settings a snapshot keeps.
type Settings struct {
	Category, RemoveBlocked string
	Labels                  map[string]string
}

// Capture reads a multiplexer's sessions into a Saved. settings and agentIn
// say what the daemon knows beyond the topology: a session's settings, and
// the agent tracked in a pane.
func Capture(topology mux.Topology, boot string, now time.Time, settings func(mux.SessionID) Settings, agentIn func(mux.PaneID) *SavedAgent) Saved {
	saved := Saved{Version: Version, TakenAt: now.UTC(), BootID: boot}
	for _, found := range topology.Sessions {
		keep := settings(found.ID)
		session := SavedSession{Name: found.Name, Category: keep.Category, RemoveBlocked: keep.RemoveBlocked, Labels: keep.Labels}
		for _, window := range found.Windows {
			panes := make(map[mux.PaneID]mux.Pane, len(window.Panes))
			for _, pane := range window.Panes {
				panes[pane.ID] = pane
			}
			session.Windows = append(session.Windows, SavedWindow{
				Name: window.Name, Active: window.Active, Width: window.Size.Width, Height: window.Size.Height,
				Layout: paneNode(window.Layout(), panes, agentIn),
			})
		}
		saved.Sessions = append(saved.Sessions, session)
	}
	return saved
}

// paneNode is layout with each of its panes' facts, as a snapshot keeps them.
func paneNode(layout mux.Layout, panes map[mux.PaneID]mux.Pane, agentIn func(mux.PaneID) *SavedAgent) PaneNode {
	if layout.First == nil || layout.Second == nil {
		pane := panes[layout.Pane]
		return PaneNode{Pane: &SavedPane{Dir: pane.Dir, Program: pane.Program, Active: pane.Active, Agent: agentIn(pane.ID)}}
	}
	first, second := paneNode(*layout.First, panes, agentIn), paneNode(*layout.Second, panes, agentIn)
	return PaneNode{Horizontal: layout.Horizontal, Percent: layout.Percent, First: &first, Second: &second}
}
