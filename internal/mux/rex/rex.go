// Package rex is the Rex implementation of mux.Backend, and the only package
// that knows Rex's API, its key names and its CLI. It drives a Rex server
// through the rex executable: one API call per operation, and one Lua script
// that reads the whole topology.
package rex

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/napisani/muxsy/internal/command"
	"github.com/napisani/muxsy/internal/mux"
)

// Backend runs rex through one Runner against one Rex server. It keeps no
// muxsy settings in Rex: the daemon's store holds them.
type Backend struct {
	runner command.Runner
	// rex is the rex executable, and server the address of the server it
	// reaches; empty is the user's own server.
	rex, server string
}

var (
	_ mux.Backend  = (*Backend)(nil)
	_ mux.Sessions = (*Backend)(nil)
	_ mux.Splitter = (*Backend)(nil)
	_ mux.BootID   = (*Backend)(nil)
	_ mux.Events   = (*Backend)(nil)

	_ mux.ClientSwitcher = (*Backend)(nil)
	_ mux.PeerSessions   = (*Backend)(nil)
)

// New returns a Backend for the Rex server at server, reached through the
// rex executable; an empty server is the user's own.
func New(runner command.Runner, rex, server string) *Backend {
	return &Backend{runner: runner, rex: rex, server: server}
}

//go:embed snapshot.lua
var snapshotScript string

// terminal is the creator of Rex's terminal blocks, whose methods read and
// type into a terminal, and shell its flavor.
const (
	terminal = "com.superlogical.terminal"
	shell    = terminal + ".shell"
)

// The rex executable's exit statuses that mean something here.
const (
	exitNotFound    = 3
	exitUnreachable = 4
)

// run runs rex with args. A read never starts a server, so a host whose Rex
// server is down shows no sessions rather than starting one.
func (b *Backend) run(ctx context.Context, start bool, args ...string) ([]byte, error) {
	base := []string{"--autostart=" + strconv.FormatBool(start)}
	if b.server != "" {
		base = append(base, "-S", b.server)
	}
	return b.runner.Run(ctx, b.rex, append(base, args...)...)
}

// call calls an API method with params and decodes its result into result,
// unless result is nil. A method that acts on a session is scoped to it by
// scope, a session's id or a block's, which names the block's session: the
// connection must be attached to a session to read or change it, which the
// CLI does for the scope it is given.
//
// CONTRACT: encoding/json's Marshal and Unmarshal take params and result as any.
func (b *Backend) call(ctx context.Context, start bool, scope, method string, params, result any) error {
	body, err := json.Marshal(params)
	if err != nil {
		return err
	}
	args := []string{"api", "call"}
	if scope != "" {
		args = append(args, "-s", scope)
	}
	output, err := b.run(ctx, start, append(args, method, string(body))...)
	if err != nil {
		return err
	}
	if result == nil {
		return nil
	}
	if err := json.Unmarshal(output, result); err != nil {
		return fmt.Errorf("read %s's result: %w", method, err)
	}
	return nil
}

// terminalCall calls one of a terminal block's methods.
//
// CONTRACT: encoding/json's Marshal and Unmarshal take args and result as any.
func (b *Backend) terminalCall(ctx context.Context, pane mux.PaneID, method string, args, result any) error {
	if args == nil {
		args = struct{}{}
	}
	return b.call(ctx, false, string(pane), terminal+"."+method, map[string]any{"block_id": pane, "args": args}, result)
}

// errGone is a window or block Rex no longer has.
var errGone = errors.New("no such Rex window or block")

// targetSession is the session that holds a window or a block, by kind: a
// window cannot scope a call itself, and a connection of muxsy's own must
// attach to the session.
func (b *Backend) targetSession(ctx context.Context, kind, id string) (string, error) {
	var resolved struct {
		Results list[struct {
			Status string `json:"status"`
			Target struct {
				SessionID string `json:"session_id"`
			} `json:"target"`
		}] `json:"results"`
	}
	query := map[string]any{"kinds": []string{kind}, "queries": []string{id}}
	if err := b.call(ctx, false, "", "target.resolve", query, &resolved); err != nil {
		return "", err
	}
	if len(resolved.Results) == 0 || resolved.Results[0].Status != "resolved" || resolved.Results[0].Target.SessionID == "" {
		return "", fmt.Errorf("%s: %w", id, errGone)
	}
	return resolved.Results[0].Target.SessionID, nil
}

// exitCode is the rex executable's exit status, or 0 when err is no exit.
func exitCode(err error) int {
	var exit *command.ExitError
	if errors.As(err, &exit) {
		return exit.Code
	}
	return 0
}

func notFound(err error) bool {
	var exit *command.ExitError
	return errors.As(err, &exit) && (exit.Code == exitNotFound || strings.Contains(exit.Stderr, "not_found"))
}

