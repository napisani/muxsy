// Package tmux is the tmux implementation of mux.Backend, and the only package
// that knows tmux's commands, formats and option names.
package tmux

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/napisani/muxsy/internal/command"
	"github.com/napisani/muxsy/internal/mux"
)

// Backend runs tmux through one Runner. It keeps no muxsy settings in tmux:
// the daemon's store holds them.
type Backend struct {
	runner command.Runner
	// fits counts the terminal streams holding each window at a fitted
	// size: the window is the stream's to give back only when none does.
	fitMu sync.Mutex
	fits  map[string]int
}

var (
	_ mux.Backend        = (*Backend)(nil)
	_ mux.Sessions       = (*Backend)(nil)
	_ mux.SessionNamer   = (*Backend)(nil)
	_ mux.ClientSwitcher = (*Backend)(nil)
	_ mux.Events         = (*Backend)(nil)
	_ mux.BootID         = (*Backend)(nil)
)

// New returns a Backend for the default tmux server that runner reaches.
func New(runner command.Runner) *Backend {
	return &Backend{runner: runner}
}

// utf8Flag tells tmux this client takes UTF-8. Without it, a client whose
// environment names no UTF-8 locale, as under launchd or systemd, gets every
// non-ASCII byte and tab of command output replaced with "_".
const utf8Flag = "-u"

func (b *Backend) run(ctx context.Context, args ...string) ([]byte, error) {
	return b.runner.Run(ctx, "tmux", append([]string{utf8Flag}, args...)...)
}

func (b *Backend) source(ctx context.Context, script string) ([]byte, error) {
	// argv goes into command logs and errors. The script can contain credentials.
	return command.RunInput(ctx, b.runner, []byte(script+"\n"), "tmux", utf8Flag, "source-file", "-")
}

// literal keeps a free-text argument whole: tmux ends a command at an
// argument that ends in ";", unless the semicolon is escaped.
func literal(arg string) string {
	if strings.HasSuffix(arg, ";") {
		return arg[:len(arg)-1] + `\;`
	}
	return arg
}

// environment is tmux's -e flags for env, in a stable order.
func environment(env map[string]string) []string {
	var args []string
	for _, name := range slices.Sorted(maps.Keys(env)) {
		args = append(args, "-e", literal(name+"="+env[name]))
	}
	return args
}

// programArgs is argv as tmux runs a pane's program without a shell: tmux
// runs a lone argument through one, so a lone program runs through env.
func programArgs(argv []string) []string {
	if len(argv) == 1 {
		return []string{"env", "--", argv[0]}
	}
	return argv
}

func literals(args []string) []string {
	escaped := make([]string, len(args))
	for index, arg := range args {
		escaped[index] = literal(arg)
	}
	return escaped
}

func (b *Backend) Instance() mux.InstanceID { return "tmux/default" }

// StoredName is name as tmux keeps it: it reads "." and ":" in a target as
// separators, so it replaces them, and "a.b" would collide as "a_b".
func (b *Backend) StoredName(name string) string {
	return strings.NewReplacer(".", "_", ":", "_").Replace(name)
}

func (b *Backend) Caps() mux.Caps {
	return mux.Caps{Sessions: true, SwitchClient: true, Events: true, BootID: true, Attach: true, HostWindows: true, KeepAttached: true, Split: true, Terminals: true, Guarded: true}
}

// A field ends with a unit separator and a pane with a record separator. The
// text fields, which a directory or a program can fill with any byte, have
// the two separators and the backslash escaped by tmux, and unescape reads
// them back.
const (
	fieldSeparator  = "\x1f"
	recordSeparator = "\x1e"
)

// escaped is a tmux format reading variable with backslash, the field
// separator and the record separator written as \\, \u and \r.
func escaped(variable string) string {
	return "#{s/\\\\/\\\\\\\\/;s/" + fieldSeparator + "/\\\\u/;s/" + recordSeparator + "/\\\\r/:" + variable + "}"
}

