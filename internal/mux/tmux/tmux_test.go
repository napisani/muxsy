package tmux

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/napisani/muxsy/internal/command"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/mux/muxtest"
)

// scriptRunner answers tmux command lines from replies and failing, and
// records every call and every standard input it was given.
type scriptRunner struct {
	replies map[string]string
	failing map[string]error
	calls   []string
	inputs  []string
}

func (r *scriptRunner) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	line := command.Line(name, args...)
	r.calls = append(r.calls, line)
	if err, ok := r.failing[line]; ok {
		return nil, err
	}
	return []byte(r.replies[line]), nil
}

func (r *scriptRunner) RunInput(ctx context.Context, input []byte, name string, args ...string) ([]byte, error) {
	r.inputs = append(r.inputs, string(input))
	return r.Run(ctx, name, args...)
}

// plainRunner cannot pass standard input.
type plainRunner struct{ calls []string }

func (r *plainRunner) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	r.calls = append(r.calls, command.Line(name, args...))
	return nil, nil
}

var errFake = errors.New("fake")

func exitError(stderr string) error {
	return &command.ExitError{Command: "tmux", Code: 1, Stderr: stderr, Err: errFake}
}

var snapshotLine = command.Line("tmux", "-u", "list-panes", "-a", "-F", SnapshotFormat)

// row renders one pane as SnapshotFormat does.
func row(session, name, window string, index int, active bool, pane string, dead bool, windowName string) string {
	fields := []string{session, name, "1795000000", "1795000100"}
	flag := func(on bool) string {
		if on {
			return "1"
		}
		return "0"
	}
	fields = append(fields, window, fmt.Sprint(index), flag(active), pane, flag(dead), "0", "0", "0", "0", "0", "0", "0", "", "", windowName, "0")
	return strings.Join(fields, fieldSeparator) + recordSeparator + "\n"
}

func TestSnapshotReadsSessionsWindowsAndPanesInOneCall(t *testing.T) {
	runner := &scriptRunner{replies: map[string]string{snapshotLine: row("$1", "alpha", "@1", 0, true, "%1", false, "main") +
		row("$2", " feature branch", "@3", 0, true, "%3", true, "")}}
	topology, err := New(runner).Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	attached := time.Unix(1795000100, 0)
	zero := &mux.Rect{}
	want := mux.Topology{Instance: "tmux/default", Sessions: []mux.Session{
		{ID: "$1", Name: "alpha", Created: "1795000000", LastAttached: attached, Windows: []mux.Window{
			{ID: "@1", Name: "main", Active: true, Panes: []mux.Pane{{ID: "%1", Rect: zero}}},
		}},
		{ID: "$2", Name: " feature branch", Created: "1795000000", LastAttached: attached, Windows: []mux.Window{
			{ID: "@3", Active: true, Panes: []mux.Pane{{ID: "%3", Dead: true, Rect: zero}}},
		}},
	}}
	if !reflect.DeepEqual(topology, want) {
		t.Fatalf("topology=%#v\nwant=%#v", topology, want)
	}
	if len(runner.calls) != 1 || strings.Contains(SnapshotFormat, "#{@") {
		t.Fatalf("calls=%v format=%q", runner.calls, SnapshotFormat)
	}
}

// cutRunner answers a snapshot with each reply in turn.
type cutRunner struct{ replies []string }

func (r *cutRunner) Run(context.Context, string, ...string) ([]byte, error) {
	reply := r.replies[0]
	r.replies = r.replies[1:]
	return []byte(reply), nil
}

// A pane missing from a snapshot is taken for closed, and its agent for gone.
func TestSnapshotReadsAgainWhenTmuxCutsAnyPartOfARow(t *testing.T) {
	first, second := row("$1", "alpha", "@1", 0, true, "%1", false, "main"), row("$2", "beta", "@2", 0, true, "%2", false, "main")
	whole := first + second
	for length := range len(first) - 1 {
		runner := &cutRunner{replies: []string{first[:length] + "\n" + second, whole}}
		topology, err := New(runner).Snapshot(t.Context())
		if err != nil || len(topology.Sessions) != 2 || topology.Sessions[0].ID != "$1" || topology.Sessions[1].ID != "$2" {
			t.Fatalf("a row cut to %q: %+v %v", first[:length], topology.Sessions, err)
		}
	}
}

func TestSnapshotKeepsTabsAndNewlinesInADirectoryWithItsOtherFields(t *testing.T) {
	line := strings.Join([]string{
		"$1", "work", "1795000000", "1795000100", "@1", "0", "1", "%1", "0",
		"1", "0", "0", "80", "24", "80", "24", "zsh", "/tmp/a\tb\nc", "code", "0",
	}, fieldSeparator) + recordSeparator + "\n"
	topology, err := New(&scriptRunner{replies: map[string]string{snapshotLine: line}}).Snapshot(context.Background())
	if err != nil || len(topology.Sessions) != 1 {
		t.Fatalf("topology=%v err=%v", topology, err)
	}
	window := topology.Sessions[0].Windows[0]
	if pane := window.Panes[0]; pane.Dir != "/tmp/a\tb\nc" || window.Name != "code" || pane.Program != "zsh" {
		t.Fatalf("window=%+v", window)
	}
}

func TestSnapshotReadsEachPanesDirectoryProgramAndGeometry(t *testing.T) {
	line := strings.Join([]string{
		"$1", "work", "1795000000", "1795000100", "@1", "0", "1", "%1", "0",
		"1", "41", "0", "39", "24", "80", "24", "nvim", "/home/me/src", "code", "0",
	}, fieldSeparator) + recordSeparator + "\n"
	topology, err := New(&scriptRunner{replies: map[string]string{snapshotLine: line}}).Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	window := mux.Window{
		ID: "@1", Name: "code", Active: true, Size: mux.Size{Width: 80, Height: 24},
		Panes: []mux.Pane{{ID: "%1", Active: true, Dir: "/home/me/src", Program: "nvim", Rect: &mux.Rect{Left: 41, Top: 0, Width: 39, Height: 24}}},
	}
	if len(topology.Sessions) != 1 || !reflect.DeepEqual(topology.Sessions[0].Windows, []mux.Window{window}) {
		t.Fatalf("topology=%#v\nwant window=%#v", topology, window)
	}
}

