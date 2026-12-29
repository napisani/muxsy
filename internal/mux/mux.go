// Package mux is the seam between muxsy and a terminal multiplexer. Every
// multiplexer provides Backend, the floor muxsy cannot work without; the
// optional groups below are features only some multiplexers have, declared in
// Caps and reached through SessionsOf, SwitcherOf, EventsOf, TerminalsOf and
// the like.
//
// A Backend speaks to one multiplexer server. muxsy watches one server on a
// host, tmux's default or Rex's, as init.lua picks; a second server (tmux -L
// work) would be a second Backend with its own InstanceID, and state is keyed
// by instance for that reason.
package mux

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// InstanceID names one multiplexer server, such as "tmux/default".
type InstanceID string

// Multiplexer is the multiplexer the server runs, such as "tmux".
func (id InstanceID) Multiplexer() string {
	name, _, _ := strings.Cut(string(id), "/")
	return name
}

// SessionID is the multiplexer's own id for a session, such as tmux's "$3".
type SessionID string

// PaneID is the multiplexer's own id for a pane, such as tmux's "%12".
type PaneID string

// ClientID names a terminal attached to the multiplexer, such as tmux's
// "/dev/ttys004". The empty ClientID is the client the caller runs inside.
type ClientID string

// NoClient is no client at all, which a multiplexer never names one: a call
// with it acts for no terminal, as one another host forwards does.
const NoClient ClientID = "-"

// Backend is what every multiplexer must provide.
type Backend interface {
	Instance() InstanceID
	Caps() Caps
	// Snapshot reads the server's sessions, windows and panes. A server that
	// is not running has no sessions and is not an error.
	Snapshot(ctx context.Context) (Topology, error)
	// Spawn starts a pane running spec.Command in a new window of spec.Session.
	Spawn(ctx context.Context, spec SpawnSpec) (PaneID, error)
	Close(ctx context.Context, pane PaneID) error
	// Paste types text into the pane as one bracketed paste where the program
	// in it asked for one, with line feeds kept. It does not press Enter.
	Paste(ctx context.Context, pane PaneID, text []byte) error
	// Submit presses Enter in the pane.
	Submit(ctx context.Context, pane PaneID) error
	// Keys presses keys in the pane, in order, each named as tmux's
	// send-keys names it, such as Enter, Up or BSpace.
	Keys(ctx context.Context, pane PaneID, keys []string) error
	// Type types text into the pane as keystrokes, with no bracketed paste
	// around it and no Enter after it.
	Type(ctx context.Context, pane PaneID, text string) error
	// Capture returns the pane's visible screen without escape sequences, plus
	// up to history lines above it.
	Capture(ctx context.Context, pane PaneID, history int) (string, error)
	// View is the pane's visible screen row for row as drawn, wrapped lines
	// not joined, and its cursor, read together.
	View(ctx context.Context, pane PaneID) (View, error)
	// Preview names pane, else the active pane of window, or of the window
	// session shows when window is empty, and returns its visible screen with
	// colors as escape sequences. The caller checks pane belongs to session.
	Preview(ctx context.Context, session SessionID, window WindowID, pane PaneID) (PaneID, string, error)
	// Process is the pid of the program the pane runs, the root of every
	// process started in it.
	Process(ctx context.Context, pane PaneID) (int, error)
}

// PaneRestart keeps the pane while its root process quits, then launches a replacement.
type PaneRestart struct {
	Pane PaneID
	PID  int
	Seen View
	Quit []string
	Next SpawnSpec
}

// AgentEnv identifies a managed launch across sessions, windows and splits.
const AgentEnv = "MUXSY_AGENT"

// FailedPane identifies one exited launch, not just a potentially reused pane.
type FailedPane struct {
	Last    bool
	Session SessionID
	Pane    PaneID
	Run     string
}

// PaneRecovery acts only while the dead pane still belongs to the named launch.
type PaneRecovery interface {
	RecoverPane(ctx context.Context, failed FailedPane, next SpawnSpec) error
	DismissPane(ctx context.Context, failed FailedPane) error
	Shell(ctx context.Context) (string, error)
}

// PaneRestarter is optional: only backends that can stop on a checked screen
// and preserve the pane may replace a run in place.
type PaneRestarter interface {
	// A nonempty warning does not undo a successful launch.
	RestartPane(ctx context.Context, restart PaneRestart, exited func()) (warning string, err error)
}

// View is a pane's screen, cursor and input state.
type View struct {
	Screen string
	// Styled is Screen with its colors, as escape sequences.
	Styled string
	// Typed is Screen with faint text blanked: agents draw a composer's
	// placeholder faint, and typed text never is.
	Typed string
	// X is the cursor's column and Y its row, from zero.
	X, Y int
	// InputDisabled means the multiplexer discards input to this pane.
	InputDisabled bool
	// InMode means a mode of the multiplexer's own, such as tmux's copy mode,
	// takes the pane's keys while Screen still shows the program.
	InMode bool
}

