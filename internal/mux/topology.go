package mux

import (
	"cmp"
	"slices"
	"time"
)

// Topology is one reading of a multiplexer server: its sessions, their
// windows and their panes. A server that is not running has no sessions and
// is not an error.
type Topology struct {
	Instance InstanceID
	Sessions []Session
}

// Session is the multiplexer's top-level named group of windows: a tmux or
// Zellij session, a WezTerm workspace. A multiplexer with no such group
// presents one implicit session.
type Session struct {
	ID   SessionID
	Name string
	// Created is when the session was created, in the multiplexer's own form;
	// with the id, it tells a reused id apart. A multiplexer that cannot
	// report it leaves it empty, and then an id it reuses is taken for the
	// session that had it.
	Created string
	// LastAttached is when a client last used it; zero when unknown.
	LastAttached time.Time
	// Windows are in the multiplexer's order.
	Windows []Window
}

// WindowID is the multiplexer's own id for a window, such as tmux's "@4".
type WindowID string

// Window is what a session shows at a time, which most multiplexers call a
// tab.
type Window struct {
	ID    WindowID
	Index int
	Name  string
	// Active is the window its session shows.
	Active bool
	// Size is zero when the multiplexer reports none.
	Size  Size
	Panes []Pane
	// Tree is the multiplexer's own split tree of the panes, nil when it has
	// none; Layout derives one. A Tree that does not hold each of the panes
	// exactly once is not used.
	Tree *Layout
}

// Pane is one terminal of a window.
type Pane struct {
	ID PaneID
	// Active is the pane its window shows as selected.
	Active bool
	Dead   bool
	// Dir is the pane's working directory and Program the name of the
	// program in its foreground; empty when the multiplexer cannot read them.
	Dir, Program string
	// Rect places the pane in its window, nil when the multiplexer reports
	// no geometry.
	Rect *Rect
}

// Presence is what is known of a pane that was there once.
type Presence uint8

const (
	// PaneUnsure is a pane no read has settled: one too new for the last, or
	// missing from it with none since.
	PaneUnsure Presence = iota
	PaneOpen
	// PaneDead is a pane kept open after its program ended.
	PaneDead
	PaneLeft
)

// Size is a width and a height in cells.
type Size struct{ Width, Height int }

// Rect places a pane in its window, in cells.
type Rect struct{ Left, Top, Width, Height int }

// Layout is a pane, or a split of two layouts: the second beside the first
// (Horizontal), else below it, taking Percent of the whole.
type Layout struct {
	// Pane is set on a leaf.
	Pane          PaneID
	Horizontal    bool
	Percent       int
	First, Second *Layout
}

// holds reports whether the layout is a well-formed tree whose leaves are
// exactly panes, each once.
func (l Layout) holds(panes []Pane) bool {
	if (l.First == nil) != (l.Second == nil) {
		return false
	}
	leaves := l.Panes()
	if len(leaves) != len(panes) {
		return false
	}
	known := make(map[PaneID]bool, len(panes))
	for _, pane := range panes {
		known[pane.ID] = true
	}
	for _, leaf := range leaves {
		if !known[leaf] {
			return false
		}
		delete(known, leaf)
	}
	return len(known) == 0
}

// Panes are the layout's panes, first part before second.
func (l Layout) Panes() []PaneID {
	if l.First == nil || l.Second == nil {
		return []PaneID{l.Pane}
	}
	return append(l.First.Panes(), l.Second.Panes()...)
}

// Layout is how the window's panes are split: the multiplexer's own Tree
// when it holds every pane once, else one derived from the panes'
// rectangles. Panes that no run of splits explains, or that have no
// rectangle, come back as an even row in their order on screen, else as
// given, so none is lost.
func (w Window) Layout() Layout {
	if w.Tree != nil && w.Tree.holds(w.Panes) {
		return *w.Tree
	}
	if len(w.Panes) == 0 {
		return Layout{}
	}
	if layout, ok := derive(w.Panes); ok {
		return layout
	}
	ordered := slices.Clone(w.Panes)
	if !slices.ContainsFunc(ordered, func(p Pane) bool { return p.Rect == nil }) {
		slices.SortFunc(ordered, func(a, b Pane) int {
			return cmp.Or(cmp.Compare(a.Rect.Top, b.Rect.Top), cmp.Compare(a.Rect.Left, b.Rect.Left))
		})
	}
	return evenRow(ordered)
}

// rectangle is the area of cells a run of panes covers.
type rectangle struct{ left, top, right, bottom int }