func TestSnapshotReadsTheAppAdvertisedByLigOnMacOS(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("tmux on macOS is the affected backend")
	}
	line := strings.Join([]string{
		"$1", "work", "1795000000", "1795000100", "@1", "0", "1", "%1", "0",
		"1", "0", "0", "80", "24", "80", "24", "lig", "/src", "code", "123",
	}, fieldSeparator) + recordSeparator + "\n"
	ps := command.Line("/bin/ps", "-ww", "-p", "123", "-o", "pid=,comm=")
	runner := &scriptRunner{replies: map[string]string{snapshotLine: line, ps: "  123 /Applications/Editor App/nvim\n"}}
	topology, err := New(runner).Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if got := topology.Sessions[0].Windows[0].Panes[0].Program; got != "nvim" {
		t.Fatalf("saved program = %q, want nvim", got)
	}
}

func TestSnapshotGroupsPanesIntoWindowsAndSessionsAndKeepsTabsInWindowNames(t *testing.T) {
	out := row("$1", "one", "@1", 0, false, "%1", false, "editor") +
		row("$1", "one", "@2", 1, true, "%2", false, "build") +
		row("$1", "one", "@2", 1, true, "%3", false, "build") +
		row("$2", "two", "@3", 5, true, "%4", false, "a\tb")
	topology, err := New(&scriptRunner{replies: map[string]string{snapshotLine: out}}).Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	type window struct {
		session mux.SessionID
		id      mux.WindowID
		name    string
		index   int
		active  bool
		panes   []mux.PaneID
	}
	var got []window
	for _, session := range topology.Sessions {
		for _, w := range session.Windows {
			found := window{session.ID, w.ID, w.Name, w.Index, w.Active, nil}
			for _, pane := range w.Panes {
				found.panes = append(found.panes, pane.ID)
			}
			got = append(got, found)
		}
	}
	want := []window{
		{"$1", "@1", "editor", 0, false, []mux.PaneID{"%1"}},
		{"$1", "@2", "build", 1, true, []mux.PaneID{"%2", "%3"}},
		{"$2", "@3", "a\tb", 5, true, []mux.PaneID{"%4"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("windows=%#v", got)
	}
}

func TestSnapshotListsAWindowsInTheirIndexOrder(t *testing.T) {
	out := row("$1", "one", "@2", 1, false, "%2", false, "second") + row("$1", "one", "@1", 0, true, "%1", false, "first")
	topology, err := New(&scriptRunner{replies: map[string]string{snapshotLine: out}}).Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	windows := topology.Sessions[0].Windows
	if len(windows) != 2 || windows[0].Name != "first" || windows[1].Name != "second" {
		t.Fatalf("windows=%+v", windows)
	}
}

func TestSnapshotRejectsMalformedOutput(t *testing.T) {
	for name, out := range map[string]string{
		"window index": strings.Replace(row("$1", "one", "@1", 0, true, "%1", false, "editor"), "\x1f0\x1f1\x1f%1", "\x1fx\x1f1\x1f%1", 1),
		"short row":    "$1\x1fmissing-fields\x1e\n",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := New(&scriptRunner{replies: map[string]string{snapshotLine: out}}).Snapshot(context.Background()); err == nil {
				t.Fatal("Snapshot() error = nil")
			}
		})
	}
}

// cutShort answers its first snapshots as a tmux too busy to finish a row.
type cutShort struct {
	scriptRunner
	times int
}

func (r *cutShort) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	out, err := r.scriptRunner.Run(ctx, name, args...)
	if len(r.calls) <= r.times {
		return []byte("$1\x1fone\x1f\n"), err
	}
	return out, err
}

func TestSnapshotReadsAgainWhenTmuxCutsARowShort(t *testing.T) {
	runner := &cutShort{times: 2, scriptRunner: scriptRunner{replies: map[string]string{
		snapshotLine: row("$1", "one", "@1", 0, true, "%1", false, "editor"),
	}}}
	if topology, err := New(runner).Snapshot(context.Background()); err != nil || len(topology.Sessions) != 1 {
		t.Fatalf("topology=%+v err=%v", topology, err)
	}
}

func TestSnapshotTreatsAMissingServerAsNoSessionsAndReturnsOtherErrors(t *testing.T) {
	for _, stderr := range []string{"no server running on /tmp/tmux-1000/default", "no current target", "server exited unexpectedly"} {
		missing := &scriptRunner{failing: map[string]error{snapshotLine: exitError(stderr)}}
		if topology, err := New(missing).Snapshot(context.Background()); err != nil || len(topology.Sessions) != 0 {
			t.Fatalf("%s: topology=%#v err=%v", stderr, topology, err)
		}
	}
	failing := &scriptRunner{failing: map[string]error{snapshotLine: errFake}}
	if _, err := New(failing).Snapshot(context.Background()); !errors.Is(err, errFake) {
		t.Fatalf("err=%v", err)
	}
}