func (b *Backend) Instance() mux.InstanceID {
	if b.server != "" {
		return mux.InstanceID("rex/" + b.server)
	}
	return "rex/default"
}

func (b *Backend) Caps() mux.Caps {
	return mux.Caps{Sessions: true, Split: true, BootID: true, Events: true, SwitchClient: true, PeerSessions: true, Terminals: true}
}

// Snapshot reads every session in one Lua script.
func (b *Backend) Snapshot(ctx context.Context) (mux.Topology, error) {
	read, err := b.snapshot(ctx, "")
	if exitCode(err) == exitUnreachable {
		return mux.Topology{Instance: b.Instance()}, nil
	}
	if err != nil {
		return mux.Topology{}, err
	}
	return topologyOf(read, b.Instance()), nil
}

// snapshot runs snapshot.lua, for one session when session is set.
func (b *Backend) snapshot(ctx context.Context, session mux.SessionID) (snapshot, error) {
	args := map[string]any{}
	if session != "" {
		args["session_id"] = session
	}
	encoded, err := json.Marshal(args)
	if err != nil {
		return snapshot{}, err
	}
	output, err := b.run(ctx, false, "do", "-e", snapshotScript, "--args", string(encoded))
	if err != nil {
		return snapshot{}, err
	}
	var read snapshot
	if err := json.Unmarshal(output, &read); err != nil {
		return snapshot{}, fmt.Errorf("read the Rex snapshot: %w", err)
	}
	return read, nil
}

// terminalOptions are a shell terminal block's options.
type terminalOptions struct {
	Command []string `json:"command,omitempty"`
	CWD     string   `json:"cwd,omitempty"`
	Size    *size    `json:"size,omitempty"`
}

// options are a terminal block's options for command, dir and env, which a
// block cannot set: env starts command, or the user's shell, with them.
func options(command []string, dir string, env map[string]string) terminalOptions {
	if len(env) > 0 {
		prefix := []string{"env"}
		for _, name := range slices.Sorted(maps.Keys(env)) {
			prefix = append(prefix, name+"="+env[name])
		}
		if len(command) == 0 {
			command = []string{userShell(), "-l"}
		}
		command = append(prefix, command...)
	}
	return terminalOptions{Command: command, CWD: dir}
}

// layout is a layout of one terminal block.
type layout struct {
	Block struct {
		Flavor  string          `json:"flavor"`
		Options terminalOptions `json:"options"`
	} `json:"block"`
}

func block(opts terminalOptions) layout {
	var one layout
	one.Block.Flavor, one.Block.Options = shell, opts
	return one
}

// created is the result of a call that makes blocks.
type created struct {
	WindowID string   `json:"window_id"`
	BlockIDs []string `json:"block_ids"`
}

func (c created) pane() (mux.PaneID, error) {
	if len(c.BlockIDs) == 0 {
		return "", errors.New("rex made no block")
	}
	return mux.PaneID(c.BlockIDs[0]), nil
}

func (b *Backend) Spawn(ctx context.Context, spec mux.SpawnSpec) (mux.PaneID, error) {
	params := map[string]any{"session_id": spec.Session, "layout": block(options(spec.Command, spec.Dir, spec.Env)), "focus": false}
	if spec.Name != "" {
		params["window_label"] = spec.Name
	}
	var made created
	if err := b.call(ctx, false, string(spec.Session), "session.new_window", params, &made); err != nil {
		if notFound(err) {
			return "", fmt.Errorf("spawn in %s: %w", spec.Session, mux.ErrSessionGone)
		}
		return "", err
	}
	return made.pane()
}

func (b *Backend) SplitPane(ctx context.Context, target mux.PaneID, spec mux.SplitSpec) (mux.PaneID, error) {
	params := map[string]any{
		"anchor_id": target, "direction": "vertical", "side": "after",
		"layout": block(options(spec.Command, spec.Dir, spec.Env)),
	}
	if spec.Horizontal {
		params["direction"] = "horizontal"
	}
	if spec.Size > 0 {
		params["ratio"] = 1 - float64(spec.Size)/100
	}
	var made created
	if err := b.call(ctx, false, string(target), "session.new_split", params, &made); err != nil {
		return "", err
	}
	return made.pane()
}

// Shell is the user's login shell, which a Rex terminal with no command runs.
func (b *Backend) Shell(context.Context) (string, error) { return userShell(), nil }

func userShell() string {
	if shell := os.Getenv("SHELL"); shell != "" {
		return shell
	}
	return "/bin/sh"
}

func (b *Backend) SelectPane(ctx context.Context, pane mux.PaneID, zoom bool) error {
	if err := b.call(ctx, false, string(pane), "session.focus_block", map[string]any{"block_id": pane}, nil); err != nil {
		return err
	}
	if !zoom {
		return nil
	}
	return b.call(ctx, false, string(pane), "session.zoom_block", map[string]any{"block_id": pane, "zoom": true}, nil)
}

