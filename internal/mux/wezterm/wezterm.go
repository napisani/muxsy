// Package wezterm is the WezTerm implementation of mux.Backend, and the only
// package that knows WezTerm's CLI and its escape sequences for keys. It
// drives the WezTerm GUI, or its headless mux server, through wezterm cli,
// one command per operation. A workspace is a session, and a tab a window.
package wezterm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/napisani/muxsy/internal/command"
	"github.com/napisani/muxsy/internal/mux"
)

// Backend runs wezterm through one Runner. Which server it reaches is wezterm
// cli's own choice: $WEZTERM_UNIX_SOCKET, else a running GUI, else the mux
// server's default socket.
type Backend struct {
	runner command.Runner
	// wezterm is the wezterm executable, and server the wezterm-mux-server
	// that CreateSession starts when no server runs.
	wezterm, server string
}

var (
	_ mux.Backend  = (*Backend)(nil)
	_ mux.Sessions = (*Backend)(nil)
	_ mux.Splitter = (*Backend)(nil)
)

// New returns a Backend reaching WezTerm through the wezterm executable,
// starting server, wezterm-mux-server, when none runs.
func New(runner command.Runner, wezterm, server string) *Backend {
	return &Backend{runner: runner, wezterm: wezterm, server: server}
}

// app is where WezTerm for Mac keeps its executables.
const app = "/Applications/WezTerm.app/Contents/MacOS"

// Executables are wezterm and wezterm-mux-server: from PATH, else from
// WezTerm for Mac.
func Executables() (string, string, error) {
	wezterm, err := command.Find("wezterm")
	if err != nil && runtime.GOOS == "darwin" {
		if _, statErr := os.Stat(filepath.Join(app, "wezterm")); statErr == nil {
			wezterm, err = filepath.Join(app, "wezterm"), nil
		}
	}
	if err != nil {
		return "", "", fmt.Errorf("wezterm is not installed: %w", err)
	}
	server := filepath.Join(filepath.Dir(wezterm), "wezterm-mux-server")
	if _, err := os.Stat(server); err != nil {
		if server, err = command.Find("wezterm-mux-server"); err != nil {
			return "", "", fmt.Errorf("wezterm-mux-server is not installed: %w", err)
		}
	}
	return wezterm, server, nil
}

func (b *Backend) Instance() mux.InstanceID { return "wezterm/default" }

func (b *Backend) Caps() mux.Caps { return mux.Caps{Sessions: true, Split: true} }

// cli runs wezterm cli, which must not start a server: a read of a host
// whose server is down shows no sessions rather than starting one.
func (b *Backend) cli(ctx context.Context, args ...string) ([]byte, error) {
	return b.runner.Run(ctx, b.wezterm, append([]string{"cli", "--no-auto-start"}, args...)...)
}

func (b *Backend) cliInput(ctx context.Context, input []byte, args ...string) error {
	_, err := command.RunInput(ctx, b.runner, input, b.wezterm, append([]string{"cli", "--no-auto-start"}, args...)...)
	return err
}

// down reports wezterm cli finding no server to reach.
func down(err error) bool {
	var exit *command.ExitError
	return errors.As(err, &exit) && strings.Contains(exit.Stderr, "failed to connect")
}

// entry is one pane of wezterm cli list, as much of it as muxsy reads.
type entry struct {
	Window    int    `json:"window_id"`
	Tab       int    `json:"tab_id"`
	Pane      int    `json:"pane_id"`
	Workspace string `json:"workspace"`
	Size      struct {
		Rows    int `json:"rows"`
		Columns int `json:"cols"`
	} `json:"size"`
	Title    string `json:"title"`
	CWD      string `json:"cwd"`
	CursorX  int    `json:"cursor_x"`
	CursorY  int    `json:"cursor_y"`
	Left     int    `json:"left_col"`
	Top      int    `json:"top_row"`
	TabTitle string `json:"tab_title"`
	Active   bool   `json:"is_active"`
	Zoomed   bool   `json:"is_zoomed"`
	TTY      string `json:"tty_name"`
}