func TestCommandsTargetStableIDs(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name string
		call func(*Backend) error
		want string
	}{
		{"switch", func(b *Backend) error { return b.SwitchClient(ctx, "", "$2") }, "tmux -u switch-client -t '$2'"},
		{"switch a named client", func(b *Backend) error { return b.SwitchClient(ctx, "/dev/ttys004", "$2") }, "tmux -u switch-client -c /dev/ttys004 -t '$2'"},
		{"keep attached", func(b *Backend) error { return b.KeepAttached(ctx, "$2") }, "tmux -u set-option -t '$2' detach-on-destroy off"},
		{"close", func(b *Backend) error { return b.Close(ctx, "%4") }, "tmux -u kill-pane -t %4"},
		{"submit", func(b *Backend) error { return b.Submit(ctx, "%4") }, "tmux -u send-keys -t %4 Enter"},
		{"keys", func(b *Backend) error { return b.Keys(ctx, "%4", []string{"Down", "Enter"}) }, "tmux -u send-keys -t %4 Down Enter"},
		{"capture", func(b *Backend) error { _, err := b.Capture(ctx, "%4", 0); return err }, "tmux -u capture-pane -p -J -t %4"},
		{"capture history", func(b *Backend) error { _, err := b.Capture(ctx, "%4", 200); return err }, "tmux -u capture-pane -p -J -t %4 -S -200"},
		{"pane paths", func(b *Backend) error { _, err := b.PanePaths(ctx, "$2"); return err }, "tmux -u list-panes -t '$2' -F '#{pane_current_path}'"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			runner := &scriptRunner{}
			if err := test.call(New(runner)); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(runner.calls, []string{test.want}) {
				t.Fatalf("calls=%#v want %q", runner.calls, test.want)
			}
		})
	}
}

func TestCurrentClientSessionAndPanePaths(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: map[string]string{
		"tmux -u display-message -p -t %3 '#{session_id}'":           "$2\n",
		"tmux -u list-clients -F " + command.Quote(clientFormat):     "1\t90\t200\t$2\tclient-90\n0\t80\t100\t$2\t/dev/ttys004\n0\t70\t300\t$5\t/dev/ttys009\n",
		"tmux -u display-message -p '#{session_id}'":                 "$7\n",
		"tmux -u display-message -p -c /dev/ttys004 '#{session_id}'": "$8\n",
		"tmux -u list-panes -t '$2' -F '#{pane_current_path}'":       "/repo/review\n/repo/review/sub\n",
	}}
	backend := New(runner)
	if client, err := backend.PaneClient(ctx, "%3"); err != nil || client != "/dev/ttys004" {
		t.Fatalf("client=%q err=%v", client, err)
	}
	if id, err := backend.CurrentSession(ctx, ""); err != nil || id != "$7" {
		t.Fatalf("current=%q err=%v", id, err)
	}
	if id, err := backend.CurrentSession(ctx, "/dev/ttys004"); err != nil || id != "$8" {
		t.Fatalf("named client's session=%q err=%v", id, err)
	}
	if paths, err := backend.PanePaths(ctx, "$2"); err != nil || !reflect.DeepEqual(paths, []string{"/repo/review", "/repo/review/sub"}) {
		t.Fatalf("paths=%#v err=%v", paths, err)
	}
}

func TestKillSessionToleratesOnlyAConfirmedGoneSession(t *testing.T) {
	ctx := context.Background()
	kill, has := "tmux -u kill-session -t '$2'", "tmux -u has-session -t '$2'"
	for name, probe := range map[string]error{
		"no such session": exitError("can't find session: $2"),
		"no server":       exitError("no server running on /tmp/tmux-501/default"),
	} {
		gone := &scriptRunner{failing: map[string]error{kill: exitError("can't find session"), has: probe}}
		if err := New(gone).KillSession(ctx, "$2"); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	for name, probe := range map[string]error{
		"live session":      nil,
		"probe unreachable": command.ErrUnreachable,
		"probe timed out": &command.ExitError{
			Command: "tmux",
			Code:    -1,
			Err:     context.DeadlineExceeded,
		},
	} {
		failing := map[string]error{kill: errFake}
		if probe != nil {
			failing[has] = probe
		}
		if err := New(&scriptRunner{failing: failing}).KillSession(ctx, "$2"); !errors.Is(err, errFake) {
			t.Fatalf("%s: err=%v", name, err)
		}
	}
}

func TestSessionNameReportsGoneAndUnreachableSessions(t *testing.T) {
	ctx := context.Background()
	display := func(id string) string {
		return command.Line("tmux", "-u", "display-message", "-p", "-t", id, "#{session_name}")
	}
	runner := &scriptRunner{
		replies: map[string]string{display("$1"): "homelab\n", display("$2"): "\n", "tmux -u has-session -t '$3'": ""},
		failing: map[string]error{"tmux -u has-session -t '$2'": exitError("can't find session"), display("$9"): command.ErrUnreachable},
	}
	backend := New(runner)
	if name, err := backend.SessionName(ctx, "$1"); err != nil || name != "homelab" {
		t.Fatalf("name=%q err=%v", name, err)
	}
	if _, err := backend.SessionName(ctx, "$2"); !errors.Is(err, mux.ErrSessionGone) {
		t.Fatalf("gone err=%v", err)
	}
	if _, err := backend.SessionName(ctx, "$9"); !errors.Is(err, command.ErrUnreachable) {
		t.Fatalf("unreachable err=%v", err)
	}
	if _, err := backend.SessionName(ctx, "$3"); err == nil || errors.Is(err, mux.ErrSessionGone) {
		t.Fatalf("empty name of a live session err=%v", err)
	}
	runner.replies[display("$4")] = "\n"
	runner.failing["tmux -u has-session -t '$4'"] = errFake
	if _, err := backend.SessionName(ctx, "$4"); !errors.Is(err, errFake) {
		t.Fatalf("failed probe err=%v", err)
	}
}

func TestFreeTextEndingInASemicolonStaysOneArgument(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: map[string]string{`tmux -u new-window -d -P -F '#{pane_id}' -t '$2:' printf %s 'x\;'`: "%9\n"}}
	backend := New(runner)
	if pane, err := backend.Spawn(ctx, mux.SpawnSpec{Session: "$2", Command: []string{"printf", "%s", "x;"}}); err != nil || pane != "%9" {
		t.Fatalf("pane=%q err=%v calls=%#v", pane, err, runner.calls)
	}
}

func TestSessionNamesAreKeptAsTmuxKeepsThem(t *testing.T) {
	if got := mux.StoredName(New(&plainRunner{}), "feat.x:y"); got != "feat_x_y" {
		t.Fatalf("stored=%q", got)
	}
}

