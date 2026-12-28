// Package restore saves each host's sessions as they change and rebuilds them
// after the multiplexer restarts. A snapshot holds muxsy's own picture of the
// layout, with no multiplexer id in it, so any multiplexer with sessions,
// splitting and a boot id can restore it.
package restore

import (
	"time"

	"github.com/napisani/muxsy/internal/agents"
)

// Version is the snapshot file format this build writes.
const Version = 1

// Saved is one host's layout at one moment.
type Saved struct {
	Version int       `json:"version"`
	TakenAt time.Time `json:"taken_at"`
	// BootID names the multiplexer run it describes.
	BootID   string         `json:"boot_id"`
	Sessions []SavedSession `json:"sessions"`
}

// SavedSession is a session's name and settings, and its windows in order.
type SavedSession struct {
	Name          string `json:"name"`
	Category      string `json:"category,omitempty"`
	RemoveBlocked string `json:"remove_blocked,omitempty"`
	// Labels are the person's tags on the session.
	Labels  map[string]string `json:"labels,omitempty"`
	Windows []SavedWindow     `json:"windows"`
}

// SavedWindow is a window's name and the layout of its panes.
type SavedWindow struct {
	Name   string `json:"name"`
	Active bool   `json:"active,omitempty"`
	// Width and Height are the window's size in cells, which the layout's
	// percentages need room for; zero when the multiplexer reported none.
	Width  int      `json:"width,omitempty"`
	Height int      `json:"height,omitempty"`
	Layout PaneNode `json:"layout"`
}

// PaneNode is a pane, or a split into two parts. The second part sits beside
// the first, or below it, and Percent is its share of the whole, which is what
// mux.SplitSpec.Size takes.
type PaneNode struct {
	Pane       *SavedPane `json:"pane,omitempty"`
	Horizontal bool       `json:"horizontal,omitempty"`
	Percent    int        `json:"percent,omitempty"`
	First      *PaneNode  `json:"first,omitempty"`
	Second     *PaneNode  `json:"second,omitempty"`
}

// SavedPane is what one pane held: its directory, the name of its program and
// the agent muxsy tracked in it.
type SavedPane struct {
	Dir     string      `json:"dir,omitempty"`
	Program string      `json:"program,omitempty"`
	Active  bool        `json:"active,omitempty"`
	Agent   *SavedAgent `json:"agent,omitempty"`
}

// SavedAgent is an agent's kind and the conversation it was in.
type SavedAgent struct {
	Kind agents.Kind `json:"kind"`
	// Conversation is the agent's own session id, and Transcript its session
	// file; Pi resumes on the file.
	Conversation string `json:"conversation,omitempty"`
	Transcript   string `json:"transcript,omitempty"`
}

// size is the largest window of the session: every window of a session with
// no client takes the size the session was made at, and a split needs room.
func (s SavedSession) size() (width, height int) {
	for _, window := range s.Windows {
		width, height = max(width, window.Width), max(height, window.Height)
	}
	return width, height
}

// Panes are the panes of the layout, in the order Replay makes them.
func (n PaneNode) Panes() []*SavedPane {
	if n.Pane != nil {
		return []*SavedPane{n.Pane}
	}
	var panes []*SavedPane
	if n.First != nil {
		panes = append(panes, n.First.Panes()...)
	}
	if n.Second != nil {
		panes = append(panes, n.Second.Panes()...)
	}
	return panes
}

// Valid reports whether the layout is a pane, or a split of two valid
// layouts: a snapshot edited by hand may not be.
func (n PaneNode) Valid() bool {
	if n.Pane != nil {
		return n.First == nil && n.Second == nil
	}
	return n.First != nil && n.Second != nil && n.First.Valid() && n.Second.Valid()
}