// list is every pane the server has, in its order of windows and tabs; no
// server has none.
func (b *Backend) list(ctx context.Context) ([]entry, bool, error) {
	output, err := b.cli(ctx, "list", "--format", "json")
	if down(err) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	var entries []entry
	if err := json.Unmarshal(output, &entries); err != nil {
		return nil, false, fmt.Errorf("read wezterm cli list: %w", err)
	}
	return entries, true, nil
}

func (b *Backend) Snapshot(ctx context.Context) (mux.Topology, error) {
	entries, _, err := b.list(ctx)
	if err != nil {
		return mux.Topology{}, err
	}
	return topologyOf(entries, b.Instance()), nil
}

// topologyOf groups the panes by workspace and tab, each in the order it
// first appears. WezTerm reports no active tab, so no window is active.
func topologyOf(entries []entry, instance mux.InstanceID) mux.Topology {
	topology := mux.Topology{Instance: instance}
	sessionAt, windowAt := map[string]int{}, map[int][2]int{}
	for _, e := range entries {
		s, ok := sessionAt[e.Workspace]
		if !ok {
			s = len(topology.Sessions)
			sessionAt[e.Workspace] = s
			topology.Sessions = append(topology.Sessions, mux.Session{ID: mux.SessionID(e.Workspace), Name: e.Workspace})
		}
		session := &topology.Sessions[s]
		at, ok := windowAt[e.Tab]
		if !ok {
			at = [2]int{s, len(session.Windows)}
			windowAt[e.Tab] = at
			session.Windows = append(session.Windows, mux.Window{ID: mux.WindowID(strconv.Itoa(e.Tab)), Index: at[1], Name: e.TabTitle})
		}
		window := &session.Windows[at[1]]
		window.Panes = append(window.Panes, mux.Pane{
			ID: mux.PaneID(strconv.Itoa(e.Pane)), Active: e.Active, Dir: path(e.CWD), Program: e.Title,
			Rect: &mux.Rect{Left: e.Left, Top: e.Top, Width: e.Size.Columns, Height: e.Size.Rows},
		})
		window.Size = mux.Size{Width: max(window.Size.Width, e.Left+e.Size.Columns), Height: max(window.Size.Height, e.Top+e.Size.Rows)}
		if window.Name == "" && e.Active {
			window.Name = e.Title
		}
	}
	return topology
}

// path is the directory in a pane's cwd, a file URL naming its host.
func path(cwd string) string {
	parsed, err := url.Parse(cwd)
	if err != nil || parsed.Scheme != "file" {
		return ""
	}
	return parsed.Path
}

// find is pane's entry, and every entry beside it.
func (b *Backend) find(ctx context.Context, pane mux.PaneID) (entry, []entry, error) {
	entries, _, err := b.list(ctx)
	if err != nil {
		return entry{}, nil, err
	}
	for _, e := range entries {
		if strconv.Itoa(e.Pane) == string(pane) {
			return e, entries, nil
		}
	}
	return entry{}, entries, fmt.Errorf("WezTerm has no pane %s", pane)
}

// spawned is the pane id wezterm cli prints for a pane it made.
func spawned(output []byte) (mux.PaneID, error) {
	id := strings.TrimSpace(string(output))
	if _, err := strconv.Atoi(id); err != nil {
		return "", fmt.Errorf("wezterm cli answered %q", output)
	}
	return mux.PaneID(id), nil
}

// launch is the arguments that run command in dir, as spawn and split-pane
// take them; no command runs WezTerm's default program.
func launch(dir string, command []string) []string {
	var args []string
	if dir != "" {
		args = append(args, "--cwd", dir)
	}
	if len(command) > 0 {
		args = append(append(args, "--"), command...)
	}
	return args
}