// tmux runs a lone argument through a shell, so a program given alone runs
// through env and owns its pane.
func TestALoneProgramRunsWithoutAShell(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: map[string]string{`tmux -u new-window -d -P -F '#{pane_id}' -t '$2:' env -- claude`: "%9\n"}}
	if pane, err := New(runner).Spawn(ctx, mux.SpawnSpec{Session: "$2", Command: []string{"claude"}}); err != nil || pane != "%9" {
		t.Fatalf("pane=%q err=%v calls=%#v", pane, err, runner.calls)
	}
}

func TestCreateSessionInOneCallWhenNothingRunsInIt(t *testing.T) {
	create := "tmux -u new-session -d -P -F '#{session_id}\t#{session_name}' -s feat.x -c /home/user"
	runner := &scriptRunner{replies: map[string]string{create: "$5\tfeat.x\n"}}
	id, name, err := New(runner).CreateSession(context.Background(), mux.SessionSpec{Name: "feat.x", Dir: "/home/user"})
	if err != nil || id != "$5" || name != "feat.x" || !reflect.DeepEqual(runner.calls, []string{create}) {
		t.Fatalf("id=%q name=%q err=%v calls=%#v", id, name, err, runner.calls)
	}
}

func TestAHostWindowIsSetUpByIDBeforeItsCommandStarts(t *testing.T) {
	create := "tmux -u new-session -d -P -F '#{session_id}\t#{session_name}' -s _muxsy_m cat"
	read := command.Line("tmux", "-u", "display-message", "-p", "-t", "$7", "#{@muxsy-ssh-destination}")
	runner := &scriptRunner{replies: map[string]string{create: "$7\t_muxsy_m\n", read: "host.lan\n"}}
	id, err := New(runner).OpenHostWindow(context.Background(), "_muxsy_m", "host.lan", []string{"ssh", "m"})
	if err != nil || id != "$7" {
		t.Fatalf("id=%q err=%v", id, err)
	}
	setup := command.Line("tmux", "-u",
		"set-option", "-t", "$7", "@muxsy-ssh-destination", "host.lan", ";",
		"set-option", "-t", "$7", "detach-on-destroy", "off", ";",
		"set-option", "-t", "$7", "key-table", "muxsy-remote", ";",
		"set-option", "-t", "$7", "prefix", "None", ";",
		"set-option", "-t", "$7", "remain-on-exit", "failed", ";",
		"set-option", "-t", "$7", "status", "off", ";",
		"respawn-pane", "-k", "-t", "$7", "ssh", "m")
	if destination, err := New(runner).HostWindowDestination(context.Background(), id); err != nil || destination != "host.lan" {
		t.Fatalf("destination=%q err=%v", destination, err)
	}
	if !reflect.DeepEqual(runner.calls, []string{create, setup, read}) {
		t.Fatalf("calls=%#v", runner.calls)
	}
}

func TestCreateSessionRemovesASessionWhoseSetupFailed(t *testing.T) {
	create := "tmux -u new-session -d -P -F '#{session_id}\t#{session_name}' cat"
	setup := "tmux -u respawn-pane -k -t '$7' ssh m"
	runner := &scriptRunner{replies: map[string]string{create: "$7\t7\n"}, failing: map[string]error{setup: errFake}}
	if _, _, err := New(runner).CreateSession(context.Background(), mux.SessionSpec{Command: []string{"ssh", "m"}}); !errors.Is(err, errFake) {
		t.Fatalf("err=%v", err)
	}
	if last := runner.calls[len(runner.calls)-1]; last != "tmux -u kill-session -t '$7'" {
		t.Fatalf("calls=%#v", runner.calls)
	}
}

var bufferPattern = regexp.MustCompile(`^muxsy-[0-9a-f]{16}$`)

func TestPasteLoadsTextFromStandardInputIntoAUniqueBuffer(t *testing.T) {
	runner := &scriptRunner{}
	if err := New(runner).Paste(context.Background(), "%4", []byte("line one\nline two")); err != nil {
		t.Fatal(err)
	}
	if len(runner.calls) != 2 || !reflect.DeepEqual(runner.inputs, []string{"line one\nline two"}) {
		t.Fatalf("calls=%#v inputs=%#v", runner.calls, runner.inputs)
	}
	load := strings.Fields(runner.calls[0])
	if len(load) != 6 || load[1] != "-u" || load[2] != "load-buffer" || load[3] != "-b" || !bufferPattern.MatchString(load[4]) || load[5] != "-" {
		t.Fatalf("load=%q", runner.calls[0])
	}
	if want := "tmux -u paste-buffer -p -r -d -b " + load[4] + " -t %4"; runner.calls[1] != want {
		t.Fatalf("paste=%q want %q", runner.calls[1], want)
	}
}

// Typed text goes through a buffer, unbracketed: as send-keys arguments, a
// trailing ";" would end the command, and a bracketed paste would not read
// as keys typed.
func TestTypeTypesTextThroughABufferUnbracketed(t *testing.T) {
	runner := &scriptRunner{}
	if err := New(runner).Type(context.Background(), "%4", "2;"); err != nil {
		t.Fatal(err)
	}
	if len(runner.calls) != 2 || !reflect.DeepEqual(runner.inputs, []string{"2;"}) {
		t.Fatalf("calls=%#v inputs=%#v", runner.calls, runner.inputs)
	}
	load := strings.Fields(runner.calls[0])
	if want := "tmux -u paste-buffer -r -d -b " + load[4] + " -t %4"; runner.calls[1] != want {
		t.Fatalf("paste=%q want %q", runner.calls[1], want)
	}
}

