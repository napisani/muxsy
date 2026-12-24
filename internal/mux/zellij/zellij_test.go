package zellij

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/command"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/mux/muxtest"
)

// Tabs come in their order, with their terminals placed in cells; plugins
// and a pane suspended under another are no panes, and a floating one is in
// no split.
func TestASessionIsReadAsItsTabsAndTerminals(t *testing.T) {
	const tabs = `[{"tab_id":4,"position":1,"name":"logs","active":true,"viewport_rows":40,"viewport_columns":100},
	{"tab_id":0,"position":0,"name":"code","active":false,"viewport_rows":40,"viewport_columns":100}]`
	const panes = `[{"id":2,"is_plugin":true,"tab_id":0,"pane_x":0,"pane_y":0,"pane_rows":1,"pane_columns":100},
	{"id":0,"tab_id":0,"is_focused":true,"pane_x":0,"pane_y":0,"pane_rows":40,"pane_columns":50,"pane_command":"/usr/bin/nvim main.go","pane_cwd":"/src"},
	{"id":1,"tab_id":0,"exited":true,"pane_x":50,"pane_y":0,"pane_rows":40,"pane_columns":50,"pane_command":"sleep 600","pane_cwd":"/tmp"},
	{"id":5,"tab_id":0,"is_suppressed":true,"pane_x":0,"pane_y":0,"pane_rows":40,"pane_columns":50},
	{"id":3,"tab_id":4,"is_floating":true,"pane_x":10,"pane_y":10,"pane_rows":5,"pane_columns":5,"pane_command":"bash"}]`
	var readTabs []tab
	var readPanes []pane
	if err := json.Unmarshal([]byte(tabs), &readTabs); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(panes), &readPanes); err != nil {
		t.Fatal(err)
	}
	slices.SortFunc(readTabs, func(a, b tab) int { return a.Position - b.Position })
	want := mux.Session{ID: "work", Name: "work", Windows: []mux.Window{
		{ID: "work:tab_0", Index: 0, Name: "code", Size: mux.Size{Width: 100, Height: 40}, Panes: []mux.Pane{
			{ID: "work:terminal_0", Active: true, Dir: "/src", Program: "nvim", Rect: &mux.Rect{Width: 50, Height: 40}},
			{ID: "work:terminal_1", Dead: true, Dir: "/tmp", Program: "sleep", Rect: &mux.Rect{Left: 50, Width: 50, Height: 40}},
		}},
		{ID: "work:tab_4", Index: 1, Name: "logs", Active: true, Size: mux.Size{Width: 100, Height: 40}, Panes: []mux.Pane{
			{ID: "work:terminal_3", Program: "bash"},
		}},
	}}
	if got := sessionTopology("work", readTabs, readPanes); !reflect.DeepEqual(got, want) {
		gotJSON, _ := json.Marshal(got)
		wantJSON, _ := json.Marshal(want)
		t.Fatalf("session=%s\nwant    %s", gotJSON, wantJSON)
	}
}

func TestIDsCarryTheSessionAndSplitAtTheLastColon(t *testing.T) {
	if session, number, ok := splitID(string(paneID("a:b", 12)), terminalPrefix); !ok || session != "a:b" || number != 12 {
		t.Fatalf("session=%q number=%d ok=%v", session, number, ok)
	}
	for _, bad := range []string{"terminal_1", "work:tab_1", "work:terminal_x", ":terminal_1", "work:terminal_-1"} {
		if _, _, ok := splitID(bad, terminalPrefix); ok {
			t.Errorf("%q read as a pane", bad)
		}
	}
}

// A caller in a Zellij terminal names its pane as the backend lists it.
func TestTheCallerInAZellijTerminalNamesThePaneAsListed(t *testing.T) {
	env := map[string]string{"ZELLIJ_SESSION_NAME": "a:b", "ZELLIJ_PANE_ID": "12"}
	caller := api.CallerFrom(func(name string) string { return env[name] })
	if caller.Pane != string(paneID("a:b", 12)) || caller.Multiplexer != "zellij" {
		t.Fatalf("caller=%+v, want pane %s", caller, paneID("a:b", 12))
	}
}