// Caps lists the optional groups a Backend supports. It is fixed for the
// life of the Backend.
type Caps struct {
	Sessions     bool
	SwitchClient bool
	Events       bool
	BootID       bool
	Attach       bool
	HostWindows  bool
	KeepAttached bool
	Split        bool
	PeerSessions bool
	Terminals    bool
	Guarded      bool
	// RestoresItself is a multiplexer that brings its own sessions back
	// after its server restarts, which muxsy must then leave alone.
	RestoresItself bool
}

// BootID names one run of the multiplexer server, so a watcher sees when the
// server restarted and lost what was set up in it.
type BootID interface {
	// BootID is empty while no server runs.
	BootID(ctx context.Context) (string, error)
}

// Events tells a watcher when sessions, windows or panes change, so it need
// not poll for every change.
type Events interface {
	// Notify reports each change from now on through change, first removing
	// what an earlier Notify with the same command left behind, as a crash
	// would. remove stops it.
	Notify(ctx context.Context, change Change) (remove func(context.Context) error, err error)
}

// Change is how a change reaches the watcher: a multiplexer that runs a
// program on each change runs Command, without a shell; one that streams its
// changes to muxsy calls Func.
type Change struct {
	Command []string
	Func    func()
}

// Sessions creates and removes whole sessions.
type Sessions interface {
	// CreateSession returns the new session's id and the name the
	// multiplexer recorded for it.
	CreateSession(ctx context.Context, spec SessionSpec) (SessionID, string, error)
	// KillSession removes a session; one that is already gone is not an error.
	KillSession(ctx context.Context, id SessionID) error
	// SessionName returns a session's live name, or ErrSessionGone.
	SessionName(ctx context.Context, id SessionID) (string, error)
	// PanePaths lists the working directory of every pane of a session.
	PanePaths(ctx context.Context, id SessionID) ([]string, error)
}

// SessionNamer is a multiplexer that keeps a session's name other than as
// it was given.
type SessionNamer interface {
	// StoredName is name as the multiplexer would keep a session's.
	StoredName(name string) string
}

// StoredName is name as backend keeps a session's: as given, unless it is a
// SessionNamer.
func StoredName(backend Backend, name string) string {
	if namer, ok := backend.(SessionNamer); ok {
		return namer.StoredName(name)
	}
	return name
}

// ClientKeeper keeps a session's clients attached when it is destroyed.
type ClientKeeper interface {
	// KeepAttached makes the clients showing a session move to another
	// session when it is destroyed, rather than detach.
	KeepAttached(ctx context.Context, id SessionID) error
}

// Attacher attaches a terminal to a session: what a terminal on another
// host runs to show this host's sessions.
type Attacher interface {
	// Attach is the program that makes the calling terminal a client of
	// session, run in place of the calling process.
	Attach(session SessionID) (Attach, error)
}

// Attach is a program to run in place of the calling process.
type Attach struct {
	// Path is the program; Args its arguments, the first being its name.
	Path string
	Args []string
	// Unset are the environment variables to drop, which would otherwise
	// tell the client it runs inside the multiplexer.
	Unset []string
}

// HostWindows draws windows onto other hosts: hidden sessions, each running
// the command that attaches to another host, that show only that host.
type HostWindows interface {
	// OpenHostWindow starts the hidden session called name running command.
	// The window keeps no prefix or status of its own and passes every key
	// to command; a failed command stays on screen, and a clean exit
	// returns the client to its previous session.
	OpenHostWindow(ctx context.Context, name, destination string, command []string) (SessionID, error)
	// HostWindowDestination reads the route stored on the window, even after
	// a daemon restart. An unmarked window has no destination.
	HostWindowDestination(ctx context.Context, id SessionID) (string, error)
}

// PeerSessions shows another host's sessions in this host's clients, which
// reach that host's server of the same multiplexer themselves.
type PeerSessions interface {
	// ShowPeerSession makes client show a peer's session, at window when one
	// is named. The ids are the peer server's.
	ShowPeerSession(ctx context.Context, client ClientID, session SessionID, window WindowID) error
	// PeerHosts names the hosts whose servers the clients reach.
	PeerHosts(ctx context.Context) ([]string, error)
}

// Terminals streams a pane's terminal to a program that draws it, such as the
// browser client: the screen as it stands, then what the pane's program
// prints, while keys typed there reach the pane. A stream is no client of the
// multiplexer: it resizes nothing, and Clients and PaneClient never name it.
type Terminals interface {
	// OpenTerminal streams pane to out until ctx ends, the pane closes or the
	// stream fails, which the Terminal's Done reports. session is the one last
	// seen holding pane, which may have moved since. The first output holds
	// the pane's size and screen. out is called from one goroutine and must
	// not block.
	OpenTerminal(ctx context.Context, session SessionID, pane PaneID, out func(TerminalOutput)) (Terminal, error)
}