func TestPasteDeletesTheBufferWhenPastingFails(t *testing.T) {
	runner := &failingPaste{}
	if err := New(runner).Paste(context.Background(), "%4", []byte("x")); !errors.Is(err, errFake) {
		t.Fatalf("err=%v", err)
	}
	if last := runner.calls[len(runner.calls)-1]; !strings.HasPrefix(last, "tmux -u delete-buffer -b muxsy-") {
		t.Fatalf("calls=%#v", runner.calls)
	}
}

type failingPaste struct{ scriptRunner }

func (r *failingPaste) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	output, _ := r.scriptRunner.Run(ctx, name, args...)
	if len(args) > 1 && args[1] == "paste-buffer" {
		return nil, errFake
	}
	return output, nil
}

func (r *failingPaste) RunInput(ctx context.Context, _ []byte, name string, args ...string) ([]byte, error) {
	return r.Run(ctx, name, args...)
}

func TestPasteDeletesTheBufferEvenAfterTheContextIsCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	runner := &cancelledPaste{cancel: cancel}
	if err := New(runner).Paste(ctx, "%4", []byte("secret")); err == nil {
		t.Fatal("paste succeeded")
	}
	if !runner.deletedWithLiveContext {
		t.Fatalf("calls=%#v", runner.calls)
	}
}

// cancelledPaste cancels the caller's context while pasting, as a timeout
// would, and records whether the cleanup still had a live context.
type cancelledPaste struct {
	scriptRunner
	cancel                 context.CancelFunc
	deletedWithLiveContext bool
}

func (r *cancelledPaste) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	_, _ = r.scriptRunner.Run(ctx, name, args...)
	switch args[1] {
	case "paste-buffer":
		r.cancel()
		return nil, ctx.Err()
	case "delete-buffer":
		r.deletedWithLiveContext = ctx.Err() == nil
	}
	return nil, nil
}

func (r *cancelledPaste) RunInput(ctx context.Context, _ []byte, name string, args ...string) ([]byte, error) {
	return r.Run(ctx, name, args...)
}

func TestPasteNeedsARunnerThatPassesInput(t *testing.T) {
	runner := &plainRunner{}
	if err := New(runner).Paste(context.Background(), "%4", []byte("x")); err == nil || len(runner.calls) != 0 {
		t.Fatalf("err=%v calls=%v", err, runner.calls)
	}
}

func TestSpawnStartsACommandInANewWindowOfTheSession(t *testing.T) {
	spawn := "tmux -u new-window -d -P -F '#{pane_id} #{pane_pid}' -t '$2:' -c /repo cat"
	runner := &scriptRunner{replies: map[string]string{spawn: "%9 123\n", "tmux -u source-file -": guardWrote}}
	pane, err := New(runner).Spawn(context.Background(), mux.SpawnSpec{
		Session: "$2", Dir: "/repo", Command: []string{"pi", "--model", "x y"}, Env: map[string]string{"Z": "a b", "MUXSY_AGENT": "a4"},
	})
	if err != nil || pane != "%9" || len(runner.calls) != 2 || len(runner.inputs) != 1 || !strings.Contains(runner.inputs[0], "respawn-pane -k -t %9 -e MUXSY_AGENT=a4") || !strings.Contains(runner.inputs[0], "Z=a b") || !strings.Contains(runner.inputs[0], "x y") {
		t.Fatalf("pane=%q err=%v calls=%#v", pane, err, runner.calls)
	}
}

// socketRunner sends tmux commands to an isolated server.
type socketRunner struct{ socket string }

func (r socketRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	return command.Local{}.Run(ctx, name, r.args(name, args)...)
}

func (r socketRunner) RunInput(ctx context.Context, input []byte, name string, args ...string) ([]byte, error) {
	return command.Local{}.RunInput(ctx, input, name, r.args(name, args)...)
}

func (r socketRunner) args(name string, args []string) []string {
	if name == "tmux" {
		return append([]string{"-L", r.socket, "-f", "/dev/null"}, args...)
	}
	return args
}

func TestBackendAgainstAnIsolatedTmuxServer(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux -u is not installed")
	}
	ctx := context.Background()
	socket := fmt.Sprintf("muxsy-test-%d", os.Getpid())
	scratchServer(t, socket)
	backend := New(socketRunner{socket: socket})

	if topology, err := backend.Snapshot(ctx); err != nil || len(topology.Sessions) != 0 {
		t.Fatalf("no server: topology=%#v err=%v", topology, err)
	}
	id, name, err := backend.CreateSession(ctx, mux.SessionSpec{Name: "homelab", Command: []string{"sleep", "600"}})
	if err != nil || name != "homelab" {
		t.Fatalf("create id=%q name=%q err=%v", id, name, err)
	}
	if err := backend.KeepAttached(ctx, id); err != nil {
		t.Fatal(err)
	}
	topology, err := backend.Snapshot(ctx)
	if err != nil || len(topology.Sessions) != 1 || topology.Sessions[0].Name != "homelab" {
		t.Fatalf("topology=%#v err=%v", topology, err)
	}
	if got, err := backend.SessionName(ctx, id); err != nil || got != "homelab" {
		t.Fatalf("name=%q err=%v", got, err)
	}
	if _, err := backend.SessionName(ctx, "$99"); !errors.Is(err, mux.ErrSessionGone) {
		t.Fatalf("missing ID err=%v", err)
	}
	// tmux says why it refused; muxsy passes that on as it is.
	var exit *command.ExitError
	if _, _, err := backend.CreateSession(ctx, mux.SessionSpec{Name: "homelab"}); !errors.As(err, &exit) || !strings.Contains(exit.Stderr, "duplicate session") {
		t.Fatalf("duplicate err=%v", err)
	}

	pane, err := backend.Spawn(ctx, mux.SpawnSpec{Session: id, Command: []string{"cat"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := backend.Paste(ctx, pane, []byte("first line\nsecond line")); err != nil {
		t.Fatal(err)
	}
	if err := backend.Submit(ctx, pane); err != nil {
		t.Fatal(err)
	}
	// cat echoes what it reads; a short poll absorbs pty latency.
	var screen string
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if screen, err = backend.Capture(ctx, pane, 0); err == nil && strings.Count(screen, "second line") >= 2 {
			break
		}
	}
	if !strings.Contains(screen, "first line") || strings.Count(screen, "second line") < 2 {
		t.Fatalf("screen=%q err=%v", screen, err)
	}
	if err := backend.Close(ctx, pane); err != nil {
		t.Fatal(err)
	}

	if err := backend.KillSession(ctx, id); err != nil {
		t.Fatal(err)
	}
	if err := backend.KillSession(ctx, id); err != nil {
		t.Fatalf("second kill: %v", err)
	}
}

func TestTmuxKeepsTheMultiplexerContract(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux is not installed")
	}
	servers := 0
	muxtest.Contract(t, func(t *testing.T) mux.Backend {
		servers++
		socket := fmt.Sprintf("muxsy-contract-%d-%d", os.Getpid(), servers)
		scratchServer(t, socket)
		return New(socketRunner{socket: socket})
	})
}