func (b *Backend) Close(ctx context.Context, pane mux.PaneID) error {
	return b.call(ctx, false, string(pane), "block.close", map[string]any{"block_id": pane}, nil)
}

// Paste sends a paste event, which the terminal brackets only when the
// program asked, keeping line feeds as they are.
func (b *Backend) Paste(ctx context.Context, pane mux.PaneID, text []byte) error {
	event := map[string]any{"type": "paste", "payload": map[string]any{"text": string(text)}}
	return b.call(ctx, false, string(pane), "block.event", map[string]any{"block_id": pane, "event": event}, nil)
}

// Type types text as keystrokes, unbracketed.
func (b *Backend) Type(ctx context.Context, pane mux.PaneID, text string) error {
	return b.terminalCall(ctx, pane, "write", map[string]any{"data": text}, nil)
}

// keyNames are tmux's key names, as agent.input takes them, in Rex's.
var keyNames = map[string]string{
	"Enter": "enter", "Escape": "escape", "Tab": "tab", "BTab": "shift+tab", "Space": "space", "BSpace": "backspace",
	"Up": "up", "Down": "down", "Left": "left", "Right": "right", "Home": "home", "End": "end",
	"PageUp": "pageup", "PageDown": "pagedown",
}

// Keys presses keys through rex send-key, which sends each straight to the
// terminal, past the key bindings of the user's Rex config.
func (b *Backend) Keys(ctx context.Context, pane mux.PaneID, keys []string) error {
	args := []string{"send-key", "-b", string(pane)}
	for _, key := range keys {
		name, ok := keyNames[key]
		if !ok {
			return fmt.Errorf("muxsy knows no Rex key for %q", key)
		}
		args = append(args, name)
	}
	_, err := b.run(ctx, false, args...)
	return err
}

func (b *Backend) Submit(ctx context.Context, pane mux.PaneID) error {
	return b.Keys(ctx, pane, []string{"Enter"})
}

// Process is the pid of the program the terminal started, usually a shell;
// on macOS, login, which runs it.
func (b *Backend) Process(ctx context.Context, pane mux.PaneID) (int, error) {
	var running process
	if err := b.terminalCall(ctx, pane, "process", nil, &running); err != nil {
		return 0, err
	}
	if running.Child == nil {
		return 0, fmt.Errorf("%s runs no process", pane)
	}
	return running.Child.PID, nil
}

// screen is a terminal's visible screen and up to above rows over it, as
// escape sequences, and the column and row of its cursor on the screen, from
// zero. Rex's escape sequences hold the whole scrollback and every row of the
// screen, blank ones too, so the screen is their last rows.
func (b *Backend) screen(ctx context.Context, pane mux.PaneID, above int) (string, int, int, error) {
	var cells size
	if err := b.terminalCall(ctx, pane, "size", nil, &cells); err != nil {
		return "", 0, 0, err
	}
	var formatted struct {
		Content string `json:"content"`
	}
	if err := b.terminalCall(ctx, pane, "format", map[string]any{"format": "vt", "extra_cursor": true}, &formatted); err != nil {
		return "", 0, 0, err
	}
	text, x, y := cursor(formatted.Content)
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	if keep := cells.Rows + max(above, 0); cells.Rows > 0 && len(lines) > keep {
		lines = lines[len(lines)-keep:]
	}
	return strings.Join(lines, "\n"), x, y, nil
}

// cursor splits the cursor position Rex writes last, as ESC [ row ; col H,
// from a screen's escape sequences, and returns it from zero.
func cursor(content string) (string, int, int) {
	content = strings.TrimRight(content, "\n")
	cut := strings.LastIndex(content, "\x1b[")
	if cut < 0 || !strings.HasSuffix(content, "H") {
		return content, 0, 0
	}
	row, col, ok := strings.Cut(content[cut+2:len(content)-1], ";")
	y, rowErr := strconv.Atoi(row)
	x, colErr := strconv.Atoi(col)
	if !ok || rowErr != nil || colErr != nil {
		return content, 0, 0
	}
	// The line breaks before the cursor are the screen's blank rows.
	return content[:cut], max(x-1, 0), max(y-1, 0)
}

func (b *Backend) View(ctx context.Context, pane mux.PaneID) (mux.View, error) {
	styled, x, y, err := b.screen(ctx, pane, 0)
	if err != nil {
		return mux.View{}, err
	}
	return mux.ParseView(styled, x, y), nil
}