func TestRunningAndExitedSessionsAreToldApart(t *testing.T) {
	live, exited := liveSessions("work [Created 2s ago] (current)\nold [Created 1h ago] (EXITED - attach to resurrect)\nspaced name [Created 5m ago] \n\n")
	if !slices.Equal(live, []string{"work", "spaced name"}) || !slices.Equal(exited, []string{"old"}) {
		t.Fatalf("live=%q exited=%q", live, exited)
	}
}

// The root is the process with the pane's variables that the session's
// server started, not a forged one elsewhere or a shell under the root.
func TestThePanesProcessIsTheOneItsServerStarted(t *testing.T) {
	const ps = `  10     1 /usr/bin/zellij --server /tmp/zj/contract_version_1/abc HOME=/root
  20    10 bash ZELLIJ=0 ZELLIJ_PANE_ID=3 ZELLIJ_SESSION_NAME=work SHELL=/bin/bash
  21    20 claude ZELLIJ=0 ZELLIJ_PANE_ID=3 ZELLIJ_SESSION_NAME=work
  30     1 forged ZELLIJ_PANE_ID=3 ZELLIJ_SESSION_NAME=work
  40    10 bash ZELLIJ_PANE_ID=33 ZELLIJ_SESSION_NAME=work
  50    10 bash ZELLIJ_PANE_ID=3 ZELLIJ_SESSION_NAME=workshop`
	if pid, ok := rootProcess(ps, "work", 3, ""); !ok || pid != 20 {
		t.Fatalf("pid=%d ok=%v", pid, ok)
	}
	if _, ok := rootProcess(ps, "work", 4, ""); ok {
		t.Fatal("found a pane no process runs in")
	}
}

// A session of the same name under another socket directory's server is
// another session; with no directory to tell them apart, neither is chosen.
func TestThePanesProcessIsUnderTheServerOfItsSocketDirectory(t *testing.T) {
	const ps = `  10     1 zellij --server /tmp/a/contract_version_1/abc
  11     1 zellij --server /tmp/ab/contract_version_1/def
  20    10 claude ZELLIJ_PANE_ID=0 ZELLIJ_SESSION_NAME=work
  30    11 claude ZELLIJ_PANE_ID=0 ZELLIJ_SESSION_NAME=work`
	if pid, ok := rootProcess(ps, "work", 0, "/tmp/ab/"); !ok || pid != 30 {
		t.Fatalf("pid=%d ok=%v", pid, ok)
	}
	if pid, ok := rootProcess(ps, "work", 0, ""); ok {
		t.Fatalf("chose %d of two sessions called work", pid)
	}
}

func TestALayoutQuotesWhatItRuns(t *testing.T) {
	got := layout(mux.SessionSpec{Window: `my "tab"`, Dir: `/a\b`, Command: []string{"sh", "-c", "echo hi\nthere"}})
	want := `layout { tab name="my \"tab\"" { pane cwd="/a\\b" command="sh" close_on_exit=true { args "-c" "echo hi\nthere"; }; }; }`
	if got != want {
		t.Fatalf("layout=%s\nwant   %s", got, want)
	}
	if got := layout(mux.SessionSpec{}); got != "layout { tab { pane; }; }" {
		t.Fatalf("empty layout=%s", got)
	}
	if got := kdlString("bell\a"); got != `"bell\u{7}"` {
		t.Fatalf("control character: %s", got)
	}
}

func TestLongTextIsCutAtRuneBoundaries(t *testing.T) {
	// The leading byte puts every argLimit-th byte inside a rune.
	text := "a" + strings.Repeat("é", argLimit)
	pieces := chunks(text)
	if strings.Join(pieces, "") != text || len(pieces) != 3 {
		t.Fatalf("%d pieces", len(pieces))
	}
	for _, piece := range pieces {
		if len(piece) > argLimit || !utf8.ValidString(piece) {
			t.Fatalf("a piece of %d bytes, valid=%v", len(piece), utf8.ValidString(piece))
		}
	}
}

func TestEveryKeyAgentInputTakesHasAZellijName(t *testing.T) {
	for _, key := range []string{"Enter", "Escape", "Tab", "BTab", "Space", "BSpace", "Up", "Down", "Left", "Right", "Home", "End", "PageUp", "PageDown"} {
		if _, ok := keyNames[key]; !ok {
			t.Errorf("no Zellij key for %s", key)
		}
	}
}