func TestTmuxTerminalsAreDrivenReadAndLaidOut(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux is not installed")
	}
	muxtest.Drive(t, func(t *testing.T) mux.Backend {
		socket := fmt.Sprintf("muxsy-drive-%d", os.Getpid())
		scratchServer(t, socket)
		return New(socketRunner{socket: socket})
	})
}

func TestSplitPaneLaysOutASessionInAnIsolatedServer(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux is not installed")
	}
	ctx := context.Background()
	socket := fmt.Sprintf("muxsy-split-%d", os.Getpid())
	scratchServer(t, socket)
	backend := New(socketRunner{socket: socket})
	id, _, err := backend.CreateSession(ctx, mux.SessionSpec{Name: "lay", Window: "code", Command: []string{"sleep", "600"}})
	if err != nil {
		t.Fatal(err)
	}
	read, _ := backend.Snapshot(ctx)
	first := read.Sessions[0].Windows[0].Panes[0].ID
	right, err := backend.SplitPane(ctx, first, mux.SplitSpec{Horizontal: true, Size: 30, Dir: t.TempDir(), Command: []string{"sleep", "600"}})
	if err != nil {
		t.Fatal(err)
	}
	other, err := backend.Spawn(ctx, mux.SpawnSpec{Session: id, Name: "tests", Command: []string{"sleep", "600"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := backend.SelectPane(ctx, right, true); err != nil {
		t.Fatal(err)
	}
	output, err := socketRunner{socket: socket}.Run(ctx, "tmux", "list-panes", "-s", "-t", string(id), "-F", "#{window_name} #{pane_id} #{pane_active} #{window_active} #{window_zoomed_flag} #{pane_width}")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(output)), "\n")
	if len(lines) != 3 || !strings.HasPrefix(lines[0], "code "+string(first)+" 0 1 1") || !strings.HasPrefix(lines[1], "code "+string(right)+" 1 1 1") || !strings.HasPrefix(lines[2], "tests "+string(other)+" 1 0 0") {
		t.Fatalf("panes:\n%s", output)
	}
}

func TestPaneClientNamesTheClientShowingThePane(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux -u is not installed")
	}
	ctx := context.Background()
	socket := fmt.Sprintf("muxsy-client-test-%d", os.Getpid())
	scratchServer(t, socket)
	backend := New(socketRunner{socket: socket})
	shown, _, err := backend.CreateSession(ctx, mux.SessionSpec{Name: "shown", Command: []string{"sleep", "600"}})
	if err != nil {
		t.Fatal(err)
	}
	other, _, err := backend.CreateSession(ctx, mux.SessionSpec{Name: "other", Command: []string{"sleep", "600"}})
	if err != nil {
		t.Fatal(err)
	}
	// script -c on Linux would expand the $ prefix of a session ID.
	attach := []string{"tmux", "-L", socket, "-f", "/dev/null", "attach-session", "-t", "=shown"}
	// script gives the client the terminal tmux requires; its flags differ by OS.
	var client *exec.Cmd
	if runtime.GOOS == "darwin" {
		client = exec.Command("script", append([]string{"-q", "/dev/null"}, attach...)...)
	} else {
		client = exec.Command("script", "-qec", strings.Join(attach, " "), "/dev/null")
	}
	// tmux refuses a client with no usable TERM, which CI runners leave unset.
	client.Env = append(os.Environ(), "TERM=xterm-256color")
	if err := client.Start(); err != nil {
		t.Skipf("no pty for a client: %v", err)
	}
	t.Cleanup(func() { _ = client.Process.Kill(); _ = client.Wait() })

	read, err := backend.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var pane mux.PaneID
	if read.Instance != "tmux/default" {
		t.Fatalf("instance=%q", read.Instance)
	}
	for _, session := range read.Sessions {
		if session.ID == shown {
			pane = session.Windows[0].Panes[0].ID
		}
	}
	var name mux.ClientID
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if name, err = backend.PaneClient(ctx, pane); err == nil {
			break
		}
	}
	if err != nil || !strings.HasPrefix(string(name), "/dev/") {
		t.Fatalf("client=%q err=%v", name, err)
	}
	if err := backend.SwitchClient(ctx, name, other); err != nil {
		t.Fatal(err)
	}
	if current, err := backend.CurrentSession(ctx, name); err != nil || current != other {
		t.Fatalf("current=%q err=%v", current, err)
	}
	clients, err := backend.Clients(ctx)
	if err != nil || len(clients) != 1 || clients[0].ID != name || clients[0].Session != other || clients[0].PID <= 0 || clients[0].Activity <= 0 {
		t.Fatalf("clients=%+v err=%v", clients, err)
	}
}

// scratchServer kills the isolated server named socket when the test ends,
// and removes the socket file tmux leaves behind, even when the server has
// already exited with its last session.
func scratchServer(t *testing.T, socket string) {
	dir := os.Getenv("TMUX_TMPDIR")
	if dir == "" {
		dir = "/tmp"
	}
	path := filepath.Join(dir, fmt.Sprintf("tmux-%d", os.Getuid()), socket)
	t.Cleanup(func() {
		_ = exec.Command("tmux", "-L", socket, "kill-server").Run()
		_ = os.Remove(path)
	})
}

