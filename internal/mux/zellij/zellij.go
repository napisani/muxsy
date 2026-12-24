// Package zellij is the Zellij implementation of mux.Backend, and the only
// package that knows Zellij's CLI, its layouts and its key names. It drives
// the user's Zellij sessions through the zellij executable, one command per
// operation; each session is a server of its own, which the CLI names.
package zellij

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/napisani/muxsy/internal/command"
	"github.com/napisani/muxsy/internal/mux"
)

// Backend runs zellij through one Runner. Which sessions it reaches is
// Zellij's own choice of socket directory, $ZELLIJ_SOCKET_DIR when it is set.
type Backend struct {
	runner command.Runner
	zellij string
	// sockets is $ZELLIJ_SOCKET_DIR as the Backend was made, which holds the
	// sockets of its sessions' servers; empty is Zellij's default.
	sockets string
}

var (
	_ mux.Backend  = (*Backend)(nil)
	_ mux.Sessions = (*Backend)(nil)
	_ mux.Splitter = (*Backend)(nil)
)

// New returns a Backend reaching Zellij through the zellij executable, in
// the socket directory $ZELLIJ_SOCKET_DIR names now.
func New(runner command.Runner, zellij string) *Backend {
	return &Backend{runner: runner, zellij: zellij, sockets: os.Getenv("ZELLIJ_SOCKET_DIR")}
}

func (b *Backend) Instance() mux.InstanceID { return "zellij/default" }

func (b *Backend) Caps() mux.Caps { return mux.Caps{Sessions: true, Split: true} }

func (b *Backend) run(ctx context.Context, args ...string) ([]byte, error) {
	return b.runner.Run(ctx, b.zellij, args...)
}

// action runs a CLI action in session.
func (b *Backend) action(ctx context.Context, session string, args ...string) ([]byte, error) {
	output, err := b.run(ctx, append([]string{"--session", session, "action"}, args...)...)
	if missing(err) {
		return nil, fmt.Errorf("%s: %w", session, mux.ErrSessionGone)
	}
	return output, err
}

// missing reports zellij's refusal to act in a session it does not have.
func missing(err error) bool {
	var exit *command.ExitError
	return errors.As(err, &exit) && (strings.Contains(exit.Stderr, "not found") || strings.Contains(exit.Stderr, "No session named"))
}

