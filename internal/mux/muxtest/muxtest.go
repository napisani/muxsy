// Package muxtest is an in-memory mux.Backend with every optional group, so
// packages that drive a multiplexer can be tested without tmux.
package muxtest

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"

	"github.com/napisani/muxsy/internal/mux"
)

// Backend answers from its fields and logs every change it is asked for.
type Backend struct {
	mu sync.Mutex

	// Sessions are what Snapshot reports.
	Sessions []mux.Session
	// Attached are the clients Clients reports.
	Attached []mux.Client
	// Current is the invoking client's session.
	Current mux.SessionID
	// Client is the client PaneClient reports for every pane.
	Client mux.ClientID
	// Paths, when set for a session, are what PanePaths reports for it, in
	// place of its panes' directories.
	Paths map[mux.SessionID][]string
	// Screens are what Capture and View return for each pane, and Cursors
	// where View says each pane's cursor is.
	Screens map[mux.PaneID]string
	Cursors map[mux.PaneID][2]int
	// Processes are each pane's root process; a pane not here runs the test
	// itself, so a report from the test comes from inside every pane.
	Processes map[mux.PaneID]int
	// Supports is the Backend's Caps; New supports every group.
	Supports mux.Caps
	// NewIDs are the ids CreateSession hands out, in order; after them it
	// numbers sessions $100, $101 and so on.
	NewIDs []mux.SessionID
	// Multiplexer names the multiplexer the Backend stands for, in its
	// InstanceID; empty is "muxtest". PeerHostNames are what PeerHosts says
	// its clients reach.
	Multiplexer   string
	PeerHostNames []string
	// Errs fails an operation. A key is an Operations entry's verb ("switch"),
	// or its verb and subject ("switch $2") to fail one target only.
	Errs map[string]error

	// Operations logs each change in order, such as "switch $1",
	// "create name=work dir=/home", "kill $2" or "set-global sort branch".
	Operations []string
	// Created are the specs CreateSession received.
	Created []mux.SessionSpec
	// Windows are the specs OpenHostWindow was given, in order.
	Windows []mux.SessionSpec
	// Spawned are the specs Spawn received.
	Spawned []mux.SpawnSpec
	// Pasted is the text Paste received, per pane.
	Pasted map[mux.PaneID][]string
	// Hook, when set, runs after each paste, Enter, key and typing, outside
	// the lock, as an agent redrawing its screen would.
	Hook func(operation string)
	// Boot is what BootID reports; Notifiers are the commands Notify
	// installed and not yet removed. Both need Supports to name the group.
	Boot      string
	Notifiers [][]string

	counter                int
	terminals              []*Terminal
	hostWindowDestinations map[mux.SessionID]string
}

var (
	_ mux.Backend        = (*Backend)(nil)
	_ mux.Sessions       = (*Backend)(nil)
	_ mux.ClientSwitcher = (*Backend)(nil)
	_ mux.Events         = (*Backend)(nil)
	_ mux.BootID         = (*Backend)(nil)
	_ mux.PeerSessions   = (*Backend)(nil)
)

// SetBoot stands for the server restarting, or starting when boot was empty.
func (b *Backend) SetBoot(boot string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.Boot = boot
}

func (b *Backend) BootID(context.Context) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.Boot, nil
}

// Notify logs "notify <command>"; remove logs "unnotify <command>".
func (b *Backend) Notify(_ context.Context, change mux.Change) (func(context.Context) error, error) {
	command := change.Command
	b.mu.Lock()
	defer b.mu.Unlock()
	line := strings.Join(command, " ")
	if err := b.record("notify " + line); err != nil {
		return nil, err
	}
	b.Notifiers = append(b.Notifiers, command)
	return func(context.Context) error {
		b.mu.Lock()
		defer b.mu.Unlock()
		b.Notifiers = slices.DeleteFunc(b.Notifiers, func(installed []string) bool { return strings.Join(installed, " ") == line })
		return b.record("unnotify " + line)
	}, nil
}

// Log is a copy of Operations, safe while the Backend is in use.
func (b *Backend) Log() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.Operations)
}

// Notified reports the commands installed now.
func (b *Backend) Notified() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.Notifiers)
}

// New returns a Backend that holds sessions and declares the optional groups
// most callers use: sessions, switching clients, host windows and keeping
// clients attached. Events, BootID and Terminals are implemented but declared only when
// a test sets them in Supports; a test needing splitting wraps the Backend.
// Contract checks it against what a real multiplexer does.
func New(sessions ...mux.Session) *Backend {
	return &Backend{Sessions: sessions, Supports: mux.Caps{Sessions: true, SwitchClient: true, HostWindows: true, KeepAttached: true, Guarded: true}}
}