// unescape reverses what escaped made tmux write.
func unescape(text string) string {
	if !strings.Contains(text, "\\") {
		return text
	}
	var builder strings.Builder
	for index := 0; index < len(text); index++ {
		if text[index] != '\\' || index+1 == len(text) {
			builder.WriteByte(text[index])
			continue
		}
		switch text[index+1] {
		case '\\':
			builder.WriteByte('\\')
		case 'u':
			builder.WriteString(fieldSeparator)
		case 'r':
			builder.WriteString(recordSeparator)
		default:
			builder.WriteByte('\\')
			continue
		}
		index++
	}
	return builder.String()
}

// snapshotFields describe one pane.
var snapshotFields = []string{
	"#{session_id}", escaped("session_name"), "#{session_created}", "#{session_last_attached}",
	"#{window_id}", "#{window_index}", "#{window_active}", "#{pane_id}", "#{pane_dead}",
	"#{pane_active}", "#{pane_left}", "#{pane_top}", "#{pane_width}", "#{pane_height}",
	"#{window_width}", "#{window_height}", escaped("pane_current_command"), escaped("pane_current_path"),
	escaped("window_name"), "#{pane_pid}",
}

// SnapshotFormat is snapshotFields as one tmux format; tmux ends each pane's
// output with a newline after the record separator.
var SnapshotFormat = strings.Join(snapshotFields, fieldSeparator) + recordSeparator

// Snapshot reads the sessions, windows and panes in one tmux call.
func (b *Backend) Snapshot(ctx context.Context) (mux.Topology, error) {
	// tmux stops expanding a format that takes it over 100 ms, as on a busy
	// machine, and prints the row cut short.
	for attempt := 1; ; attempt++ {
		output, err := b.run(ctx, "list-panes", "-a", "-F", SnapshotFormat)
		if err != nil {
			if noServer(err) {
				return mux.Topology{Instance: b.Instance()}, nil
			}
			return mux.Topology{}, err
		}
		topology, err := b.parseTopology(ctx, string(output))
		if err == nil || attempt == snapshotAttempts {
			return topology, err
		}
	}
}

const snapshotAttempts = 4

func noServer(err error) bool {
	var exit *command.ExitError
	if !errors.As(err, &exit) {
		return false
	}
	// A server whose last session has closed answers this until it exits.
	return strings.Contains(exit.Stderr, "no server running") || strings.Contains(exit.Stderr, "error connecting to") ||
		strings.Contains(exit.Stderr, "no current target") || strings.Contains(exit.Stderr, "server exited unexpectedly")
}