func derive(panes []Pane) (Layout, bool) {
	if slices.ContainsFunc(panes, func(p Pane) bool { return p.Rect == nil }) {
		return Layout{}, false
	}
	first := panes[0].Rect
	area := rectangle{left: first.Left, top: first.Top, right: first.Left + first.Width, bottom: first.Top + first.Height}
	for _, pane := range panes[1:] {
		rect := pane.Rect
		area = rectangle{
			left: min(area.left, rect.Left), top: min(area.top, rect.Top),
			right: max(area.right, rect.Left+rect.Width), bottom: max(area.bottom, rect.Top+rect.Height),
		}
	}
	return partition(panes, area)
}

// partition cuts area between its panes along a column, else along a row, and
// recurses on each side. Panes may touch or have a border between them, as
// tmux draws one cell wide; the second side starts where its first pane does.
func partition(panes []Pane, area rectangle) (Layout, bool) {
	if len(panes) == 1 {
		return Layout{Pane: panes[0].ID}, true
	}
	for _, horizontal := range []bool{true, false} {
		before, after, cut, next, ok := cutAcross(panes, horizontal)
		if !ok {
			continue
		}
		firstArea, secondArea := area, area
		var whole, rest int
		if horizontal {
			firstArea.right, secondArea.left = cut, next
			whole, rest = area.right-area.left, area.right-next
		} else {
			firstArea.bottom, secondArea.top = cut, next
			whole, rest = area.bottom-area.top, area.bottom-next
		}
		one, okFirst := partition(before, firstArea)
		two, okSecond := partition(after, secondArea)
		if !okFirst || !okSecond {
			return Layout{}, false
		}
		return Layout{Horizontal: horizontal, Percent: percent(rest, whole), First: &one, Second: &two}, true
	}
	return Layout{}, false
}

// cutAcross finds the first line that no pane crosses, splitting panes into
// those before it and those after: a column of cells when horizontal. next is
// where the first of the panes after it starts.
func cutAcross(panes []Pane, horizontal bool) (before, after []Pane, cut, next int, ok bool) {
	start := func(p Pane) int {
		if horizontal {
			return p.Rect.Left
		}
		return p.Rect.Top
	}
	end := func(p Pane) int {
		if horizontal {
			return p.Rect.Left + p.Rect.Width
		}
		return p.Rect.Top + p.Rect.Height
	}
	candidates := make([]int, 0, len(panes))
	for _, pane := range panes {
		candidates = append(candidates, end(pane))
	}
	slices.Sort(candidates)
	for _, candidate := range slices.Compact(candidates) {
		before, after = before[:0:0], after[:0:0]
		crossed := false
		for _, pane := range panes {
			switch {
			case end(pane) <= candidate:
				before = append(before, pane)
			case start(pane) >= candidate:
				after = append(after, pane)
			default:
				crossed = true
			}
		}
		if !crossed && len(before) > 0 && len(after) > 0 {
			next = start(after[0])
			for _, pane := range after[1:] {
				next = min(next, start(pane))
			}
			return before, after, candidate, next, true
		}
	}
	return nil, nil, 0, 0, false
}

// percent is part of whole, kept between 1 and 99 for a split to take.
func percent(part, whole int) int {
	if whole <= 0 {
		return 50
	}
	return min(99, max(1, (part*100+whole/2)/whole))
}

// evenRow lays panes out side by side, each the same share of what is left.
func evenRow(panes []Pane) Layout {
	leaf := Layout{Pane: panes[0].ID}
	if len(panes) == 1 {
		return leaf
	}
	rest := evenRow(panes[1:])
	return Layout{Horizontal: true, Percent: 100 * (len(panes) - 1) / len(panes), First: &leaf, Second: &rest}
}

// ShownPane is the pane Preview reads for the session: the active pane of
// window, or with no window named of the active window, else the first.
func (s Session) ShownPane(window WindowID) (PaneID, bool) {
	pick := slices.IndexFunc(s.Windows, func(w Window) bool { return w.ID == window })
	if window == "" {
		pick = max(0, slices.IndexFunc(s.Windows, func(w Window) bool { return w.Active }))
	}
	if pick < 0 || pick >= len(s.Windows) || len(s.Windows[pick].Panes) == 0 {
		return "", false
	}
	panes := s.Windows[pick].Panes
	if active := slices.IndexFunc(panes, func(p Pane) bool { return p.Active }); active >= 0 {
		return panes[active].ID, true
	}
	return panes[0].ID, true
}

// FirstPane is the first pane of the first window of the session with id.
func (t Topology) FirstPane(session SessionID) (PaneID, bool) {
	for _, found := range t.Sessions {
		if found.ID == session && len(found.Windows) > 0 && len(found.Windows[0].Panes) > 0 {
			return found.Windows[0].Panes[0].ID, true
		}
	}
	return "", false
}