// Session is a session id named name with one window and one pane.
func Session(id mux.SessionID, name string) mux.Session {
	return mux.Session{ID: id, Name: name, Windows: []mux.Window{{
		ID: mux.WindowID("@" + string(id)), Active: true, Panes: []mux.Pane{{ID: mux.PaneID("%" + string(id))}},
	}}}
}

// SetSessions replaces the sessions while the Backend may be in use.
func (b *Backend) SetSessions(sessions ...mux.Session) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.Sessions = sessions
}

// Switched is the session a client was last switched to.
func (b *Backend) Switched() mux.SessionID {
	b.mu.Lock()
	defer b.mu.Unlock()
	for index := len(b.Operations) - 1; index >= 0; index-- {
		if rest, ok := strings.CutPrefix(b.Operations[index], "switch "); ok {
			target, _, _ := strings.Cut(rest, " ")
			return mux.SessionID(target)
		}
	}
	return ""
}

// record logs operation and returns the error configured for it.
func (b *Backend) record(operation string) error {
	b.Operations = append(b.Operations, operation)
	verb, rest, _ := strings.Cut(operation, " ")
	subject, _, _ := strings.Cut(rest, " ")
	if err := b.Errs[verb+" "+subject]; err != nil {
		return err
	}
	return b.Errs[verb]
}

func (b *Backend) Instance() mux.InstanceID {
	if b.Multiplexer != "" {
		return mux.InstanceID(b.Multiplexer + "/default")
	}
	return "muxtest/default"
}

func (b *Backend) Caps() mux.Caps { return b.Supports }

func (b *Backend) Snapshot(context.Context) (mux.Topology, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.Errs["snapshot"]; err != nil {
		return mux.Topology{}, err
	}
	sessions := slices.Clone(b.Sessions)
	for index := range sessions {
		sessions[index].Windows = slices.Clone(sessions[index].Windows)
		for position := range sessions[index].Windows {
			sessions[index].Windows[position].Panes = slices.Clone(sessions[index].Windows[position].Panes)
		}
	}
	return mux.Topology{Instance: b.Instance(), Sessions: sessions}, nil
}

func (b *Backend) Spawn(_ context.Context, spec mux.SpawnSpec) (mux.PaneID, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.counter++
	pane := mux.PaneID(fmt.Sprintf("%%%d", 100+b.counter))
	if err := b.record(fmt.Sprintf("spawn %s dir=%s command=%s", spec.Session, spec.Dir, spec.Command)); err != nil {
		return "", err
	}
	index := slices.IndexFunc(b.Sessions, func(session mux.Session) bool { return session.ID == spec.Session })
	if index < 0 {
		return "", fmt.Errorf("spawn in %s: %w", spec.Session, mux.ErrSessionGone)
	}
	b.Spawned = append(b.Spawned, spec)
	window := mux.Window{ID: mux.WindowID("@" + string(pane)), Name: spec.Name, Panes: []mux.Pane{{ID: pane, Dir: spec.Dir}}}
	b.Sessions[index].Windows = append(b.Sessions[index].Windows, window)
	return pane, nil
}

func (b *Backend) Close(_ context.Context, pane mux.PaneID) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.record("close " + string(pane)); err != nil {
		return err
	}
	b.endTerminals(pane)
	for index := range b.Sessions {
		windows := b.Sessions[index].Windows
		for position := range windows {
			windows[position].Panes = slices.DeleteFunc(windows[position].Panes, func(found mux.Pane) bool { return found.ID == pane })
		}
		b.Sessions[index].Windows = slices.DeleteFunc(windows, func(window mux.Window) bool { return len(window.Panes) == 0 })
	}
	b.Sessions = slices.DeleteFunc(b.Sessions, func(session mux.Session) bool { return len(session.Windows) == 0 })
	return nil
}

func (b *Backend) Paste(_ context.Context, pane mux.PaneID, text []byte) error {
	operation := "paste " + string(pane)
	b.mu.Lock()
	err := b.record(operation)
	if err == nil {
		if b.Pasted == nil {
			b.Pasted = make(map[mux.PaneID][]string)
		}
		b.Pasted[pane] = append(b.Pasted[pane], string(text))
	}
	hook := b.Hook
	b.mu.Unlock()
	if err == nil && hook != nil {
		hook(operation)
	}
	return err
}