// TerminalOutput is the next part of a terminal's stream.
type TerminalOutput struct {
	// Size, when set, is the pane's size from here on, in cells.
	Size *Size
	// Screen, when set, is escape sequences that draw the whole screen with
	// its scrollback, cursor and modes, in place of all output before it.
	Screen []byte
	// Data is what the pane's program printed, as it printed it.
	Data []byte
}

// ScreenReset leaves the alternate screen, resets modes softly (DECSTR) and
// clears the screen and its scrollback, so a Screen that starts with it draws
// onto a terminal of any prior state.
const ScreenReset = "\x1b[?1049l\x1b[!p\x1b[H\x1b[2J\x1b[3J"

// Terminal is one open stream of a pane.
type Terminal interface {
	// Input types data into the pane as its terminal's keyboard sends it:
	// text, and escape sequences for keys such as the arrows.
	Input(ctx context.Context, data []byte) error
	// Redraw streams the size and screen as they stand again, for a reader
	// that dropped output.
	Redraw(ctx context.Context) error
	// Fit sizes the pane to size while the reader types, as near as its
	// window's layout allows, which every client of it then sees; the zero
	// Size, or the stream's end, gives the size back to the clients. A
	// multiplexer whose clients own their panes' sizes may apply it later or
	// never.
	Fit(ctx context.Context, size Size) error
	// Done is closed when the stream ends, and Err then says why: nil when
	// the pane closed or ctx ended.
	Done() <-chan struct{}
	Err() error
}

// ClientSwitcher moves attached clients between sessions.
type ClientSwitcher interface {
	// PaneClient names the client showing pane's session, the most recently
	// active one when several are.
	PaneClient(ctx context.Context, pane PaneID) (ClientID, error)
	CurrentSession(ctx context.Context, client ClientID) (SessionID, error)
	SwitchClient(ctx context.Context, client ClientID, id SessionID) error
	// SelectWindow makes window the one its session shows.
	SelectWindow(ctx context.Context, window WindowID) error
	// Clients lists the attached clients.
	Clients(ctx context.Context) ([]Client, error)
}

// Client is one attached terminal.
type Client struct {
	ID ClientID
	// PID is the client process's, which a program that execs the
	// multiplexer's client knows before the client exists.
	PID     int
	Session SessionID
	// Activity orders clients by when each was last used; larger is later.
	Activity int64
}

// SpawnSpec describes a pane to start.
type SpawnSpec struct {
	Session SessionID
	// Name is the new window's; empty takes the multiplexer's default.
	Name string
	// Dir is the working directory; empty uses the multiplexer's default.
	Dir string
	// Command is the program and its arguments, run without a shell; empty
	// runs the default shell.
	Command []string
	// Env is set in the pane's environment.
	Env map[string]string
}

// SessionSpec describes a session to create. Empty fields take the
// multiplexer's defaults.
type SessionSpec struct {
	Name string
	// Window names the session's first window.
	Window string
	Dir    string
	// Width and Height size the session until a client shows it; zero takes
	// the multiplexer's default.
	Width, Height int
	// Command is the program and its arguments, run without a shell.
	Command []string
	// Env is set in Command's environment, and nowhere else in the session.
	Env map[string]string
}

// Splitter lays out a session: it divides panes and knows the shell a pane
// runs.
type Splitter interface {
	// Shell is the program a pane with no command runs.
	Shell(ctx context.Context) (string, error)
	// SplitPane makes a pane beside or below target and returns it.
	SplitPane(ctx context.Context, target PaneID, spec SplitSpec) (PaneID, error)
	// SelectPane makes pane the active one of the active window, zoomed to
	// fill it when zoom.
	SelectPane(ctx context.Context, pane PaneID, zoom bool) error
}

// SplitSpec is a pane to split off.
type SplitSpec struct {
	// Horizontal puts the new pane beside its target, else below it.
	Horizontal bool
	// Size is the new pane's percent of the target; zero halves it.
	Size    int
	Dir     string
	Command []string
	Env     map[string]string
}

// ErrSessionGone reports that a session no longer exists.
var ErrSessionGone = errors.New("session no longer exists")

// ErrNoClient reports that no client shows a pane or session.
var ErrNoClient = errors.New("no client is showing it")

// ErrUnsupported reports an operation the Backend's multiplexer lacks, and
// Why, when set, what it lacks for it.
type ErrUnsupported struct {
	Op, Why string
}

func (e ErrUnsupported) Error() string {
	if e.Why != "" {
		return fmt.Sprintf("%s is not supported by this multiplexer: %s", e.Op, e.Why)
	}
	return fmt.Sprintf("%s is not supported by this multiplexer", e.Op)
}