// parseTopology groups tmux's panes, one record each, into sessions and
// windows in the order tmux lists them.
func (b *Backend) parseTopology(ctx context.Context, output string) (mux.Topology, error) {
	topology := mux.Topology{Instance: b.Instance()}
	sessionAt := make(map[mux.SessionID]int)
	ligPIDs := make(map[mux.PaneID]string)
	type windowKey struct {
		session mux.SessionID
		window  mux.WindowID
	}
	windowAt := make(map[windowKey]int)
	for _, line := range strings.Split(output, recordSeparator+"\n") {
		if line == "" {
			continue
		}
		fields := strings.Split(line, fieldSeparator)
		// A row cut short has no record separator, so what is left of it runs
		// into the next. Cut in its first field, the two have a row's fields.
		if len(fields) != len(snapshotFields) || strings.Contains(fields[0], "\n") {
			return mux.Topology{}, fmt.Errorf("malformed tmux snapshot row %q", line)
		}
		numbers := make(map[int]int)
		for _, index := range []int{5, 10, 11, 12, 13, 14, 15} {
			number, err := strconv.Atoi(fields[index])
			if err != nil {
				return mux.Topology{}, fmt.Errorf("malformed tmux snapshot row %q: field %d: %w", line, index, err)
			}
			numbers[index] = number
		}
		sessionID, windowID := mux.SessionID(fields[0]), mux.WindowID(fields[4])
		index, known := sessionAt[sessionID]
		if !known {
			index = len(topology.Sessions)
			sessionAt[sessionID] = index
			topology.Sessions = append(topology.Sessions, mux.Session{ID: sessionID, Name: unescape(fields[1]), Created: fields[2], LastAttached: attachedAt(fields[3])})
		}
		session := &topology.Sessions[index]
		position, known := windowAt[windowKey{sessionID, windowID}]
		if !known {
			position = len(session.Windows)
			windowAt[windowKey{sessionID, windowID}] = position
			session.Windows = append(session.Windows, mux.Window{
				ID: windowID, Index: numbers[5], Name: unescape(fields[18]), Active: fields[6] == "1",
				Size: mux.Size{Width: numbers[14], Height: numbers[15]},
			})
		}
		window := &session.Windows[position]
		pane := mux.Pane{
			ID: mux.PaneID(fields[7]), Dead: fields[8] == "1", Active: fields[9] == "1",
			Program: unescape(fields[16]), Dir: unescape(fields[17]),
			Rect: &mux.Rect{Left: numbers[10], Top: numbers[11], Width: numbers[12], Height: numbers[13]},
		}
		if runtime.GOOS == "darwin" && pane.Program == "lig" && !pane.Dead {
			if pid, err := strconv.Atoi(fields[19]); err == nil && pid > 0 {
				ligPIDs[pane.ID] = strconv.Itoa(pid)
			}
		}
		window.Panes = append(window.Panes, pane)
	}
	programs := b.ligPrograms(ctx, ligPIDs)
	for index := range topology.Sessions {
		windows := topology.Sessions[index].Windows
		for _, window := range windows {
			for i, pane := range window.Panes {
				if name := programs[ligPIDs[pane.ID]]; name != "" {
					window.Panes[i].Program = name
				}
			}
		}
		slices.SortStableFunc(windows, func(a, b mux.Window) int { return a.Index - b.Index })
	}
	return topology, nil
}

func (b *Backend) ligPrograms(ctx context.Context, panePIDs map[mux.PaneID]string) map[string]string {
	if len(panePIDs) == 0 {
		return nil
	}
	// On macOS tmux reads Lig's executable name, not its advertised app.
	pids := slices.Sorted(maps.Values(panePIDs))
	output, err := b.runner.Run(ctx, "/bin/ps", "-ww", "-p", strings.Join(pids, ","), "-o", "pid=,comm=")
	if err != nil {
		return nil
	}
	programs := make(map[string]string)
	for line := range strings.SplitSeq(string(output), "\n") {
		pid, command, ok := strings.Cut(strings.TrimSpace(line), " ")
		if ok && strings.TrimSpace(command) != "" {
			programs[pid] = filepath.Base(strings.TrimSpace(command))
		}
	}
	return programs
}

// attachedAt is tmux's session_last_attached, seconds since the epoch, empty
// or zero for a session no client has used.
func attachedAt(seconds string) time.Time {
	value, err := strconv.ParseInt(seconds, 10, 64)
	if err != nil || value <= 0 {
		return time.Time{}
	}
	return time.Unix(value, 0)
}

func (b *Backend) Spawn(ctx context.Context, spec mux.SpawnSpec) (mux.PaneID, error) {
	args := []string{"new-window", "-d", "-P", "-F", paneFormat(spec.Env), "-t", string(spec.Session) + ":"}
	if spec.Name != "" {
		args = append(args, "-n", literal(spec.Name))
	}
	if spec.Dir != "" {
		args = append(args, "-c", literal(spec.Dir))
	}
	return b.newPane(ctx, args, spec.Env, spec.Command)
}

func (b *Backend) SplitPane(ctx context.Context, target mux.PaneID, spec mux.SplitSpec) (mux.PaneID, error) {
	args := []string{"split-window", "-d", "-P", "-F", paneFormat(spec.Env), "-t", string(target), "-v"}
	if spec.Horizontal {
		args[len(args)-1] = "-h"
	}
	if spec.Size > 0 {
		args = append(args, "-l", fmt.Sprintf("%d%%", spec.Size))
	}
	if spec.Dir != "" {
		args = append(args, "-c", literal(spec.Dir))
	}
	return b.newPane(ctx, args, spec.Env, spec.Command)
}