// sessions lists the running sessions and those Zellij keeps to resurrect.
func (b *Backend) sessions(ctx context.Context) (live, exited []string, err error) {
	output, err := b.run(ctx, "list-sessions", "--no-formatting")
	var exit *command.ExitError
	if errors.As(err, &exit) && strings.Contains(exit.Stderr+string(output), "No active zellij sessions") {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	live, exited = liveSessions(string(output))
	return live, exited, nil
}

// read is one session's tabs and panes.
func (b *Backend) read(ctx context.Context, session string) ([]tab, []pane, error) {
	var tabs []tab
	var panes []pane
	output, err := b.action(ctx, session, "list-tabs", "--all", "--json")
	if err != nil {
		return nil, nil, err
	}
	if err := decode(output, &tabs); err != nil {
		return nil, nil, fmt.Errorf("read the tabs of %s: %w", session, err)
	}
	if panes, err = b.panes(ctx, session); err != nil {
		return nil, nil, err
	}
	slices.SortFunc(tabs, func(a, b tab) int { return a.Position - b.Position })
	return tabs, panes, nil
}

func (b *Backend) panes(ctx context.Context, session string) ([]pane, error) {
	output, err := b.action(ctx, session, "list-panes", "--all", "--json")
	if err != nil {
		return nil, err
	}
	var panes []pane
	if err := decode(output, &panes); err != nil {
		return nil, fmt.Errorf("read the panes of %s: %w", session, err)
	}
	return panes, nil
}

// decode reads a list's JSON. A session's server that has just started
// answers with nothing until its screen is up, which lists nothing yet.
//
// CONTRACT: encoding/json's Unmarshal takes list as any.
func decode(output []byte, list any) error {
	if len(bytes.TrimSpace(output)) == 0 {
		return nil
	}
	return json.Unmarshal(output, list)
}

// Snapshot reads each running session in turn, leaving out one that ends
// while it reads.
func (b *Backend) Snapshot(ctx context.Context) (mux.Topology, error) {
	topology := mux.Topology{Instance: b.Instance()}
	live, _, err := b.sessions(ctx)
	if err != nil {
		return mux.Topology{}, err
	}
	for _, name := range live {
		tabs, panes, err := b.read(ctx, name)
		if errors.Is(err, mux.ErrSessionGone) {
			continue
		}
		if err != nil {
			return mux.Topology{}, err
		}
		topology.Sessions = append(topology.Sessions, sessionTopology(name, tabs, panes))
	}
	return topology, nil
}

// find is pane's entry in its session's list.
func (b *Backend) find(ctx context.Context, id mux.PaneID) (string, pane, error) {
	session, number, ok := splitID(string(id), terminalPrefix)
	if !ok {
		return "", pane{}, fmt.Errorf("%q is no Zellij pane", id)
	}
	panes, err := b.panes(ctx, session)
	if err != nil {
		return "", pane{}, err
	}
	for _, p := range panes {
		if p.ID == number && p.terminal() {
			return session, p, nil
		}
	}
	return "", pane{}, fmt.Errorf("Zellij has no pane %s", id)
}

// target is a pane's session and the id zellij's --pane-id takes.
func target(id mux.PaneID) (string, string, error) {
	session, number, ok := splitID(string(id), terminalPrefix)
	if !ok {
		return "", "", fmt.Errorf("%q is no Zellij pane", id)
	}
	return session, terminalPrefix + strconv.Itoa(number), nil
}

// Spawn opens a tab running spec's command. Zellij sizes a new tab from the
// clients attached to its session, and with none opens no tab
// (zellij-server's Screen::size_for_client), so a session no client shows
// cannot take one.
func (b *Backend) Spawn(ctx context.Context, spec mux.SpawnSpec) (mux.PaneID, error) {
	session := string(spec.Session)
	args := []string{"new-tab"}
	if spec.Name != "" {
		args = append(args, "--name", spec.Name)
	}
	if spec.Dir != "" {
		args = append(args, "--cwd", spec.Dir)
	}
	if command := mux.EnvCommand(spec.Command, spec.Env); len(command) > 0 {
		args = append(append(args, "--close-on-exit", "--"), command...)
	}
	output, err := b.action(ctx, session, args...)
	if err != nil {
		return "", err
	}
	tabID, err := strconv.Atoi(strings.TrimSpace(string(output)))
	if err != nil {
		return "", fmt.Errorf("zellij new-tab answered %q", output)
	}
	// The tab's panes appear a moment after zellij answers.
	for deadline := time.Now().Add(2 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		panes, err := b.panes(ctx, session)
		if err != nil {
			return "", err
		}
		for _, p := range panes {
			if p.Tab == tabID && p.terminal() {
				return paneID(session, p.ID), nil
			}
		}
		if time.Now().After(deadline) {
			return "", fmt.Errorf("zellij opened no tab in %s, as it opens tabs only in a session a client shows: %w", session, mux.ErrNoClient)
		}
	}
}

func (b *Backend) Close(ctx context.Context, id mux.PaneID) error {
	session, pane, err := target(id)
	if err != nil {
		return err
	}
	_, err = b.action(ctx, session, "close-pane", "--pane-id", pane)
	return err
}

// argLimit keeps one argument under Linux's limit on a single argument's
// length (MAX_ARG_STRLEN, 128 KiB), since zellij takes text only as one.
const argLimit = 64 << 10

// chunks cuts text at rune boundaries into pieces of at most argLimit bytes.
func chunks(text string) []string {
	var pieces []string
	for len(text) > argLimit {
		cut := argLimit
		for cut > 0 && !utf8.RuneStart(text[cut]) {
			cut--
		}
		pieces, text = append(pieces, text[:cut]), text[cut:]
	}
	return append(pieces, text)
}

// Paste pastes text, which Zellij brackets when the program asked; text too
// long for one argument goes as several pastes in a row.
func (b *Backend) Paste(ctx context.Context, id mux.PaneID, text []byte) error {
	return b.write(ctx, id, "paste", string(text))
}

// Type types text as keystrokes, unbracketed.
func (b *Backend) Type(ctx context.Context, id mux.PaneID, text string) error {
	return b.write(ctx, id, "write-chars", text)
}

func (b *Backend) write(ctx context.Context, id mux.PaneID, action, text string) error {
	session, pane, err := target(id)
	if err != nil {
		return err
	}
	for _, piece := range chunks(text) {
		if _, err := b.action(ctx, session, action, "--pane-id", pane, piece); err != nil {
			return err
		}
	}
	return nil
}

// keyNames are tmux's key names, as agent.input takes them, in Zellij's.
var keyNames = map[string]string{
	"Enter": "Enter", "Escape": "Esc", "Tab": "Tab", "BTab": "Shift Tab", "Space": "Space", "BSpace": "Backspace",
	"Up": "Up", "Down": "Down", "Left": "Left", "Right": "Right", "Home": "Home", "End": "End",
	"PageUp": "PageUp", "PageDown": "PageDown",
}

func (b *Backend) Keys(ctx context.Context, id mux.PaneID, keys []string) error {
	session, pane, err := target(id)
	if err != nil {
		return err
	}
	args := []string{"send-keys", "--pane-id", pane}
	for _, key := range keys {
		name, ok := keyNames[key]
		if !ok {
			return fmt.Errorf("muxsy knows no Zellij key for %q", key)
		}
		args = append(args, name)
	}
	_, err = b.action(ctx, session, args...)
	return err
}

func (b *Backend) Submit(ctx context.Context, id mux.PaneID) error {
	return b.Keys(ctx, id, []string{"Enter"})
}

// dump is a pane's screen as dump-screen writes it, with its scrollback when
// full, as lines. Zellij leaves out the blank rows at the bottom.
func (b *Backend) dump(ctx context.Context, id mux.PaneID, ansi, full bool) ([]string, error) {
	session, pane, err := target(id)
	if err != nil {
		return nil, err
	}
	args := []string{"dump-screen", "--pane-id", pane}
	if ansi {
		args = append(args, "--ansi")
	}
	if full {
		args = append(args, "--full")
	}
	output, err := b.action(ctx, session, args...)
	if err != nil {
		return nil, err
	}
	text := strings.TrimSuffix(string(output), "\n")
	if text == "" {
		return nil, nil
	}
	return strings.Split(text, "\n"), nil
}

// rows pads lines with the blank rows Zellij left out of a screen rows high.
func rows(lines []string, height int) string {
	for len(lines) < height {
		lines = append(lines, "")
	}
	return strings.Join(lines, "\n")
}

// View reads the pane's entry first, which also tells a closed pane from an
// empty screen: dump-screen answers either with nothing.
func (b *Backend) View(ctx context.Context, id mux.PaneID) (mux.View, error) {
	_, found, err := b.find(ctx, id)
	if err != nil {
		return mux.View{}, err
	}
	lines, err := b.dump(ctx, id, true, false)
	if err != nil {
		return mux.View{}, err
	}
	var x, y int
	if len(found.Cursor) == 2 {
		x, y = found.Cursor[0], found.Cursor[1]
	}
	return mux.ParseView(rows(lines, found.Content), x, y), nil
}

// Capture is the screen and up to history rows above it. The screen's rows
// end the full dump, both without their blank rows at the bottom.
func (b *Backend) Capture(ctx context.Context, id mux.PaneID, history int) (string, error) {
	_, found, err := b.find(ctx, id)
	if err != nil {
		return "", err
	}
	screen, err := b.dump(ctx, id, false, false)
	if err != nil || history <= 0 {
		return rows(screen, found.Content) + "\n", err
	}
	full, err := b.dump(ctx, id, false, true)
	if err != nil {
		return "", err
	}
	keep := min(len(full), len(screen)+history)
	return rows(full[len(full)-keep:], found.Content+keep-len(screen)) + "\n", nil
}

func (b *Backend) Preview(ctx context.Context, session mux.SessionID, window mux.WindowID, id mux.PaneID) (mux.PaneID, string, error) {
	if id == "" {
		tabs, panes, err := b.read(ctx, string(session))
		if err != nil {
			return "", "", err
		}
		shown, ok := sessionTopology(string(session), tabs, panes).ShownPane(window)
		if !ok {
			return "", "", fmt.Errorf("%s %s: %w", session, window, mux.ErrSessionGone)
		}
		id = shown
	}
	view, err := b.View(ctx, id)
	return id, view.Styled, err
}

// Process is the pid of the program the pane started: Zellij names a pane
// only in the environment of what runs in it, so the root is the process
// with that pane's variables whose parent is the session's server, one whose
// socket is in the Backend's directory. Servers elsewhere may hold sessions
// of the same name, so with two candidates it names none.
func (b *Backend) Process(ctx context.Context, id mux.PaneID) (int, error) {
	session, number, ok := splitID(string(id), terminalPrefix)
	if !ok {
		return 0, fmt.Errorf("%q is no Zellij pane", id)
	}
	output, err := b.runner.Run(ctx, "ps", "ewwax", "-o", "pid=,ppid=,command=")
	if err != nil {
		return 0, err
	}
	if pid, ok := rootProcess(string(output), session, number, b.sockets); ok {
		return pid, nil
	}
	return 0, fmt.Errorf("%s runs no process", id)
}

// process is one line of ps ewwax: pid, parent and command line with the
// environment after it.
type process struct {
	pid, parent int
	line        string
}

// rootProcess finds the process a pane started in ps ewwax's output, under
// a server whose socket is in sockets unless that is empty.
func rootProcess(output, session string, pane int, sockets string) (int, bool) {
	byPID := map[int]process{}
	var named []process
	sessionVar, paneVar := " ZELLIJ_SESSION_NAME="+session, " ZELLIJ_PANE_ID="+strconv.Itoa(pane)
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		pid, pidErr := strconv.Atoi(fields[0])
		parent, parentErr := strconv.Atoi(fields[1])
		if pidErr != nil || parentErr != nil {
			continue
		}
		p := process{pid: pid, parent: parent, line: " " + strings.Join(fields[2:], " ") + " "}
		byPID[pid] = p
		if strings.Contains(p.line, sessionVar+" ") && strings.Contains(p.line, paneVar+" ") {
			named = append(named, p)
		}
	}
	server := " --server "
	if sockets != "" {
		server += filepath.Clean(sockets) + "/"
	}
	root := 0
	for _, p := range named {
		if parent, ok := byPID[p.parent]; ok && strings.Contains(parent.line, "zellij") && strings.Contains(parent.line, server) {
			if root != 0 {
				return 0, false
			}
			root = p.pid
		}
	}
	return root, root != 0
}