// Restorable reports whether muxsy may save the Backend's layouts and
// rebuild them after its server restarts, or ErrUnsupported saying why not:
// a layout is pinned to the run of the server that made it, and rebuilt as
// sessions of split panes.
func Restorable(backend Backend) error {
	caps := backend.Caps()
	unsupported := ErrUnsupported{Op: "restoring layouts"}
	switch {
	case caps.RestoresItself:
		unsupported.Why = "it restores its own sessions"
	case !caps.BootID:
		unsupported.Why = "it cannot tell one run of its server from the next"
	case !caps.Sessions || !caps.Split:
		unsupported.Why = "it cannot make sessions of split panes"
	default:
		return nil
	}
	return unsupported
}

// SessionsOf returns the Backend's Sessions group, or ErrUnsupported.
func SessionsOf(backend Backend) (Sessions, error) {
	group, ok := backend.(Sessions)
	if !ok || !backend.Caps().Sessions {
		return nil, ErrUnsupported{Op: "sessions"}
	}
	return group, nil
}

// SplitterOf returns the Backend's Splitter group, or ErrUnsupported.
func SplitterOf(backend Backend) (Splitter, error) {
	group, ok := backend.(Splitter)
	if !ok || !backend.Caps().Split {
		return nil, ErrUnsupported{Op: "splitting panes"}
	}
	return group, nil
}

// SwitcherOf returns the Backend's ClientSwitcher group, or ErrUnsupported.
func SwitcherOf(backend Backend) (ClientSwitcher, error) {
	group, ok := backend.(ClientSwitcher)
	if !ok || !backend.Caps().SwitchClient {
		return nil, ErrUnsupported{Op: "switching clients"}
	}
	return group, nil
}

func BootIDOf(backend Backend) (BootID, error) {
	group, ok := backend.(BootID)
	if !ok || !backend.Caps().BootID {
		return nil, ErrUnsupported{Op: "boot id"}
	}
	return group, nil
}

func AttacherOf(backend Backend) (Attacher, error) {
	group, ok := backend.(Attacher)
	if !ok || !backend.Caps().Attach {
		return nil, ErrUnsupported{Op: "attaching a terminal"}
	}
	return group, nil
}

func HostWindowsOf(backend Backend) (HostWindows, error) {
	group, ok := backend.(HostWindows)
	if !ok || !backend.Caps().HostWindows {
		return nil, ErrUnsupported{Op: "windows onto other hosts"}
	}
	return group, nil
}

// PeerSessionsOf returns the Backend's PeerSessions group, or ErrUnsupported.
func PeerSessionsOf(backend Backend) (PeerSessions, error) {
	group, ok := backend.(PeerSessions)
	if !ok || !backend.Caps().PeerSessions {
		return nil, ErrUnsupported{Op: "showing other hosts' sessions"}
	}
	return group, nil
}

// KeeperOf returns the Backend's ClientKeeper, or false when clients of a
// destroyed session detach.
func KeeperOf(backend Backend) (ClientKeeper, bool) {
	group, ok := backend.(ClientKeeper)
	return group, ok && backend.Caps().KeepAttached
}

// Input is one write to a pane: named keys pressed, or text typed, or with
// Bracketed pasted as Paste pastes it.
type Input struct {
	Keys      []string
	Text      string
	Bracketed bool
}

// Guarded writes to a pane only while it still shows a screen the caller
// read: the multiplexer compares the screen and cursor and writes in one
// step, so no key a person types and no output a program draws lands
// between the two. A key the program has read and not yet drawn can.
type Guarded interface {
	// WriteIfShown writes inputs to pane in order, all or none, only if pane
	// accepts input and still shows seen, and reports whether it wrote.
	WriteIfShown(ctx context.Context, pane PaneID, seen View, inputs []Input) (bool, error)
}

// GuardedOf returns the Backend's Guarded group, or ErrUnsupported.
func GuardedOf(backend Backend) (Guarded, error) {
	group, ok := backend.(Guarded)
	if !ok || !backend.Caps().Guarded {
		return nil, ErrUnsupported{Op: "guarded writes"}
	}
	return group, nil
}

// TerminalsOf returns the Backend's Terminals group, or ErrUnsupported.
func TerminalsOf(backend Backend) (Terminals, error) {
	group, ok := backend.(Terminals)
	if !ok || !backend.Caps().Terminals {
		return nil, ErrUnsupported{Op: "streaming terminals"}
	}
	return group, nil
}

func EventsOf(backend Backend) (Events, error) {
	group, ok := backend.(Events)
	if !ok || !backend.Caps().Events {
		return nil, ErrUnsupported{Op: "events"}
	}
	return group, nil
}