func (b *Backend) newPane(ctx context.Context, args []string, env map[string]string, argv []string) (mux.PaneID, error) {
	if env[mux.AgentEnv] != "" {
		args = append(args, "cat")
	} else {
		args = append(append(args, environment(env)...), literals(programArgs(argv))...)
	}
	output, err := b.run(ctx, args...)
	if err != nil {
		return "", err
	}
	id := strings.TrimSpace(string(output))
	if id == "" {
		return "", errors.New("tmux returned an empty pane ID")
	}
	if env[mux.AgentEnv] != "" {
		return b.replacePlaceholder(ctx, id, env, argv)
	}
	return mux.PaneID(id), nil
}

func (b *Backend) Shell(ctx context.Context) (string, error) {
	output, err := b.run(ctx, "show-options", "-gv", "default-shell")
	return strings.TrimSpace(string(output)), err
}

func (b *Backend) SelectPane(ctx context.Context, pane mux.PaneID, zoom bool) error {
	args := []string{"select-window", "-t", string(pane), ";", "select-pane", "-t", string(pane)}
	if zoom {
		args = append(args, ";", "resize-pane", "-Z", "-t", string(pane))
	}
	_, err := b.run(ctx, args...)
	return err
}

func (b *Backend) Close(ctx context.Context, pane mux.PaneID) error {
	_, err := b.run(ctx, "kill-pane", "-t", string(pane))
	return err
}

// Paste loads text into a uniquely named buffer and pastes it with -p, which
// brackets it only when the program asked, and -r, which keeps line feeds
// rather than turning them into the carriage returns a keypress would send.
func (b *Backend) Paste(ctx context.Context, pane mux.PaneID, text []byte) error {
	return b.paste(ctx, pane, text, "-p")
}

// Type goes through a buffer, not send-keys -l, whose arguments tmux splits
// at a trailing ";".
func (b *Backend) Type(ctx context.Context, pane mux.PaneID, text string) error {
	return b.paste(ctx, pane, []byte(text))
}

func (b *Backend) Keys(ctx context.Context, pane mux.PaneID, keys []string) error {
	_, err := b.run(ctx, append([]string{"send-keys", "-t", string(pane)}, keys...)...)
	return err
}

// paste loads text into a buffer of its own and pastes it into pane with
// flags, such as -p for a bracketed paste where the program asked for one.
func (b *Backend) paste(ctx context.Context, pane mux.PaneID, text []byte, flags ...string) error {
	if _, ok := b.runner.(command.InputRunner); !ok {
		return errors.New("paste: this runner cannot pass standard input")
	}
	buffer, err := bufferName()
	if err != nil {
		return err
	}
	if _, err := command.RunInput(ctx, b.runner, text, "tmux", utf8Flag, "load-buffer", "-b", buffer, "-"); err != nil {
		b.deleteBuffer(ctx, buffer)
		return err
	}
	args := append(append([]string{"paste-buffer"}, flags...), "-r", "-d", "-b", buffer, "-t", string(pane))
	if _, err := b.run(ctx, args...); err != nil {
		b.deleteBuffer(ctx, buffer)
		return err
	}
	return nil
}

// What the guarded write's branches print, for WriteIfShown to read.
const (
	guardWrote = "muxsy-guard-wrote"
	guardHeld  = "muxsy-guard-held"
)