func TestZellijKeepsTheMultiplexerContract(t *testing.T) {
	zellij := zellijExecutable(t)
	muxtest.Contract(t, func(t *testing.T) mux.Backend {
		privateServer(t, zellij)
		return viewed{Backend: New(command.Local{}, zellij), zellij: zellij, t: t}
	})
}

func TestZellijTerminalsAreDrivenReadAndLaidOut(t *testing.T) {
	zellij := zellijExecutable(t)
	muxtest.Drive(t, func(t *testing.T) mux.Backend {
		privateServer(t, zellij)
		return New(command.Local{}, zellij)
	})
}

// A session no client shows takes no tab, and Spawn says why.
func TestASessionNoClientShowsTakesNoTab(t *testing.T) {
	zellij := zellijExecutable(t)
	privateServer(t, zellij)
	backend := New(command.Local{}, zellij)
	ctx := context.Background()
	id, _, err := backend.CreateSession(ctx, mux.SessionSpec{Name: "unseen", Command: []string{"sleep", "600"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := backend.Spawn(ctx, mux.SpawnSpec{Session: id, Command: []string{"sleep", "600"}}); !errors.Is(err, mux.ErrNoClient) {
		t.Fatalf("spawn: %v", err)
	}
}

// zellijExecutable is the zellij to test with; the test is skipped without
// one.
func zellijExecutable(t *testing.T) string {
	t.Helper()
	path, err := command.Find("zellij")
	if err != nil {
		t.Skip("zellij is not installed")
	}
	return path
}

// privateServer points zellij at sockets and a config of the test's own, so
// its sessions are none of the user's, and ends them with the test.
func privateServer(t *testing.T, zellij string) {
	t.Helper()
	// A unix socket path is limited to about 100 bytes, which t.TempDir can pass.
	dir, err := os.MkdirTemp("", "zj")
	if err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(dir, "config")
	if err := os.MkdirAll(config, 0o700); err != nil {
		t.Fatal(err)
	}
	settings := "show_startup_tips false\nshow_release_notes false\nsession_serialization false\n"
	if err := os.WriteFile(filepath.Join(config, "config.kdl"), []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ZELLIJ_SOCKET_DIR", filepath.Join(dir, "sockets"))
	t.Setenv("ZELLIJ_CONFIG_DIR", config)
	for _, name := range []string{"ZELLIJ", "ZELLIJ_SESSION_NAME", "ZELLIJ_PANE_ID"} {
		t.Setenv(name, "")
		if err := os.Unsetenv(name); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		_ = exec.Command(zellij, "kill-all-sessions", "--yes").Run()
		_ = os.RemoveAll(dir)
	})
}

// viewed attaches a client to each session it creates, as a person showing
// it would, since Zellij opens a tab only in a session a client shows.
type viewed struct {
	*Backend
	zellij string
	t      *testing.T
}

func (v viewed) CreateSession(ctx context.Context, spec mux.SessionSpec) (mux.SessionID, string, error) {
	id, name, err := v.Backend.CreateSession(ctx, spec)
	if err == nil {
		show(v.t, v.zellij, name)
	}
	return id, name, err
}

// show attaches a zellij client to session in a terminal of a private tmux
// server, and waits until Zellij counts it.
func show(t *testing.T, zellij, session string) {
	t.Helper()
	tmux, err := command.Find("tmux")
	if err != nil {
		t.Skip("showing a Zellij session takes tmux, which is not installed")
	}
	socket := filepath.Join(os.Getenv("ZELLIJ_SOCKET_DIR"), "..", "tmux")
	viewer := exec.Command(tmux, "-S", socket, "-f", "/dev/null", "new-session", "-d", "-x", "160", "-y", "48", zellij, "attach", session)
	if output, err := viewer.CombinedOutput(); err != nil {
		t.Fatalf("tmux: %v\n%s", err, output)
	}
	t.Cleanup(func() { _ = exec.Command(tmux, "-S", socket, "kill-server").Run() })
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		output, err := exec.Command(zellij, "--session", session, "action", "list-clients").Output()
		if err == nil && strings.Count(strings.TrimSpace(string(output)), "\n") >= 1 {
			return
		}
	}
	t.Fatalf("no client came to show %s", session)
}