// CreateSession starts a session in the background with one tab running
// spec's command. Zellij would resurrect an exited session of the same name
// rather than make one, so such a name is refused too.
func (b *Backend) CreateSession(ctx context.Context, spec mux.SessionSpec) (mux.SessionID, string, error) {
	live, exited, err := b.sessions(ctx)
	if err != nil {
		return "", "", err
	}
	name := spec.Name
	if name == "" {
		name = freeName(append(live, exited...))
	}
	switch {
	case slices.Contains(live, name):
		return "", "", fmt.Errorf("duplicate session: %s", name)
	case slices.Contains(exited, name):
		return "", "", fmt.Errorf("duplicate session: %s exited and Zellij keeps it to resurrect; zellij delete-session %s removes it", name, name)
	}
	if _, err := b.run(ctx, "--layout-string", layout(spec), "attach", "--create-background", name); err != nil {
		return "", "", err
	}
	// The background server answers, at first with nothing, a moment before
	// its first pane lists.
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		panes, err := b.panes(ctx, name)
		if slices.ContainsFunc(panes, pane.terminal) {
			return mux.SessionID(name), name, nil
		}
		if time.Now().After(deadline) {
			return "", "", fmt.Errorf("start session %s: no pane listed: %v", name, err)
		}
	}
}