// WriteIfShown loads any text into buffers of its own, then runs one
// if-shell whose condition tmux evaluates on the pane as it is: true, it
// writes every input and says so; false, it writes nothing. tmux runs the
// check and the writes in one step, with no key or output between them.
func (b *Backend) WriteIfShown(ctx context.Context, pane mux.PaneID, seen mux.View, inputs []mux.Input) (bool, error) {
	var buffers, writes []string
	cleanup := func() {
		for _, buffer := range buffers {
			b.deleteBuffer(ctx, buffer)
		}
	}
	for _, input := range inputs {
		if len(input.Keys) > 0 {
			quoted := make([]string, len(input.Keys))
			for index, key := range input.Keys {
				quoted[index] = "'" + key + "'"
			}
			writes = append(writes, "send-keys -t "+string(pane)+" "+strings.Join(quoted, " "))
			continue
		}
		buffer, err := bufferName()
		if err == nil {
			_, err = command.RunInput(ctx, b.runner, []byte(input.Text), "tmux", utf8Flag, "load-buffer", "-b", buffer, "-")
		}
		if err != nil {
			cleanup()
			return false, err
		}
		buffers = append(buffers, buffer)
		flags := "-r -d"
		if input.Bracketed {
			flags = "-p -r -d"
		}
		writes = append(writes, "paste-buffer "+flags+" -b "+buffer+" -t "+string(pane))
	}
	writes = append(writes, "display-message -p "+guardWrote)
	// tmux limits the size of a command sent as argv. Stream the quoted
	// screen check separately from the paste so both can exceed that limit.
	script := command.Line("if-shell", "-F", "-t", string(pane), shownFormat(seen), strings.Join(writes, " ; "), "display-message -p "+guardHeld)
	output, err := b.source(ctx, script)
	result := strings.TrimSpace(string(output))
	if err == nil && result == guardWrote {
		return true, nil
	}
	cleanup()
	// Retrying without an explicit refusal could paste the same text twice.
	if err == nil && result != guardHeld {
		err = errors.New("tmux did not confirm whether it wrote to the pane")
	}
	return false, err
}

// shownFormat is a tmux format true while the pane's cursor is where seen's
// is and every distinct line seen holds is still first found on its row.
// tmux searches only the visible screen, with trailing spaces trimmed.
func shownFormat(seen mux.View) string {
	// select-pane -d silently discards writes without moving the cursor.
	checks := []string{
		"#{==:#{pane_input_off},0}",
		"#{==:#{pane_in_mode},0}",
		"#{==:#{pane_dead},0}",
		fmt.Sprintf("#{==:#{cursor_x},%d}", seen.X),
		fmt.Sprintf("#{==:#{cursor_y},%d}", seen.Y),
	}
	found := make(map[string]bool)
	for row, line := range strings.Split(seen.Screen, "\n") {
		line = strings.TrimRight(line, " ")
		if line == "" || found[line] {
			continue
		}
		found[line] = true
		pattern := formatLiteral("^" + regexp.QuoteMeta(line) + " *$")
		checks = append(checks, fmt.Sprintf("#{==:#{C/r:%s},%d}", pattern, row+1))
	}
	return allChecks(checks)
}

// tmux caps nested format expansion. A chain one level per row silently
// fails on tall panes; a balanced expression needs only logarithmic depth.
func allChecks(checks []string) string {
	if len(checks) == 1 {
		return checks[0]
	}
	mid := len(checks) / 2
	return "#{&&:" + allChecks(checks[:mid]) + "," + allChecks(checks[mid:]) + "}"
}

// formatLiteral escapes text for a tmux format, where "#", "," and "}" are
// its own.
func formatLiteral(text string) string {
	return strings.NewReplacer("#", "##", ",", "#,", "}", "#}").Replace(text)
}

// bufferCleanupTimeout bounds removing a buffer after a failed paste.
const bufferCleanupTimeout = 2 * time.Second

// deleteBuffer removes a buffer that may hold prompt text. It runs even when
// ctx was cancelled, which is often why the paste failed.
func (b *Backend) deleteBuffer(ctx context.Context, buffer string) {
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), bufferCleanupTimeout)
	defer cancel()
	_, _ = b.run(cleanup, "delete-buffer", "-b", buffer)
}

func bufferName() (string, error) {
	random := make([]byte, 8)
	if _, err := rand.Read(random); err != nil {
		return "", fmt.Errorf("name paste buffer: %w", err)
	}
	return "muxsy-" + hex.EncodeToString(random), nil
}

func (b *Backend) Submit(ctx context.Context, pane mux.PaneID) error {
	_, err := b.run(ctx, "send-keys", "-t", string(pane), "Enter")
	return err
}

func (b *Backend) Process(ctx context.Context, pane mux.PaneID) (int, error) {
	output, err := b.run(ctx, "display-message", "-p", "-t", string(pane), "#{pane_pid}")
	if err != nil {
		return 0, err
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(output)))
	if err != nil {
		return 0, fmt.Errorf("read the process of %s: %w", pane, err)
	}
	return pid, nil
}