// localeless runs tmux on an isolated server with no locale in its
// environment, as launchd and systemd run the daemon.
type localeless struct{ socket string }

func (r localeless) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	argv := append([]string{"-i", "PATH=" + os.Getenv("PATH"), "HOME=" + os.Getenv("HOME"), name, "-L", r.socket, "-f", "/dev/null"}, args...)
	return command.Local{}.Run(ctx, "env", argv...)
}

func TestASnapshotReadsTabsWithoutALocale(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux is not installed")
	}
	ctx := context.Background()
	socket := fmt.Sprintf("muxsy-locale-test-%d", os.Getpid())
	scratchServer(t, socket)
	backend := New(localeless{socket: socket})
	if _, _, err := backend.CreateSession(ctx, mux.SessionSpec{Name: "main", Command: []string{"sleep", "600"}}); err != nil {
		t.Fatal(err)
	}
	topology, err := backend.Snapshot(ctx)
	if err != nil || len(topology.Sessions) != 1 || topology.Sessions[0].Name != "main" {
		t.Fatalf("topology=%+v err=%v", topology, err)
	}
}

func TestViewReadsTheScreenAsDrawnAndItsCursor(t *testing.T) {
	line := command.Line("tmux", "-u", "capture-pane", "-p", "-e", "-t", "%4", ";", "display-message", "-p", "-t", "%4", "#{cursor_x} #{cursor_y} #{pane_input_off} #{pane_in_mode}")
	runner := &scriptRunner{replies: map[string]string{line: "one\n❯ draft \x1b[2mhint\x1b[0m\n\n9 1 1 1\n"}}
	view, err := New(runner).View(context.Background(), "%4")
	if err != nil || view != (mux.View{Screen: "one\n❯ draft hint\n", Styled: "one\n❯ draft \x1b[2mhint\x1b[0m\n", Typed: "one\n❯ draft     \n", X: 9, Y: 1, InputDisabled: true, InMode: true}) {
		t.Fatalf("view=%+v err=%v", view, err)
	}
}

func TestAttachRunsTmuxsOwnClientOutsideTmux(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux is not installed")
	}
	attach, err := New(&scriptRunner{}).Attach("$3")
	if err != nil || !filepath.IsAbs(attach.Path) || !slices.Equal(attach.Args, []string{"tmux", "-u", "attach-session", "-t", "$3"}) || !slices.Equal(attach.Unset, []string{"TMUX", "TMUX_PANE"}) {
		t.Fatalf("attach=%+v err=%v", attach, err)
	}
}