// freeName is the first number no session is called, as tmux names one.
func freeName(taken []string) string {
	for n := 0; ; n++ {
		if name := strconv.Itoa(n); !slices.Contains(taken, name) {
			return name
		}
	}
}

// layout is the KDL layout of a session's one tab.
func layout(spec mux.SessionSpec) string {
	var tabAttrs, paneAttrs, args string
	if spec.Window != "" {
		tabAttrs = " name=" + kdlString(spec.Window)
	}
	if spec.Dir != "" {
		paneAttrs += " cwd=" + kdlString(spec.Dir)
	}
	if command := mux.EnvCommand(spec.Command, spec.Env); len(command) > 0 {
		paneAttrs += " command=" + kdlString(command[0]) + " close_on_exit=true"
		if len(command) > 1 {
			quoted := make([]string, 0, len(command)-1)
			for _, arg := range command[1:] {
				quoted = append(quoted, kdlString(arg))
			}
			args = " { args " + strings.Join(quoted, " ") + "; }"
		}
	}
	return "layout { tab" + tabAttrs + " { pane" + paneAttrs + args + "; }; }"
}

// kdlString quotes s as a KDL string, whose escapes differ from Go's.
func kdlString(s string) string {
	var quoted strings.Builder
	quoted.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"', '\\':
			quoted.WriteByte('\\')
			quoted.WriteRune(r)
		case '\n':
			quoted.WriteString(`\n`)
		case '\r':
			quoted.WriteString(`\r`)
		case '\t':
			quoted.WriteString(`\t`)
		default:
			if r < 0x20 || r == 0x7f {
				fmt.Fprintf(&quoted, `\u{%x}`, r)
			} else {
				quoted.WriteRune(r)
			}
		}
	}
	quoted.WriteByte('"')
	return quoted.String()
}