func (b *Backend) View(ctx context.Context, pane mux.PaneID) (mux.View, error) {
	output, err := b.run(ctx, "capture-pane", "-p", "-e", "-t", string(pane), ";", "display-message", "-p", "-t", string(pane), "#{cursor_x} #{cursor_y} #{pane_input_off} #{pane_in_mode}")
	if err != nil {
		return mux.View{}, err
	}
	text := strings.TrimSuffix(string(output), "\n")
	cut := strings.LastIndex(text, "\n")
	var x, y int
	var inputDisabled, inMode bool
	if _, err := fmt.Sscan(text[cut+1:], &x, &y, &inputDisabled, &inMode); err != nil {
		return mux.View{}, fmt.Errorf("read the cursor and input state of %s: %w", pane, err)
	}
	view := mux.ParseView(text[:max(cut, 0)], x, y)
	view.InputDisabled, view.InMode = inputDisabled, inMode
	return view, nil
}

func (b *Backend) Preview(ctx context.Context, session mux.SessionID, window mux.WindowID, pane mux.PaneID) (mux.PaneID, string, error) {
	target := cmp.Or(string(pane), string(window), string(session))
	// tmux scrolls the first diagnostic off the screen to show its exit banner.
	output, err := b.run(ctx, "capture-pane", "-p", "-e", "-S", "#{?pane_dead,-100,0}", "-t", target, ";", "display-message", "-p", "-t", target, "#{pane_id}")
	if err != nil {
		return "", "", err
	}
	text := strings.TrimSuffix(string(output), "\n")
	cut := strings.LastIndex(text, "\n")
	shown := mux.PaneID(text[cut+1:])
	if !strings.HasPrefix(string(shown), "%") {
		return "", "", fmt.Errorf("read the active pane of %s: got %q", target, shown)
	}
	return shown, text[:max(cut, 0)], nil
}

func (b *Backend) Capture(ctx context.Context, pane mux.PaneID, history int) (string, error) {
	args := []string{"capture-pane", "-p", "-J", "-t", string(pane)}
	if history > 0 {
		args = append(args, "-S", "-"+strconv.Itoa(history))
	}
	output, err := b.run(ctx, args...)
	return string(output), err
}

func (b *Backend) CreateSession(ctx context.Context, spec mux.SessionSpec) (mux.SessionID, string, error) {
	return b.createSession(ctx, spec, nil)
}

// HostWindowKeyTable is the key table of a window onto another host, where
// every key goes to that host; bind keys in it to reach this host's tmux.
const HostWindowKeyTable = "muxsy-remote"

const hostWindowDestination = "@muxsy-ssh-destination"

func (b *Backend) OpenHostWindow(ctx context.Context, name, destination string, command []string) (mux.SessionID, error) {
	id, _, err := b.createSession(ctx, mux.SessionSpec{Name: name, Command: command}, map[string]string{
		hostWindowDestination: destination,
		// Every key, including the local prefix, belongs to the nested program.
		"prefix":    "None",
		"key-table": HostWindowKeyTable,
		"status":    "off",
		// A clean exit returns to the most recently used session ("previous"
		// means alphabetical); a failed command leaves its error on screen.
		"detach-on-destroy": "off",
		"remain-on-exit":    "failed",
	})
	return id, err
}

func (b *Backend) HostWindowDestination(ctx context.Context, id mux.SessionID) (string, error) {
	out, err := b.run(ctx, "display-message", "-p", "-t", string(id), "#{"+hostWindowDestination+"}")
	return strings.TrimSuffix(string(out), "\n"), err
}