func (b *Backend) Submit(_ context.Context, pane mux.PaneID) error {
	operation := "submit " + string(pane)
	b.mu.Lock()
	err := b.record(operation)
	hook := b.Hook
	b.mu.Unlock()
	if err == nil && hook != nil {
		hook(operation)
	}
	return err
}

// Keys logs "keys PANE K1 K2", and Type "type PANE TEXT".
func (b *Backend) Keys(_ context.Context, pane mux.PaneID, keys []string) error {
	return b.input("keys " + string(pane) + " " + strings.Join(keys, " "))
}

func (b *Backend) Type(_ context.Context, pane mux.PaneID, text string) error {
	return b.input("type " + string(pane) + " " + text)
}

func (b *Backend) input(operation string) error {
	b.mu.Lock()
	err := b.record(operation)
	hook := b.Hook
	b.mu.Unlock()
	if err == nil && hook != nil {
		hook(operation)
	}
	return err
}

func (b *Backend) Capture(_ context.Context, pane mux.PaneID, _ int) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.Errs["capture"]; err != nil {
		return "", err
	}
	return b.Screens[pane], nil
}

// Preview returns the screen of the first pane of window, or of session's
// active window, else of its first.
func (b *Backend) Preview(_ context.Context, session mux.SessionID, window mux.WindowID, pane mux.PaneID) (mux.PaneID, string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.Errs["preview"]; err != nil {
		return "", "", err
	}
	var found *mux.Window
	for index := range b.Sessions {
		if b.Sessions[index].ID != session {
			continue
		}
		for position := range b.Sessions[index].Windows {
			candidate := &b.Sessions[index].Windows[position]
			if len(candidate.Panes) == 0 || (window != "" && candidate.ID != window) {
				continue
			}
			if found == nil || (window == "" && candidate.Active && !found.Active) {
				found = candidate
			}
		}
	}
	if found == nil {
		return "", "", fmt.Errorf("%s %s: %w", session, window, mux.ErrSessionGone)
	}
	shown := found.Panes[0].ID
	for _, candidate := range found.Panes {
		if candidate.ID == pane || (pane == "" && candidate.Active) {
			shown = candidate.ID
		}
	}
	if pane != "" && shown != pane {
		return "", "", fmt.Errorf("%s %s: %w", window, pane, mux.ErrSessionGone)
	}
	return shown, b.Screens[shown], nil
}

func (b *Backend) Process(_ context.Context, pane mux.PaneID) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if pid, ok := b.Processes[pane]; ok {
		return pid, nil
	}
	return os.Getpid(), nil
}

// WriteIfShown writes inputs as Paste, Keys and Type do, only while pane's
// screen and cursor hash as seen's.
func (b *Backend) WriteIfShown(ctx context.Context, pane mux.PaneID, seen mux.View, inputs []mux.Input) (bool, error) {
	current, err := b.View(ctx, pane)
	if err != nil || current.InputDisabled || current.InMode || current.Hash() != seen.Hash() {
		return false, err
	}
	for _, input := range inputs {
		switch {
		case len(input.Keys) > 0:
			err = b.Keys(ctx, pane, input.Keys)
		case input.Bracketed:
			err = b.Paste(ctx, pane, []byte(input.Text))
		default:
			err = b.Type(ctx, pane, input.Text)
		}
		if err != nil {
			return true, err
		}
	}
	return true, nil
}

func (b *Backend) View(_ context.Context, pane mux.PaneID) (mux.View, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.Errs["view"]; err != nil {
		return mux.View{}, err
	}
	cursor := b.Cursors[pane]
	return mux.ParseView(b.Screens[pane], cursor[0], cursor[1]), nil
}

// SetScreen replaces a pane's screen and cursor while the Backend may be in
// use.
func (b *Backend) SetScreen(pane mux.PaneID, screen string, x, y int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.Screens == nil {
		b.Screens = make(map[mux.PaneID]string)
	}
	if b.Cursors == nil {
		b.Cursors = make(map[mux.PaneID][2]int)
	}
	b.Screens[pane], b.Cursors[pane] = screen, [2]int{x, y}
}