// Spawn opens a tab in a window of spec's workspace.
func (b *Backend) Spawn(ctx context.Context, spec mux.SpawnSpec) (mux.PaneID, error) {
	entries, _, err := b.list(ctx)
	if err != nil {
		return "", err
	}
	in := slices.IndexFunc(entries, func(e entry) bool { return e.Workspace == string(spec.Session) })
	if in < 0 {
		return "", fmt.Errorf("spawn in %s: %w", spec.Session, mux.ErrSessionGone)
	}
	args := append([]string{"spawn", "--pane-id", strconv.Itoa(entries[in].Pane)}, launch(spec.Dir, mux.EnvCommand(spec.Command, spec.Env))...)
	output, err := b.cli(ctx, args...)
	if err != nil {
		return "", err
	}
	pane, err := spawned(output)
	if err != nil {
		return "", err
	}
	return pane, b.nameTab(ctx, pane, spec.Name)
}

func (b *Backend) nameTab(ctx context.Context, pane mux.PaneID, name string) error {
	if name == "" {
		return nil
	}
	_, err := b.cli(ctx, "set-tab-title", "--pane-id", string(pane), name)
	return err
}

func (b *Backend) Close(ctx context.Context, pane mux.PaneID) error {
	_, err := b.cli(ctx, "kill-pane", "--pane-id", string(pane))
	return err
}

// Paste sends text as WezTerm pastes it, bracketed when the program asked.
func (b *Backend) Paste(ctx context.Context, pane mux.PaneID, text []byte) error {
	return b.cliInput(ctx, text, "send-text", "--pane-id", string(pane))
}

// Type types text as keystrokes, unbracketed.
func (b *Backend) Type(ctx context.Context, pane mux.PaneID, text string) error {
	return b.cliInput(ctx, []byte(text), "send-text", "--no-paste", "--pane-id", string(pane))
}

// keySequences are tmux's key names, as agent.input takes them, as the bytes
// a terminal sends for them: wezterm cli presses no keys, only sends text.
var keySequences = map[string]string{
	"Enter": "\r", "Escape": "\x1b", "Tab": "\t", "BTab": "\x1b[Z", "Space": " ", "BSpace": "\x7f",
	"Up": "\x1b[A", "Down": "\x1b[B", "Right": "\x1b[C", "Left": "\x1b[D", "Home": "\x1b[H", "End": "\x1b[F",
	"PageUp": "\x1b[5~", "PageDown": "\x1b[6~",
}

func (b *Backend) Keys(ctx context.Context, pane mux.PaneID, keys []string) error {
	var typed strings.Builder
	for _, key := range keys {
		sequence, ok := keySequences[key]
		if !ok {
			return fmt.Errorf("muxsy knows no WezTerm key for %q", key)
		}
		typed.WriteString(sequence)
	}
	return b.Type(ctx, pane, typed.String())
}

func (b *Backend) Submit(ctx context.Context, pane mux.PaneID) error {
	return b.Keys(ctx, pane, []string{"Enter"})
}

// text is the rows of the pane found from start, negative into the
// scrollback, to the bottom of its screen, as lines. Without an end line,
// get-text reads two rows more of the scrollback than it was asked for.
func (b *Backend) text(ctx context.Context, found entry, start int, escapes bool) ([]string, error) {
	bottom := found.Size.Rows - 1
	args := []string{"get-text", "--pane-id", strconv.Itoa(found.Pane), "--start-line", strconv.Itoa(start), "--end-line", strconv.Itoa(bottom)}
	if escapes {
		args = append(args, "--escapes")
	}
	output, err := b.cli(ctx, args...)
	if err != nil {
		return nil, err
	}
	lines := strings.Split(strings.ReplaceAll(string(output), "\r\n", "\n"), "\n")
	lines = lines[:min(len(lines), bottom-start+1)]
	// WezTerm pads each row to the pane's width, which tmux, whose screens
	// muxsy's readers were written against, leaves off.
	for index, line := range lines {
		lines[index] = strings.TrimRight(line, " ")
	}
	return lines, nil
}