// createSession starts a session in one tmux call unless it runs a command:
// then a placeholder holds the pane until options are set by ID, because a
// command sequence cannot target the session it just created by name.
func (b *Backend) createSession(ctx context.Context, spec mux.SessionSpec, options map[string]string) (mux.SessionID, string, error) {
	format := "#{session_id}\t#{session_name}"
	managed := len(spec.Command) > 0 && spec.Env[mux.AgentEnv] != ""
	if managed {
		format = placeholderFormat + "\t" + format
	}
	args := []string{"new-session", "-d", "-P", "-F", format}
	if spec.Name != "" {
		args = append(args, "-s", literal(spec.Name))
	}
	if spec.Window != "" {
		args = append(args, "-n", literal(spec.Window))
	}
	if spec.Width > 0 && spec.Height > 0 {
		args = append(args, "-x", strconv.Itoa(spec.Width), "-y", strconv.Itoa(spec.Height))
	}
	if spec.Dir != "" {
		args = append(args, "-c", literal(spec.Dir))
	}
	if len(spec.Command) > 0 {
		args = append(args, "cat")
	}
	output, err := b.run(ctx, args...)
	if err != nil {
		return "", "", err
	}
	created := strings.TrimSuffix(string(output), "\n")
	if managed {
		identity, session, _ := strings.Cut(created, "\t")
		if _, err := b.replacePlaceholder(ctx, identity, spec.Env, spec.Command); err != nil {
			return "", "", err
		}
		created = session
	}
	rawID, name, _ := strings.Cut(created, "\t")
	if rawID == "" {
		return "", "", fmt.Errorf("tmux returned an empty created session ID")
	}
	id := mux.SessionID(rawID)
	setup := sessionSetup(id, spec, options)
	if len(spec.Command) > 0 && !managed {
		setup = append(setup, "respawn-pane", "-k", "-t", rawID)
		setup = append(append(setup, environment(spec.Env)...), literals(programArgs(spec.Command))...)
	}
	if len(setup) == 0 {
		return id, name, nil
	}
	if _, err := b.run(ctx, setup...); err != nil {
		_ = b.KillSession(ctx, id)
		return "", "", err
	}
	return id, name, nil
}

func sessionSetup(id mux.SessionID, spec mux.SessionSpec, options map[string]string) []string {
	var args []string
	for _, name := range slices.Sorted(maps.Keys(options)) {
		args = append(args, "set-option", "-t", string(id), name, literal(options[name]), ";")
	}
	if len(args) > 0 && len(spec.Command) == 0 {
		args = args[:len(args)-1]
	}
	return args
}

// KillSession treats a session that no longer exists as already killed. A
// failed kill stands when tmux cannot confirm the session is gone.
func (b *Backend) KillSession(ctx context.Context, id mux.SessionID) error {
	_, err := b.run(ctx, "kill-session", "-t", string(id))
	if err == nil {
		return nil
	}
	if gone, _ := b.sessionGone(ctx, id); gone {
		return nil
	}
	return err
}

// sessionGone reports whether tmux confirms that no session has id: the
// server says so, or there is no server. Any other failure is an error.
func (b *Backend) sessionGone(ctx context.Context, id mux.SessionID) (bool, error) {
	_, err := b.run(ctx, "has-session", "-t", string(id))
	if err == nil {
		return false, nil
	}
	var exit *command.ExitError
	if errors.As(err, &exit) && (strings.Contains(exit.Stderr, "can't find session") || noServer(err)) {
		return true, nil
	}
	return false, err
}

// SessionName reads a live name. tmux prints nothing and exits 0 for a missing
// session target, so an empty name is checked separately.
func (b *Backend) SessionName(ctx context.Context, id mux.SessionID) (string, error) {
	output, err := b.run(ctx, "display-message", "-p", "-t", string(id), "#{session_name}")
	name := strings.TrimSuffix(string(output), "\n")
	if err == nil && name != "" {
		return name, nil
	}
	if errors.Is(err, command.ErrUnreachable) {
		return "", err
	}
	gone, probeErr := b.sessionGone(ctx, id)
	if gone {
		return "", mux.ErrSessionGone
	}
	if probeErr != nil {
		return "", fmt.Errorf("read session %s: %w", id, probeErr)
	}
	if err == nil {
		err = errors.New("tmux returned an empty session name")
	}
	return "", fmt.Errorf("read session %s: %w", id, err)
}