func TestUnescapeReadsBackWhatTheFormatWrites(t *testing.T) {
	for written, want := range map[string]string{
		`plain`:       "plain",
		`a\ub`:        "a\x1fb",
		`a\rb`:        "a\x1eb",
		`a\\b`:        `a\b`,
		`a\\u`:        `a\u`,
		`trailing\`:   `trailing\`,
		`unknown\q`:   `unknown\q`,
		`\u\r\\\u\\`:  "\x1f\x1e\\\x1f\\",
		"tab\tnl\nok": "tab\tnl\nok",
	} {
		if got := unescape(written); got != want {
			t.Errorf("unescape(%q) = %q, want %q", written, got, want)
		}
	}
}

func TestADirectoryWithTheSeparatorsAndABackslashInItsNameSurvivesTheSnapshot(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux is not installed")
	}
	ctx := context.Background()
	socket := fmt.Sprintf("muxsy-escape-%d", os.Getpid())
	scratchServer(t, socket)
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	hostile := filepath.Join(dir, "a\x1fb\x1ec\\d\te")
	if err := os.Mkdir(hostile, 0o755); err != nil {
		t.Fatal(err)
	}
	backend := New(socketRunner{socket: socket})
	if _, _, err := backend.CreateSession(ctx, mux.SessionSpec{Name: "esc", Dir: hostile, Command: []string{"sleep", "600"}}); err != nil {
		t.Fatal(err)
	}
	topology, err := backend.Snapshot(ctx)
	if err != nil || len(topology.Sessions) != 1 {
		t.Fatalf("topology=%+v err=%v", topology, err)
	}
	window := topology.Sessions[0].Windows[0]
	if got := window.Panes[0].Dir; got != hostile || strings.ContainsAny(window.Name, "\x1f\x1e") {
		t.Fatalf("dir=%q window=%q", got, window.Name)
	}
}

// viewOnce reads pane until match holds, failing after two seconds.
func viewOnce(t *testing.T, backend *Backend, pane mux.PaneID, match func(mux.View) bool) mux.View {
	t.Helper()
	var view mux.View
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		var err error
		if view, err = backend.View(context.Background(), pane); err == nil && match(view) {
			return view
		}
	}
	t.Fatalf("the pane never matched; it shows %q at %d,%d", view.Screen, view.X, view.Y)
	return view
}

func TestMissingGuardReceiptIsNotARetryableScreenChange(t *testing.T) {
	backend := New(&scriptRunner{})
	wrote, err := backend.WriteIfShown(t.Context(), "%1", mux.View{}, []mux.Input{{Text: "only once"}})
	if err == nil || wrote {
		t.Fatalf("missing receipt: wrote=%v err=%v", wrote, err)
	}
}

func TestGuardedPasteStreamsALargePromptOnALargeScreen(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux is not installed")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	socket := fmt.Sprintf("muxsy-large-guard-%d", os.Getpid())
	scratchServer(t, socket)
	backend := New(socketRunner{socket: socket})
	dir := t.TempDir()
	// Read the PTY in raw mode to measure one bracketed paste, without
	// canonical line limits, newline conversion or echo changing the screen.
	program := `stty raw -echo
i=0
while [ "$i" -lt 141 ]; do
  printf '%03d %s\r\n' "$i" "$1"
  i=$((i+1))
done
printf '%s\r\n' "it's a \$HOME ; # comment, } [text] \\"
exec 3>received
printf '\033[?2004hready>'
exec cat >&3`
	// tmux 3.8 caps format expansion at 100 ms. Multibyte rules keep the
	// guard above 16 KiB without scanning hundreds of cells per row.
	id, err := backend.run(ctx, "new-session", "-dP", "-F", "#{pane_id}",
		"-x", "80", "-y", "150", "-c", dir, "sh", "-c", program, "sh", strings.Repeat("─", 40))
	if err != nil {
		t.Fatal(err)
	}
	pane := mux.PaneID(strings.TrimSpace(string(id)))
	seen := viewOnce(t, backend, pane, func(v mux.View) bool { return strings.Contains(v.Screen, "ready>") })
	if len(seen.Screen) < 16<<10 {
		t.Fatalf("screen only %d bytes", len(seen.Screen))
	}
	stale := seen
	stale.Screen = strings.Replace(seen.Screen, "000 ", "old ", 1)
	if wrote, err := backend.WriteIfShown(ctx, pane, stale, []mux.Input{{Text: "wrong screen"}}); err != nil || wrote {
		t.Fatalf("stale screen: wrote=%v err=%v", wrote, err)
	}
	text := strings.Repeat("Review #42: café → \n\t$HOME 'quoted' ; #{pane_id}\n", 24000)
	if wrote, err := backend.WriteIfShown(ctx, pane, seen, []mux.Input{{Text: text, Bracketed: true}}); err != nil || !wrote {
		t.Fatalf("unchanged screen: wrote=%v err=%v", wrote, err)
	}
	if err := backend.Submit(ctx, pane); err != nil {
		t.Fatal(err)
	}
	want := "\x1b[200~" + text + "\x1b[201~\r"
	path := filepath.Join(dir, "received")
	for {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Size() >= int64(len(want)) || ctx.Err() != nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != want {
		t.Fatalf("received %d bytes, want one exact %d-byte paste and Enter: %v", len(got), len(want), err)
	}
	if buffers, err := backend.run(ctx, "list-buffers"); err != nil || len(buffers) != 0 {
		t.Fatalf("leftover buffers: %d bytes, err=%v", len(buffers), err)
	}
}

// A guarded write lands on the screen it was read from, and on no other:
// text the pane echoed since, or a line moved, holds it back.
func TestAGuardedWriteLandsOnlyOnTheScreenItRead(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux is not installed")
	}
	ctx := context.Background()
	socket := fmt.Sprintf("muxsy-guard-%d", os.Getpid())
	scratchServer(t, socket)
	backend := New(socketRunner{socket: socket})
	_, _, err := backend.CreateSession(ctx, mux.SessionSpec{Name: "guard", Command: []string{"sh", "-c", `printf 'a, b} c#d [x]*\n❯ '; exec cat`}})
	if err != nil {
		t.Fatal(err)
	}
	read, _ := backend.Snapshot(ctx)
	pane := read.Sessions[0].Windows[0].Panes[0].ID
	seen := viewOnce(t, backend, pane, func(v mux.View) bool { return strings.Contains(v.Screen, "❯") })
	// Input can be disabled after the last View without changing the screen.
	if _, err := backend.run(ctx, "select-pane", "-d", "-t", string(pane)); err != nil {
		t.Fatal(err)
	}
	if wrote, err := backend.WriteIfShown(ctx, pane, seen, []mux.Input{{Text: "disabled"}}); err != nil || wrote {
		t.Fatalf("disabled pane: wrote=%v err=%v", wrote, err)
	}
	if _, err := backend.run(ctx, "select-pane", "-e", "-t", string(pane)); err != nil {
		t.Fatal(err)
	}
	// Copy mode leaves the screen as read, and would take an Enter.
	if _, err := backend.run(ctx, "copy-mode", "-t", string(pane)); err != nil {
		t.Fatal(err)
	}
	if wrote, err := backend.WriteIfShown(ctx, pane, seen, []mux.Input{{Text: "scrolled"}}); err != nil || wrote {
		t.Fatalf("pane in copy mode: wrote=%v err=%v", wrote, err)
	}
	if _, err := backend.run(ctx, "copy-mode", "-q", "-t", string(pane)); err != nil {
		t.Fatal(err)
	}
	wrote, err := backend.WriteIfShown(ctx, pane, seen, []mux.Input{{Text: "one"}})
	if err != nil || !wrote {
		t.Fatalf("a write on the screen read: wrote=%v err=%v", wrote, err)
	}
	typed := viewOnce(t, backend, pane, func(v mux.View) bool { return strings.Contains(v.Screen, "❯ one") })
	if wrote, err := backend.WriteIfShown(ctx, pane, seen, []mux.Input{{Text: "two"}, {Keys: []string{"Enter"}}}); err != nil || wrote {
		t.Fatalf("a write on a screen that changed: wrote=%v err=%v", wrote, err)
	}
	time.Sleep(100 * time.Millisecond)
	if now, _ := backend.View(ctx, pane); now.Hash() != typed.Hash() {
		t.Fatalf("a held write changed the pane: %q", now.Screen)
	}
	if buffers, _ := backend.run(ctx, "list-buffers"); strings.TrimSpace(string(buffers)) != "" {
		t.Fatalf("a held write left its buffer: %q", buffers)
	}
	if wrote, err := backend.WriteIfShown(ctx, pane, typed, []mux.Input{{Text: " two", Bracketed: true}, {Keys: []string{"Enter"}}}); err != nil || !wrote {
		t.Fatalf("a write on the screen read again: wrote=%v err=%v", wrote, err)
	}
	viewOnce(t, backend, pane, func(v mux.View) bool { return strings.Contains(v.Screen, "❯ one two\n") })
}