// KillSession ends a session and forgets it, so Zellij keeps nothing of it
// to resurrect; one already gone is not an error.
func (b *Backend) KillSession(ctx context.Context, id mux.SessionID) error {
	live, exited, err := b.sessions(ctx)
	if err != nil {
		return err
	}
	name := string(id)
	if slices.Contains(live, name) {
		if _, err := b.run(ctx, "kill-session", name); err != nil && !missing(err) {
			return err
		}
	} else if !slices.Contains(exited, name) {
		return nil
	}
	if _, err := b.run(ctx, "delete-session", "--force", name); err != nil && !missing(err) {
		return err
	}
	return nil
}

func (b *Backend) SessionName(ctx context.Context, id mux.SessionID) (string, error) {
	live, _, err := b.sessions(ctx)
	if err != nil {
		return "", fmt.Errorf("read session %s: %w", id, err)
	}
	if !slices.Contains(live, string(id)) {
		return "", mux.ErrSessionGone
	}
	return string(id), nil
}

func (b *Backend) PanePaths(ctx context.Context, id mux.SessionID) ([]string, error) {
	panes, err := b.panes(ctx, string(id))
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, p := range panes {
		if p.terminal() && p.CWD != "" {
			paths = append(paths, p.CWD)
		}
	}
	return paths, nil
}

// Shell is the user's shell, which a Zellij pane with no command runs.
func (b *Backend) Shell(context.Context) (string, error) { return mux.UserShell(), nil }

// SplitPane opens a pane beside or below target. new-pane places a pane
// near the pane the CLI runs in, which $ZELLIJ_PANE_ID names. Zellij takes
// no size for a tiled pane, so spec.Size is not kept.
func (b *Backend) SplitPane(ctx context.Context, id mux.PaneID, spec mux.SplitSpec) (mux.PaneID, error) {
	session, number, ok := splitID(string(id), terminalPrefix)
	if !ok {
		return "", fmt.Errorf("%q is no Zellij pane", id)
	}
	direction := "down"
	if spec.Horizontal {
		direction = "right"
	}
	args := []string{"ZELLIJ_PANE_ID=" + strconv.Itoa(number), b.zellij, "--session", session, "action", "new-pane", "--near-current-pane", "--direction", direction}
	if spec.Dir != "" {
		args = append(args, "--cwd", spec.Dir)
	}
	if command := mux.EnvCommand(spec.Command, spec.Env); len(command) > 0 {
		args = append(append(args, "--close-on-exit", "--"), command...)
	}
	output, err := b.runner.Run(ctx, "env", args...)
	if missing(err) {
		return "", fmt.Errorf("%s: %w", session, mux.ErrSessionGone)
	}
	if err != nil {
		return "", err
	}
	created := strings.TrimSpace(string(output))
	number, err = strconv.Atoi(strings.TrimPrefix(created, terminalPrefix))
	if err != nil || !strings.HasPrefix(created, terminalPrefix) {
		return "", fmt.Errorf("zellij new-pane answered %q", output)
	}
	return paneID(session, number), nil
}

// SelectPane focuses pane, and makes it fill its tab when zoom.
func (b *Backend) SelectPane(ctx context.Context, id mux.PaneID, zoom bool) error {
	session, found, err := b.find(ctx, id)
	if err != nil {
		return err
	}
	if _, err := b.action(ctx, session, "focus-pane-id", terminalPrefix+strconv.Itoa(found.ID)); err != nil {
		return err
	}
	if zoom && !found.Fullscreen {
		_, err = b.action(ctx, session, "toggle-fullscreen")
	}
	return err
}