// Preview reads pane, else the active pane of window, or of the window
// session shows.
func (b *Backend) Preview(ctx context.Context, session mux.SessionID, window mux.WindowID, pane mux.PaneID) (mux.PaneID, string, error) {
	var current view
	if err := b.call(ctx, false, string(session), "session.view", map[string]any{"session_id": session}, &current); err != nil {
		if notFound(err) {
			return "", "", fmt.Errorf("%s: %w", session, mux.ErrSessionGone)
		}
		return "", "", err
	}
	if window == "" {
		window = mux.WindowID(current.ActiveWindowID)
	}
	if pane != "" {
		styled, _, _, err := b.screen(ctx, pane, 0)
		return pane, styled, err
	}
	for _, w := range current.Windows {
		if shown := w.shown(); w.WindowID == string(window) && shown != "" {
			styled, _, _, err := b.screen(ctx, mux.PaneID(shown), 0)
			return mux.PaneID(shown), styled, err
		}
	}
	return "", "", fmt.Errorf("%s %s: %w", session, window, mux.ErrSessionGone)
}

// Capture is the screen and up to history rows above it, as drawn. Rex's
// plain text drops the screen's blank rows at the bottom, which would let
// that much history in, so the rows come from its escape sequences instead.
func (b *Backend) Capture(ctx context.Context, pane mux.PaneID, history int) (string, error) {
	styled, _, _, err := b.screen(ctx, pane, history)
	if err != nil {
		return "", err
	}
	return mux.ParseView(styled, 0, 0).Screen + "\n", nil
}

// CreateSession makes a session with one window running spec's command. A
// Rex session may share a label with another, so a name in use is refused
// here, as tmux refuses it.
func (b *Backend) CreateSession(ctx context.Context, spec mux.SessionSpec) (mux.SessionID, string, error) {
	if spec.Name != "" {
		taken, err := b.labelTaken(ctx, spec.Name)
		if err != nil {
			return "", "", err
		}
		if taken {
			return "", "", fmt.Errorf("duplicate session: %s", spec.Name)
		}
	}
	opts := options(spec.Command, spec.Dir, spec.Env)
	if spec.Width > 0 && spec.Height > 0 {
		opts.Size = &size{Columns: spec.Width, Rows: spec.Height}
	}
	initial := map[string]any{"layout": block(opts)}
	if spec.Window != "" {
		initial["window_label"] = spec.Window
	}
	params := map[string]any{"initial_windows": []any{initial}}
	if spec.Name != "" {
		params["label"] = spec.Name
	}
	var made struct {
		SessionID string `json:"session_id"`
	}
	if err := b.call(ctx, true, "", "session.create", params, &made); err != nil {
		return "", "", err
	}
	id := mux.SessionID(made.SessionID)
	name, err := b.SessionName(ctx, id)
	if err != nil {
		return "", "", err
	}
	return id, name, nil
}

// labelled is a session.list entry, as much of it as muxsy reads.
type labelled struct {
	Label string `json:"label"`
}

func (b *Backend) labelTaken(ctx context.Context, label string) (bool, error) {
	var listed struct {
		Sessions list[labelled] `json:"sessions"`
	}
	err := b.call(ctx, false, "", "session.list", struct{}{}, &listed)
	if exitCode(err) == exitUnreachable {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(listed.Sessions, func(s labelled) bool { return s.Label == label }), nil
}

// KillSession treats a session that no longer exists as already killed.
func (b *Backend) KillSession(ctx context.Context, id mux.SessionID) error {
	err := b.call(ctx, false, string(id), "session.destroy", map[string]any{"session_id": id}, nil)
	if err == nil || notFound(err) || exitCode(err) == exitUnreachable {
		return nil
	}
	return err
}

func (b *Backend) SessionName(ctx context.Context, id mux.SessionID) (string, error) {
	var current view
	err := b.call(ctx, false, string(id), "session.view", map[string]any{"session_id": id}, &current)
	if notFound(err) || exitCode(err) == exitUnreachable {
		return "", mux.ErrSessionGone
	}
	if err != nil {
		return "", fmt.Errorf("read session %s: %w", id, err)
	}
	return current.Label, nil
}

func (b *Backend) PanePaths(ctx context.Context, id mux.SessionID) ([]string, error) {
	read, err := b.snapshot(ctx, id)
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, session := range topologyOf(read, b.Instance()).Sessions {
		for _, window := range session.Windows {
			for _, pane := range window.Panes {
				if pane.Dir != "" {
					paths = append(paths, pane.Dir)
				}
			}
		}
	}
	return paths, nil
}

// BootID is the Rex server's instance, new each time the server starts; empty
// while none runs.
func (b *Backend) BootID(ctx context.Context) (string, error) {
	var status struct {
		InstanceID string `json:"instance_id"`
	}
	err := b.call(ctx, false, "", "server.status", struct{}{}, &status)
	if exitCode(err) == exitUnreachable {
		return "", nil
	}
	return status.InstanceID, err
}