func (b *Backend) View(ctx context.Context, pane mux.PaneID) (mux.View, error) {
	found, _, err := b.find(ctx, pane)
	if err != nil {
		return mux.View{}, err
	}
	lines, err := b.text(ctx, found, 0, true)
	if err != nil {
		return mux.View{}, err
	}
	return mux.ParseView(strings.Join(lines, "\n"), found.CursorX, found.CursorY), nil
}

func (b *Backend) Capture(ctx context.Context, pane mux.PaneID, history int) (string, error) {
	found, _, err := b.find(ctx, pane)
	if err != nil {
		return "", err
	}
	lines, err := b.text(ctx, found, -max(history, 0), false)
	if err != nil {
		return "", err
	}
	return strings.Join(lines, "\n") + "\n", nil
}

// Preview reads pane, else the active pane of window, or of the session's
// first tab when window is empty: WezTerm reports no active tab.
func (b *Backend) Preview(ctx context.Context, session mux.SessionID, window mux.WindowID, pane mux.PaneID) (mux.PaneID, string, error) {
	if pane == "" {
		entries, _, err := b.list(ctx)
		if err != nil {
			return "", "", err
		}
		var shown bool
		for _, s := range topologyOf(entries, b.Instance()).Sessions {
			if s.ID == session {
				pane, shown = s.ShownPane(window)
			}
		}
		if !shown {
			return "", "", fmt.Errorf("%s %s: %w", session, window, mux.ErrSessionGone)
		}
	}
	view, err := b.View(ctx, pane)
	return pane, view.Styled, err
}

// Process is the pid of the program the pane started: the process on the
// pane's terminal whose parent is not, which WezTerm itself started.
func (b *Backend) Process(ctx context.Context, pane mux.PaneID) (int, error) {
	found, _, err := b.find(ctx, pane)
	if err != nil {
		return 0, err
	}
	if found.TTY == "" {
		return 0, fmt.Errorf("%s has no terminal", pane)
	}
	output, err := b.runner.Run(ctx, "ps", "-t", strings.TrimPrefix(found.TTY, "/dev/"), "-o", "pid=,ppid=")
	if err != nil {
		return 0, fmt.Errorf("list the processes of %s: %w", pane, err)
	}
	if pid, ok := rootProcess(string(output)); ok {
		return pid, nil
	}
	return 0, fmt.Errorf("%s runs no process", pane)
}

// rootProcess is the one process in ps -o pid=,ppid= output whose parent is
// not listed.
func rootProcess(output string) (int, bool) {
	parents := map[int]int{}
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			continue
		}
		pid, pidErr := strconv.Atoi(fields[0])
		parent, parentErr := strconv.Atoi(fields[1])
		if pidErr == nil && parentErr == nil {
			parents[pid] = parent
		}
	}
	root := 0
	for pid, parent := range parents {
		if _, listed := parents[parent]; listed {
			continue
		}
		if root != 0 {
			return 0, false
		}
		root = pid
	}
	return root, root != 0
}

// CreateSession opens a window in a new workspace running spec's command,
// starting a mux server with it when no server runs. A server started
// otherwise opens a window of its own in the default workspace first.
func (b *Backend) CreateSession(ctx context.Context, spec mux.SessionSpec) (mux.SessionID, string, error) {
	entries, running, err := b.list(ctx)
	if err != nil {
		return "", "", err
	}
	workspaces := map[string]bool{}
	for _, e := range entries {
		workspaces[e.Workspace] = true
	}
	name := spec.Name
	for n := 0; name == ""; n++ {
		if !workspaces[strconv.Itoa(n)] {
			name = strconv.Itoa(n)
		}
	}
	if workspaces[name] {
		return "", "", fmt.Errorf("duplicate session: %s", name)
	}
	command := mux.EnvCommand(spec.Command, spec.Env)
	var pane mux.PaneID
	if running {
		output, err := b.cli(ctx, append([]string{"spawn", "--new-window", "--workspace", name}, launch(spec.Dir, command)...)...)
		if err != nil {
			return "", "", err
		}
		if pane, err = spawned(output); err != nil {
			return "", "", err
		}
	} else if pane, err = b.startServer(ctx, name, spec.Dir, command); err != nil {
		return "", "", err
	}
	return mux.SessionID(name), name, b.nameTab(ctx, pane, spec.Window)
}