// OpenHostWindow creates a session as CreateSession does, and records its
// spec in Windows too.
func (b *Backend) OpenHostWindow(ctx context.Context, name, destination string, command []string) (mux.SessionID, error) {
	spec := mux.SessionSpec{Name: name, Command: command}
	id, _, err := b.CreateSession(ctx, spec)
	if err != nil {
		return "", err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.Windows = append(b.Windows, spec)
	if b.hostWindowDestinations == nil {
		b.hostWindowDestinations = make(map[mux.SessionID]string)
	}
	b.hostWindowDestinations[id] = destination
	return id, nil
}

func (b *Backend) HostWindowDestination(_ context.Context, id mux.SessionID) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.hostWindowDestinations[id], nil
}

func (b *Backend) CreateSession(_ context.Context, spec mux.SessionSpec) (mux.SessionID, string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.Created = append(b.Created, spec)
	if err := b.record(fmt.Sprintf("create name=%s dir=%s", spec.Name, spec.Dir)); err != nil {
		return "", "", err
	}
	if spec.Name != "" && slices.ContainsFunc(b.Sessions, func(session mux.Session) bool { return session.Name == spec.Name }) {
		return "", "", fmt.Errorf("duplicate session: %s", spec.Name)
	}
	var id mux.SessionID
	if len(b.NewIDs) > 0 {
		id, b.NewIDs = b.NewIDs[0], b.NewIDs[1:]
	} else {
		b.counter++
		id = mux.SessionID(fmt.Sprintf("$%d", 99+b.counter))
	}
	session := Session(id, spec.Name)
	session.Windows[0].Name, session.Windows[0].Panes[0].Dir = spec.Window, spec.Dir
	b.Sessions = append(b.Sessions, session)
	return id, spec.Name, nil
}

func (b *Backend) KillSession(_ context.Context, id mux.SessionID) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.record("kill " + string(id)); err != nil {
		return err
	}
	b.Sessions = slices.DeleteFunc(b.Sessions, func(session mux.Session) bool { return session.ID == id })
	delete(b.hostWindowDestinations, id)
	return nil
}

func (b *Backend) SessionName(_ context.Context, id mux.SessionID) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, session := range b.Sessions {
		if session.ID == id {
			return session.Name, nil
		}
	}
	return "", mux.ErrSessionGone
}

func (b *Backend) PanePaths(_ context.Context, id mux.SessionID) ([]string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.Errs["paths"]; err != nil {
		return nil, err
	}
	if paths, ok := b.Paths[id]; ok {
		return slices.Clone(paths), nil
	}
	var paths []string
	for _, session := range b.Sessions {
		if session.ID != id {
			continue
		}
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

// KeepAttached logs "keep-attached <id>".
func (b *Backend) KeepAttached(_ context.Context, id mux.SessionID) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.record("keep-attached " + string(id))
}

// Clients reports Attached, with each client on the session it was last
// switched to.
func (b *Backend) Clients(context.Context) ([]mux.Client, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.Errs["clients"]; err != nil {
		return nil, err
	}
	return slices.Clone(b.Attached), nil
}

// SetClients replaces the attached clients while the Backend may be in use.
func (b *Backend) SetClients(clients ...mux.Client) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.Attached = clients
}

func (b *Backend) PaneClient(context.Context, mux.PaneID) (mux.ClientID, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.Errs["client"]; err != nil {
		return "", err
	}
	return b.Client, nil
}

func (b *Backend) CurrentSession(context.Context, mux.ClientID) (mux.SessionID, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.Errs["current"]; err != nil {
		return "", err
	}
	return b.Current, nil
}

// SelectWindow logs "select <window>".
func (b *Backend) SelectWindow(_ context.Context, window mux.WindowID) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.record("select " + string(window))
}

// SwitchClient logs "switch <id>", followed by the client when one is named.
// A named client in Attached moves to id.
// PeerHosts is PeerHostNames.
func (b *Backend) PeerHosts(context.Context) ([]string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.PeerHostNames), nil
}

// ShowPeerSession logs "show-peer <session> <window> <client>".
func (b *Backend) ShowPeerSession(_ context.Context, client mux.ClientID, id mux.SessionID, window mux.WindowID) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.record("show-peer " + string(id) + " " + string(window) + " " + string(client))
}

func (b *Backend) SwitchClient(_ context.Context, client mux.ClientID, id mux.SessionID) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	operation := "switch " + string(id)
	if client != "" {
		operation += " " + string(client)
	}
	if err := b.record(operation); err != nil {
		return err
	}
	for index := range b.Attached {
		if b.Attached[index].ID == client {
			b.Attached[index].Session = id
			return nil
		}
	}
	b.Current = id
	return nil
}
