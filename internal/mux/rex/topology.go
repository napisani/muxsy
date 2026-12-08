package rex

import (
	"bytes"
	"encoding/json"
	"math"

	"github.com/napisani/muxsy/internal/mux"
)

// list is a JSON array that Lua may write as an empty object: Lua has one
// table type, which Rex encodes as {} when it is empty.
type list[T any] []T

func (l *list[T]) UnmarshalJSON(data []byte) error {
	if bytes.Equal(bytes.TrimSpace(data), []byte("{}")) {
		*l = nil
		return nil
	}
	var items []T
	if err := json.Unmarshal(data, &items); err != nil {
		return err
	}
	*l = items
	return nil
}

// snapshot is what snapshot.lua returns.
type snapshot struct {
	Sessions list[snapshotSession] `json:"sessions"`
}

type snapshotSession struct {
	View   view             `json:"view"`
	Blocks list[blockFacts] `json:"blocks"`
}

// view is a session.view result, as much of it as muxsy reads.
type view struct {
	SessionID      string       `json:"session_id"`
	Label          string       `json:"label"`
	ActiveWindowID string       `json:"active_window_id"`
	Windows        list[window] `json:"windows"`
}

type window struct {
	WindowID       string      `json:"window_id"`
	Label          string      `json:"label"`
	FocusedBlockID string      `json:"focused_block_id"`
	Layers         list[layer] `json:"layers"`
}

type layer struct {
	Kind   string           `json:"kind"`
	Layout *node            `json:"layout"`
	Blocks list[layerBlock] `json:"blocks"`
}

// layerBlock is one of a layer's blocks. Owner is the client whose size it
// follows: the app takes the blocks of each session it shows, and keeps them.
type layerBlock struct {
	BlockID string `json:"block_id"`
	Owner   string `json:"owner"`
}

// node is a layout node: a block, or a split of two nodes. Rect is where it
// sits, as fractions of its window.
type node struct {
	Rect    [4]float64 `json:"rect"`
	BlockID string     `json:"block_id"`
	Split   *split     `json:"split"`
}

type split struct {
	Direction string  `json:"direction"`
	Ratio     float64 `json:"ratio"`
	Before    *node   `json:"before"`
	After     *node   `json:"after"`
}

// blockFacts are a terminal block's size and processes.
type blockFacts struct {
	BlockID string  `json:"block_id"`
	Size    size    `json:"size"`
	Process process `json:"process"`
}

type size struct {
	Columns int `json:"columns"`
	Rows    int `json:"rows"`
}

type process struct {
	LastExit   *struct{} `json:"last_exit"`
	Child      *proc     `json:"child"`
	Foreground *proc     `json:"foreground"`
}

type proc struct {
	PID  int    `json:"pid"`
	Name string `json:"name"`
	CWD  string `json:"cwd"`
}

// topologyOf builds muxsy's topology from a snapshot. Rex never reuses an id,
// so sessions need no Created to tell a reused one apart, and it keeps no
// time a session was last shown, so LastAttached stays zero.
func topologyOf(read snapshot, instance mux.InstanceID) mux.Topology {
	topology := mux.Topology{Instance: instance}
	for _, session := range read.Sessions {
		facts := make(map[string]blockFacts, len(session.Blocks))
		for _, block := range session.Blocks {
			facts[block.BlockID] = block
		}
		built := mux.Session{ID: mux.SessionID(session.View.SessionID), Name: session.View.Label}
		for index, window := range session.View.Windows {
			built.Windows = append(built.Windows, windowOf(index, window, session.View.ActiveWindowID, facts))
		}
		topology.Sessions = append(topology.Sessions, built)
	}
	return topology
}

func windowOf(index int, w window, active string, facts map[string]blockFacts) mux.Window {
	built := mux.Window{ID: mux.WindowID(w.WindowID), Index: index, Name: w.Label, Active: w.WindowID == active}
	tiled := w.tiled()
	if tiled == nil {
		return built
	}
	built.Size = windowSize(tiled, facts)
	built.Panes = panesOf(tiled, w.shown(), built.Size, facts)
	built.Tree = treeOf(tiled)
	return built
}

// tiled is the window's tiled layout, which holds its panes; a floating
// layer, such as a popup, is no pane of muxsy's.
func (w window) tiled() *node {
	for _, layer := range w.Layers {
		if layer.Kind == "tiled" {
			return layer.Layout
		}
	}
	return nil
}

// shown is the window's active pane: its focused block, or while a floating
// layer has the focus, its first tiled one.
func (w window) shown() string {
	tiled := leaves(w.tiled())
	for _, leaf := range tiled {
		if leaf.BlockID == w.FocusedBlockID {
			return leaf.BlockID
		}
	}
	if len(tiled) == 0 {
		return ""
	}
	return tiled[0].BlockID
}

// windowSize is the window's size in cells, from the first block whose
// terminal reports one: its cells over the share of the window it covers.
func windowSize(root *node, facts map[string]blockFacts) mux.Size {
	for _, leaf := range leaves(root) {
		cells := facts[leaf.BlockID].Size
		if cells.Columns > 0 && cells.Rows > 0 && leaf.Rect[2] > 0 && leaf.Rect[3] > 0 {
			return mux.Size{Width: round(float64(cells.Columns) / leaf.Rect[2]), Height: round(float64(cells.Rows) / leaf.Rect[3])}
		}
	}
	return mux.Size{}
}

func panesOf(root *node, focused string, window mux.Size, facts map[string]blockFacts) []mux.Pane {
	var panes []mux.Pane
	for _, leaf := range leaves(root) {
		block := facts[leaf.BlockID]
		pane := mux.Pane{ID: mux.PaneID(leaf.BlockID), Active: leaf.BlockID == focused, Dead: block.Process.LastExit != nil}
		// The foreground process is what tmux's pane_current_command and
		// pane_current_path name; the shell stands in while none runs.
		for _, running := range []*proc{block.Process.Foreground, block.Process.Child} {
			if running != nil {
				pane.Program, pane.Dir = running.Name, running.CWD
				break
			}
		}
		if window.Width > 0 && window.Height > 0 {
			pane.Rect = &mux.Rect{
				Left: round(leaf.Rect[0] * float64(window.Width)), Top: round(leaf.Rect[1] * float64(window.Height)),
				Width: round(leaf.Rect[2] * float64(window.Width)), Height: round(leaf.Rect[3] * float64(window.Height)),
			}
		}
		panes = append(panes, pane)
	}
	return panes
}

// treeOf is Rex's split tree as muxsy's: a horizontal split puts its second
// part beside the first, and Percent is the second part's share.
func treeOf(n *node) *mux.Layout {
	if n == nil {
		return nil
	}
	if n.Split == nil || n.Split.Before == nil || n.Split.After == nil {
		return &mux.Layout{Pane: mux.PaneID(n.BlockID)}
	}
	return &mux.Layout{
		Horizontal: n.Split.Direction != "vertical",
		Percent:    round((1 - n.Split.Ratio) * 100),
		First:      treeOf(n.Split.Before), Second: treeOf(n.Split.After),
	}
}

// leaves are the blocks of a layout, before part first.
func leaves(n *node) []*node {
	switch {
	case n == nil:
		return nil
	case n.Split == nil:
		return []*node{n}
	}
	return append(leaves(n.Split.Before), leaves(n.Split.After)...)
}

func round(value float64) int { return int(math.Round(value)) }
