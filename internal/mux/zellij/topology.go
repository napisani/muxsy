package zellij

import (
	"path/filepath"
	"strconv"
	"strings"

	"github.com/napisani/muxsy/internal/mux"
)

// tab is a list-tabs entry, as much of it as muxsy reads.
type tab struct {
	ID       int    `json:"tab_id"`
	Position int    `json:"position"`
	Name     string `json:"name"`
	Active   bool   `json:"active"`
	Rows     int    `json:"viewport_rows"`
	Columns  int    `json:"viewport_columns"`
}

// pane is a list-panes entry, as much of it as muxsy reads.
type pane struct {
	ID         int    `json:"id"`
	Plugin     bool   `json:"is_plugin"`
	Focused    bool   `json:"is_focused"`
	Floating   bool   `json:"is_floating"`
	Suppressed bool   `json:"is_suppressed"`
	Fullscreen bool   `json:"is_fullscreen"`
	Exited     bool   `json:"exited"`
	X          int    `json:"pane_x"`
	Y          int    `json:"pane_y"`
	Rows       int    `json:"pane_rows"`
	Columns    int    `json:"pane_columns"`
	Content    int    `json:"pane_content_rows"`
	Cursor     []int  `json:"cursor_coordinates_in_pane"`
	Tab        int    `json:"tab_id"`
	Command    string `json:"pane_command"`
	CWD        string `json:"pane_cwd"`
}

// terminal is whether the entry is a terminal muxsy can type into, rather
// than a plugin or a pane suspended under another.
func (p pane) terminal() bool { return !p.Plugin && !p.Suppressed }

// Zellij numbers panes and tabs within a session, so muxsy's ids carry the
// session's name: "work:terminal_3" and "work:tab_1". The name may itself
// hold a colon, so ids are split at the last one. api.CallerFrom names a
// pane from Zellij's variables in the same form.
const (
	terminalPrefix = "terminal_"
	tabPrefix      = "tab_"
)

func paneID(session string, id int) mux.PaneID {
	return mux.PaneID(session + ":" + terminalPrefix + strconv.Itoa(id))
}

func windowID(session string, id int) mux.WindowID {
	return mux.WindowID(session + ":" + tabPrefix + strconv.Itoa(id))
}

// splitID is the session and the number of an id of muxsy's, its kind named
// by prefix.
func splitID(id, prefix string) (string, int, bool) {
	cut := strings.LastIndex(id, ":")
	if cut <= 0 || !strings.HasPrefix(id[cut+1:], prefix) {
		return "", 0, false
	}
	number, err := strconv.Atoi(id[cut+1+len(prefix):])
	if err != nil || number < 0 {
		return "", 0, false
	}
	return id[:cut], number, true
}

// sessionTopology is one session's tabs and the terminals in them.
func sessionTopology(name string, tabs []tab, panes []pane) mux.Session {
	session := mux.Session{ID: mux.SessionID(name), Name: name}
	for index, t := range tabs {
		window := mux.Window{
			ID: windowID(name, t.ID), Index: index, Name: t.Name, Active: t.Active,
			Size: mux.Size{Width: t.Columns, Height: t.Rows},
		}
		for _, p := range panes {
			if p.Tab != t.ID || !p.terminal() {
				continue
			}
			found := mux.Pane{ID: paneID(name, p.ID), Active: p.Focused, Dead: p.Exited, Dir: p.CWD, Program: program(p.Command)}
			// A floating pane sits over the tiled ones, in no split.
			if !p.Floating {
				found.Rect = &mux.Rect{Left: p.X, Top: p.Y, Width: p.Columns, Height: p.Rows}
			}
			window.Panes = append(window.Panes, found)
		}
		session.Windows = append(session.Windows, window)
	}
	return session
}

// program is the name of the program a pane's command line runs.
func program(command string) string {
	fields := strings.Fields(command)
	if len(fields) == 0 {
		return ""
	}
	return filepath.Base(fields[0])
}

// liveSessions are the names of the running sessions in list-sessions -n's
// output, and exited the sessions Zellij keeps to resurrect.
func liveSessions(output string) (live, exited []string) {
	for _, line := range strings.Split(output, "\n") {
		name, rest, ok := strings.Cut(strings.TrimSpace(line), " [Created ")
		if !ok || name == "" {
			continue
		}
		if strings.Contains(rest, "EXITED") {
			exited = append(exited, name)
		} else {
			live = append(live, name)
		}
	}
	return live, exited
}