// startServer starts a mux server whose first window, in workspace, runs
// command, and returns its pane once the server answers.
func (b *Backend) startServer(ctx context.Context, workspace, dir string, command []string) (mux.PaneID, error) {
	args := append([]string{"--daemonize", "--config", "default_workspace=" + luaString(workspace)}, launch(dir, command)...)
	if _, err := b.runner.Run(ctx, b.server, args...); err != nil {
		return "", err
	}
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		entries, _, err := b.list(ctx)
		if err != nil {
			return "", err
		}
		if at := slices.IndexFunc(entries, func(e entry) bool { return e.Workspace == workspace }); at >= 0 {
			return mux.PaneID(strconv.Itoa(entries[at].Pane)), nil
		}
		if time.Now().After(deadline) {
			return "", fmt.Errorf("wezterm-mux-server started no window in %s", workspace)
		}
	}
}

// luaString quotes s as a Lua string, as --config reads its value as Lua.
func luaString(s string) string {
	replacer := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\r", `\r`)
	return `"` + replacer.Replace(s) + `"`
}

// KillSession closes every pane of the workspace, which ends it; one
// already gone is not an error.
func (b *Backend) KillSession(ctx context.Context, id mux.SessionID) error {
	entries, _, err := b.list(ctx)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.Workspace != string(id) {
			continue
		}
		if err := b.Close(ctx, mux.PaneID(strconv.Itoa(e.Pane))); err != nil {
			return err
		}
	}
	return nil
}

func (b *Backend) SessionName(ctx context.Context, id mux.SessionID) (string, error) {
	entries, _, err := b.list(ctx)
	if err != nil {
		return "", fmt.Errorf("read session %s: %w", id, err)
	}
	if !slices.ContainsFunc(entries, func(e entry) bool { return e.Workspace == string(id) }) {
		return "", mux.ErrSessionGone
	}
	return string(id), nil
}

func (b *Backend) PanePaths(ctx context.Context, id mux.SessionID) ([]string, error) {
	entries, _, err := b.list(ctx)
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, e := range entries {
		if dir := path(e.CWD); e.Workspace == string(id) && dir != "" {
			paths = append(paths, dir)
		}
	}
	return paths, nil
}

// Shell is the user's shell, which WezTerm runs where no program is given.
func (b *Backend) Shell(context.Context) (string, error) { return mux.UserShell(), nil }

func (b *Backend) SplitPane(ctx context.Context, target mux.PaneID, spec mux.SplitSpec) (mux.PaneID, error) {
	args := []string{"split-pane", "--pane-id", string(target), "--bottom"}
	if spec.Horizontal {
		args[len(args)-1] = "--right"
	}
	if spec.Size > 0 {
		args = append(args, "--percent", strconv.Itoa(spec.Size))
	}
	output, err := b.cli(ctx, append(args, launch(spec.Dir, mux.EnvCommand(spec.Command, spec.Env))...)...)
	if err != nil {
		return "", err
	}
	return spawned(output)
}

// SelectPane activates pane, and zooms it to fill its tab when zoom.
func (b *Backend) SelectPane(ctx context.Context, pane mux.PaneID, zoom bool) error {
	if _, err := b.cli(ctx, "activate-pane", "--pane-id", string(pane)); err != nil {
		return err
	}
	if !zoom {
		return nil
	}
	_, err := b.cli(ctx, "zoom-pane", "--pane-id", string(pane), "--zoom")
	return err
}