func (b *Backend) PanePaths(ctx context.Context, id mux.SessionID) ([]string, error) {
	output, err := b.run(ctx, "list-panes", "-t", string(id), "-F", "#{pane_current_path}")
	if err != nil {
		return nil, err
	}
	trimmed := strings.TrimSuffix(string(output), "\n")
	if trimmed == "" {
		return nil, nil
	}
	return strings.Split(trimmed, "\n"), nil
}

// Attach runs tmux's own client. TMUX and TMUX_PANE would tell it that it
// runs inside tmux, which it would refuse.
func (b *Backend) Attach(session mux.SessionID) (mux.Attach, error) {
	tmux, err := command.Find("tmux")
	if err != nil {
		return mux.Attach{}, err
	}
	return mux.Attach{Path: tmux, Args: []string{"tmux", utf8Flag, "attach-session", "-t", string(session)}, Unset: []string{"TMUX", "TMUX_PANE"}}, nil
}

func (b *Backend) KeepAttached(ctx context.Context, id mux.SessionID) error {
	_, err := b.run(ctx, "set-option", "-t", string(id), "detach-on-destroy", "off")
	return err
}

// clientFormat lists a client. A control-mode client, such as a terminal
// stream's, is no terminal anyone sees, and is left out.
const clientFormat = "#{client_control_mode}\t#{client_pid}\t#{client_activity}\t#{session_id}\t#{client_name}"

func (b *Backend) Clients(ctx context.Context) ([]mux.Client, error) {
	output, err := b.run(ctx, "list-clients", "-F", clientFormat)
	if err != nil {
		if noServer(err) {
			return nil, nil
		}
		return nil, err
	}
	var clients []mux.Client
	for _, line := range strings.Split(strings.TrimSuffix(string(output), "\n"), "\n") {
		fields := strings.SplitN(line, "\t", 5)
		if len(fields) != 5 || fields[0] == "1" {
			continue
		}
		pid, err := strconv.Atoi(fields[1])
		if err != nil {
			continue
		}
		activity, _ := strconv.ParseInt(fields[2], 10, 64)
		clients = append(clients, mux.Client{ID: mux.ClientID(fields[4]), PID: pid, Session: mux.SessionID(fields[3]), Activity: activity})
	}
	return clients, nil
}

// PaneClient picks the most recently active client of the pane's session,
// as tmux would, from Clients: tmux's own pick may be a stream's.
func (b *Backend) PaneClient(ctx context.Context, pane mux.PaneID) (mux.ClientID, error) {
	output, err := b.run(ctx, "display-message", "-p", "-t", string(pane), "#{session_id}")
	if err != nil {
		return "", err
	}
	clients, err := b.Clients(ctx)
	if err != nil {
		return "", err
	}
	session := mux.SessionID(strings.TrimSpace(string(output)))
	var best *mux.Client
	for index := range clients {
		if clients[index].Session == session && (best == nil || clients[index].Activity > best.Activity) {
			best = &clients[index]
		}
	}
	if best == nil {
		return "", fmt.Errorf("pane %s: %w", pane, mux.ErrNoClient)
	}
	return best.ID, nil
}

// clientArgs targets client, or leaves tmux to infer the caller's own.
func clientArgs(args []string, client mux.ClientID) []string {
	if client == "" {
		return args
	}
	return append(args, "-c", string(client))
}

func (b *Backend) CurrentSession(ctx context.Context, client mux.ClientID) (mux.SessionID, error) {
	output, err := b.run(ctx, append(clientArgs([]string{"display-message", "-p"}, client), "#{session_id}")...)
	if err != nil {
		return "", err
	}
	id := strings.TrimSpace(string(output))
	if id == "" {
		return "", fmt.Errorf("tmux returned an empty current session ID")
	}
	return mux.SessionID(id), nil
}

func (b *Backend) SwitchClient(ctx context.Context, client mux.ClientID, id mux.SessionID) error {
	_, err := b.run(ctx, append(clientArgs([]string{"switch-client"}, client), "-t", string(id))...)
	return err
}

func (b *Backend) SelectWindow(ctx context.Context, window mux.WindowID) error {
	_, err := b.run(ctx, "select-window", "-t", string(window))
	return err
}
