package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/daemon"
	"github.com/napisani/muxsy/internal/daemon/daemontest"
	"github.com/napisani/muxsy/internal/hook"
	"github.com/napisani/muxsy/internal/host"
	"github.com/napisani/muxsy/internal/mux/muxtest"
	"github.com/napisani/muxsy/internal/snapshot"
	"github.com/napisani/muxsy/internal/store/sqlite/sqlitetest"
)

// runDaemonFor serves backend from a short runtime directory, which
// MUXSY_RUNTIME_DIR points at, until the test ends.
// runDaemonFor serves backend, standing for tmux, whose callers the CLI's
// are; the test's own terminal is no caller.
func runDaemonFor(t *testing.T, backend *muxtest.Backend) apiclient.Paths {
	t.Helper()
	backend.Multiplexer = "tmux"
	for _, name := range []string{"TMUX", "TMUX_PANE", "REX_BLOCK", "REX_CLIENT", "ZELLIJ_SESSION_NAME", "ZELLIJ_PANE_ID", "WEZTERM_PANE"} {
		t.Setenv(name, "")
	}
	return serveDeps(t, daemontest.Deps(t, backend, nil))
}

func serveDeps(t *testing.T, deps daemon.Deps) apiclient.Paths {
	t.Helper()
	paths := daemontest.ShortPaths(t)
	t.Setenv("MUXSY_RUNTIME_DIR", paths.Dir)
	daemontest.Serve(t, paths, deps)
	return paths
}

func TestDaemonPickReadsThroughTheDaemonWithoutTouchingTmux(t *testing.T) {
	backend := muxtest.New(muxtest.Session("$1", "alpha"), muxtest.Session("$2", "beta"))
	runDaemonFor(t, backend)
	t.Setenv("MUXSY_DAEMON", "1")
	local := &fakeTmux{failWith: errors.New("the picker ran tmux")}
	env, stderr := testEnv(local)
	env.runProgram = func(model tea.Model) error {
		if content := model.View().Content; !strings.Contains(content, "alpha") {
			t.Fatalf("sessions missing from picker:\n%s", content)
		}
		return nil
	}
	if code := runWith([]string{"tui"}, env); code != 0 || len(local.calls) != 0 {
		t.Fatalf("exit=%d tmux calls=%v stderr=%s", code, local.calls, stderr)
	}
}

func TestDaemonPickShowsTheErrorAndLogPathWhenTheDaemonCannotStart(t *testing.T) {
	t.Setenv("MUXSY_DAEMON", "1")
	t.Setenv("MUXSY_RUNTIME_DIR", "/tmp/"+strings.Repeat("d", 100))
	env, stderr := testEnv(&fakeTmux{})
	env.runProgram = func(tea.Model) error {
		t.Fatal("the picker opened without a daemon")
		return nil
	}
	if code := runWith([]string{"tui"}, env); code != 1 {
		t.Fatalf("exit=%d", code)
	}
	if text := stderr.String(); !strings.Contains(text, "daemon is unavailable") || !strings.Contains(text, "log: /tmp/ddd") {
		t.Fatalf("stderr=%q", text)
	}
}

func TestDaemonPickShowsTheConfigProblemAndListAllShowsHiddenSessions(t *testing.T) {
	deps := daemontest.Deps(t, muxtest.New(muxtest.Session("$1", "alpha"), muxtest.Session("$2", "_popup_x")), nil)
	// SAFETY: daemontest.Deps builds its Snapshots as a *snapshot.Loader.
	deps.Snapshots.(*snapshot.Loader).SetHooks(onlyAlpha{})
	deps.Problem = func() string { return "init.lua:3: syntax error" }
	serveDeps(t, deps)
	t.Setenv("MUXSY_DAEMON", "1")
	env, stderr := testEnv(&fakeTmux{failWith: errors.New("the picker ran tmux")})
	env.runProgram = func(model tea.Model) error {
		if content := model.View().Content; !strings.Contains(content, "init.lua:3: syntax error") || strings.Contains(content, "_popup_x") {
			t.Fatalf("picker:\n%s", content)
		}
		return nil
	}
	if code := runWith([]string{"tui"}, env); code != 0 {
		t.Fatalf("pick exit=%d stderr=%s", code, stderr)
	}
	var stdout bytes.Buffer
	env.stdout = &stdout
	if code := runWith([]string{"session", "list", "--all"}, env); code != 0 || !strings.Contains(stdout.String(), "_popup_x") || !strings.Contains(stdout.String(), "alpha") {
		t.Fatalf("list --all exit=%d out=%q stderr=%s", code, stdout.String(), stderr)
	}
}

func TestTheDaemonRunsInitLuaForListsAndRemovals(t *testing.T) {
	local := &fakeTmux{current: "$9", windows: []paneRow{
		{SessionID: "$1", SessionName: "main", LastAttached: "30"},
		{SessionID: "$2", SessionName: "_popup_x", LastAttached: "20"},
		{SessionID: "$3", SessionName: "keep", LastAttached: "10"},
	}}
	env, _ := testEnv(local)
	env = withConfig(t, env, `
		categories = { "Doing", "Waiting" }
		on("session.listing", function(ev) return ev.session.name:sub(1, 7) ~= "_popup_" end)
		on("session.removing", function(ev)
			if ev.session.name == "keep" then return false, "kept by init.lua" end
		end, {mode = "blocking"})`)
	ctx, cancel := context.WithCancel(context.Background())
	server, live, err := newServer(ctx, local, env.configPath, sqlitetest.Open(t), t.TempDir(), slog.New(slog.DiscardHandler), false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { live.Close(time.Second) })
	paths := daemontest.ShortPaths(t)
	done := make(chan error, 1)
	go func() {
		done <- daemon.Run(ctx, paths, func() (*daemon.Server, error) { return server, nil })
	}()
	t.Cleanup(func() { cancel(); <-done })
	var client *apiclient.Client
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if client, err = apiclient.Dial(ctx, paths.Socket()); err == nil {
			break
		}
	}
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	list, err := client.ListSessions(ctx)
	if err != nil || len(list.All) != 3 || len(list.Visible()) != 2 || len(list.Warnings) != 0 {
		t.Fatalf("list=%+v err=%v", list, err)
	}
	if strings.Join(list.Categories, ",") != "Doing,Waiting" {
		t.Fatalf("categories=%q", list.Categories)
	}
	if err := client.SetSession(ctx, api.SessionSetParams{Session: "main", Setting: "category", Value: "Waiting"}); err != nil {
		t.Fatal(err)
	}
	caller := api.Caller{Client: "/dev/ttys004"}
	kept, err := client.RemoveSession(ctx, api.SessionRemoveParams{Session: api.SessionRef{Host: api.LocalHost, ID: "$3"}, Name: "keep", Caller: caller})
	if err != nil || !strings.Contains(kept.Failure, "kept by init.lua") {
		t.Fatalf("kept=%+v err=%v", kept, err)
	}
	removed, err := client.RemoveSession(ctx, api.SessionRemoveParams{Session: api.SessionRef{Host: api.LocalHost, ID: "$2"}, Name: "_popup_x", Caller: caller})
	if err != nil || removed.Failure != "" || len(removed.Current.All) != 2 {
		t.Fatalf("removed=%+v err=%v", removed, err)
	}
	if removed.Current.All[0].Category != "Waiting" {
		t.Fatalf("category after a removal=%+v", removed.Current.All[0])
	}
	for _, call := range local.calls {
		if strings.Contains(call, "@muxsy_") {
			t.Fatalf("the daemon used a muxsy tmux option: %s", call)
		}
	}
}

func TestTheDaemonRefusesADatabaseItCannotReadAndLeavesIt(t *testing.T) {
	stateDir := t.TempDir()
	t.Setenv("MUXSY_STATE_DIR", stateDir)
	t.Setenv("MUXSY_RUNTIME_DIR", daemontest.ShortPaths(t).Dir)
	path := filepath.Join(stateDir, "muxsy.db")
	newer := `{"version": 99, "state": {}}`
	if err := os.WriteFile(path, []byte(newer), 0o600); err != nil {
		t.Fatal(err)
	}
	env, stderr := testEnv(&fakeTmux{})
	if code := runWith([]string{"daemon"}, env); code != 1 || !strings.Contains(stderr.String(), path) {
		t.Fatalf("exit=%d stderr=%s", code, stderr)
	}
	if after, _ := os.ReadFile(path); string(after) != newer {
		t.Fatalf("the file changed to %q", after)
	}
}

func TestResetStateRefusesWhileADaemonRunsAndMovesTheFileAside(t *testing.T) {
	stateDir := t.TempDir()
	t.Setenv("MUXSY_STATE_DIR", stateDir)
	runDaemonFor(t, muxtest.New())
	path := filepath.Join(stateDir, "muxsy.db")
	if err := os.WriteFile(path, []byte(`{"version": 1, "state": {}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	env, stderr := testEnv(&fakeTmux{})
	if code := runWith([]string{"daemon", "reset-state"}, env); code != 1 || !strings.Contains(stderr.String(), "muxsy daemon stop") {
		t.Fatalf("while running: exit=%d stderr=%s", code, stderr)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("reset while running: %v", err)
	}
}

func TestResetStateMovesTheDatabaseAsideWhenNoDaemonRuns(t *testing.T) {
	stateDir := t.TempDir()
	t.Setenv("MUXSY_STATE_DIR", stateDir)
	t.Setenv("MUXSY_RUNTIME_DIR", daemontest.ShortPaths(t).Dir)
	path := filepath.Join(stateDir, "muxsy.db")
	if err := os.WriteFile(path, []byte(`{"version": 99}`), 0o600); err != nil {
		t.Fatal(err)
	}
	env, stderr := testEnv(&fakeTmux{})
	var stdout bytes.Buffer
	env.stdout = &stdout
	if code := runWith([]string{"daemon", "reset-state"}, env); code != 0 || !strings.Contains(stdout.String(), path+".") {
		t.Fatalf("exit=%d stdout=%q stderr=%s", code, stdout.String(), stderr)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("database still there: %v", err)
	}
}

func TestSetChangesASessionThroughTheDaemon(t *testing.T) {
	backend := muxtest.New(muxtest.Session("$1", "alpha"))
	paths := runDaemonFor(t, backend)
	env, stderr := testEnv(&fakeTmux{failWith: errors.New("muxsy session set ran tmux")})
	if code := runWith([]string{"session", "set", "alpha", "alert", "tests failed"}, env); code != 0 {
		t.Fatalf("exit=%d stderr=%s", code, stderr)
	}
	if code := runWith([]string{"session", "set", "alpha", "colour", "red"}, env); code != 1 || !strings.Contains(stderr.String(), "unknown setting") {
		t.Fatalf("bad setting: exit=%d stderr=%s", code, stderr)
	}
	client, err := apiclient.Dial(context.Background(), paths.Socket())
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	list, err := client.ListSessions(context.Background())
	if err != nil || list.All[0].Alert != "tests failed" {
		t.Fatalf("list=%+v err=%v", list.All, err)
	}
}

func TestNotifyTellsTheDaemonToRefreshAndAlwaysSucceeds(t *testing.T) {
	backend := muxtest.New(muxtest.Session("$1", "alpha"))
	paths := runDaemonFor(t, backend)
	client, err := apiclient.Dial(context.Background(), paths.Socket())
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	_, subscription, err := client.Subscribe(context.Background(), api.SubscribeParams{})
	if err != nil {
		t.Fatal(err)
	}
	backend.SetSessions(muxtest.Session("$1", "alpha"), muxtest.Session("$2", "beta"))
	env, stderr := testEnv(&fakeTmux{})
	if code := runWith([]string{"internal", "notify", paths.Socket()}, env); code != 0 || stderr.Len() != 0 {
		t.Fatalf("exit=%d stderr=%s", code, stderr)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if event, err := subscription.Next(ctx); err != nil || event.Type != api.EventSessionAdded {
		t.Fatalf("event=%+v err=%v", event, err)
	}
	if code := runWith([]string{"internal", "notify", "/tmp/no-such-daemon.sock"}, env); code != 0 || stderr.Len() != 0 {
		t.Fatalf("no daemon: exit=%d stderr=%s", code, stderr)
	}
}

// serveListening serves a daemon with a loopback network listener for the
// CLI to find through MUXSY_RUNTIME_DIR.
func serveListening(t *testing.T) apiclient.Paths {
	t.Helper()
	deps := daemontest.Deps(t, muxtest.New(muxtest.Session("$1", "alpha")), nil)
	deps.Listen = "127.0.0.1:0"
	return serveDeps(t, deps)
}

func TestEnsureReportsHowToReachTheDaemon(t *testing.T) {
	serveListening(t)
	env, stderr := testEnv(&fakeTmux{})
	var stdout bytes.Buffer
	env.stdout = &stdout
	if code := runWith([]string{"daemon", "ensure", "--json"}, env); code != 0 {
		t.Fatalf("exit=%d stderr=%s", code, stderr)
	}
	var reach apiclient.Reach
	if err := json.Unmarshal(stdout.Bytes(), &reach); err != nil || reach.Port == 0 || reach.Proto != api.Current.String() || reach.Host != "testhost" || !slices.Contains(reach.Caps, api.MethodPairCreate) {
		t.Fatalf("ensure=%s err=%v", stdout.String(), err)
	}
}

// tunnel forwards connections to target, as `ssh -N -L` does: the daemon
// sees them arrive from its own loopback.
func tunnel(t *testing.T, target string) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			local, err := listener.Accept()
			if err != nil {
				return
			}
			remote, err := net.Dial("tcp", target)
			if err != nil {
				_ = local.Close()
				continue
			}
			go func() { _, _ = io.Copy(remote, local); _ = remote.Close() }()
			go func() { _, _ = io.Copy(local, remote); _ = local.Close() }()
		}
	}()
	return listener.Addr().String()
}

func TestAHostPairsThroughATunnelWithACodeFromPair(t *testing.T) {
	paths := serveListening(t)
	env, stderr := testEnv(&fakeTmux{})
	var stdout bytes.Buffer
	env.stdout = &stdout
	if code := runWith([]string{"host", "pair", "nicks-mbp", "--json"}, env); code != 0 {
		t.Fatalf("pair exit=%d stderr=%s", code, stderr)
	}
	var minted api.PairCode
	if err := json.Unmarshal(stdout.Bytes(), &minted); err != nil || minted.Code == "" {
		t.Fatalf("pair=%s err=%v", stdout.String(), err)
	}
	hello, err := apiclient.FetchHello(context.Background(), paths.Socket())
	if err != nil {
		t.Fatal(err)
	}
	local := tunnel(t, fmt.Sprintf("127.0.0.1:%d", hello.Port))
	ctx := context.Background()
	if remote, err := apiclient.FetchHelloAt(ctx, apiclient.Remote{Address: local}); err != nil || remote.Host != "testhost" {
		t.Fatalf("hello through the tunnel=%+v err=%v", remote, err)
	}
	paired, err := apiclient.Pair(ctx, apiclient.Remote{Address: local}, minted.Code)
	if err != nil {
		t.Fatal(err)
	}
	client, err := apiclient.DialNetwork(ctx, apiclient.Remote{Address: local}, paired.Token)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	if list, err := client.ListSessions(ctx); err != nil || len(list.All) != 1 {
		t.Fatalf("list through the tunnel=%+v err=%v", list, err)
	}

	stdout.Reset()
	if code := runWith([]string{"host", "pairings"}, env); code != 0 || !strings.Contains(stdout.String(), "nicks-mbp") {
		t.Fatalf("pair list exit=%d out=%q stderr=%s", code, stdout.String(), stderr)
	}
	stdout.Reset()
	if code := runWith([]string{"host", "revoke", "nicks-mbp"}, env); code != 0 || !strings.Contains(stdout.String(), "revoked "+paired.ID) {
		t.Fatalf("pair revoke exit=%d out=%q stderr=%s", code, stdout.String(), stderr)
	}
	if _, err := apiclient.DialNetwork(ctx, apiclient.Remote{Address: local}, paired.Token); !errors.Is(err, apiclient.ErrNotPaired) {
		t.Fatalf("after revoke: %v", err)
	}
}

func TestEnsureReportsAHeadlessDaemonWithoutANetworkListener(t *testing.T) {
	runDaemonFor(t, muxtest.New())
	env, stderr := testEnv(&fakeTmux{})
	var stdout bytes.Buffer
	env.stdout = &stdout
	if code := runWith([]string{"daemon", "ensure", "--json"}, env); code != 0 {
		t.Fatalf("exit=%d stdout=%q stderr=%s", code, stdout.String(), stderr)
	}
	var reach apiclient.Reach
	if err := json.Unmarshal(stdout.Bytes(), &reach); err != nil || reach.Port != 0 {
		t.Fatalf("expected a daemon with no listener: %+v, %v", reach, err)
	}
}

// withStdin gives env a stdin that reads text.
func withStdin(t *testing.T, env environment, text string) environment {
	t.Helper()
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	go func() { _, _ = writer.WriteString(text); _ = writer.Close() }()
	t.Cleanup(func() { _ = reader.Close() })
	env.stdin = reader
	return env
}

func TestAgentContextDescribesTheCallingPaneWithoutADaemon(t *testing.T) {
	for _, name := range api.CallerVariables {
		t.Setenv(name, "")
	}
	runtime := t.TempDir()
	t.Setenv("MUXSY_RUNTIME_DIR", runtime)
	t.Setenv("MUXSY_AGENT", "a1")
	env, stderr := testEnv(&fakeTmux{})
	var stdout bytes.Buffer
	env.stdout = &stdout
	args := []string{"internal", "agent-context"}
	if code := runWith(args, env); code != 1 || stdout.Len() != 0 || stderr.Len() != 0 {
		t.Fatalf("outside a pane: exit=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	t.Setenv("ZELLIJ_SESSION_NAME", "fixture")
	t.Setenv("ZELLIJ_PANE_ID", "3")
	if code := runWith(args, env); code != 0 || stderr.Len() != 0 {
		t.Fatalf("in a pane: exit=%d stderr=%q", code, stderr.String())
	}
	var got agentContext
	if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	want := agentContext{Pane: "fixture:terminal_3", Socket: filepath.Join(runtime, "daemon.sock"), Run: "a1"}
	if got != want {
		t.Fatalf("context=%+v want=%+v", got, want)
	}
	if _, err := os.Stat(want.Socket); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("caller lookup must not open a daemon: %v", err)
	}
}

func TestAgentEventReportsAHookAndStaysSilent(t *testing.T) {
	deps := daemontest.Deps(t, muxtest.New(muxtest.Session("$1", "alpha")), nil)
	launch := deps.Agents.Reserve()
	t.Setenv("MUXSY_AGENT", launch)
	serveDeps(t, deps)
	t.Setenv("TMUX_PANE", "%$1")
	env, stderr := testEnv(&fakeTmux{})
	var stdout bytes.Buffer
	env.stdout = &stdout
	payload := `{"hook_event_name":"PermissionRequest","session_id":"s1","prompt_id":"p1","tool_name":"Bash","cwd":"/x"}`
	if code := runWith([]string{"internal", "agent-event", "claude"}, withStdin(t, env, payload)); code != 0 || stdout.Len() != 0 || stderr.Len() != 0 {
		t.Fatalf("exit=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	if tracked := deps.Agents.Agents(); len(tracked) != 1 || tracked[0].State != agents.AwaitingApproval || tracked[0].Tool != "Bash" || tracked[0].PID == 0 || tracked[0].Launch != launch {
		t.Fatalf("agents=%+v", tracked)
	}

	t.Setenv("TMUX_PANE", "")
	if code := runWith([]string{"internal", "agent-event", "claude"}, withStdin(t, env, payload)); code != 0 || stdout.Len() != 0 {
		t.Fatalf("outside tmux: exit=%d stdout=%q", code, stdout.String())
	}
	t.Setenv("MUXSY_RUNTIME_DIR", "/tmp/no-muxsy-here")
	t.Setenv("TMUX_PANE", "%$1")
	if code := runWith([]string{"internal", "agent-event", "codex"}, withStdin(t, env, `{"hook_event_name":"Stop"}`)); code != 0 || stdout.Len() != 0 || stderr.Len() != 0 {
		t.Fatalf("no daemon: exit=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
}

// Devin runs the hooks in Claude Code's settings as well as its own, with its
// own payloads: in its pane, a Claude hook reports Devin.
func TestAClaudeHookDevinRunsReportsDevin(t *testing.T) {
	deps := daemontest.Deps(t, muxtest.New(muxtest.Session("$1", "alpha")), nil)
	serveDeps(t, deps)
	t.Setenv("MUXSY_AGENT", "")
	t.Setenv("TMUX_PANE", "%$1")
	t.Setenv("DEVIN_PROJECT_DIR", "/repo")
	env, stderr := testEnv(&fakeTmux{})
	payload := `{"hook_event_name":"UserPromptSubmit","session_id":"keen-salary","prompt_id":"p1"}`
	if code := runWith([]string{"internal", "agent-event", "claude"}, withStdin(t, env, payload)); code != 0 || stderr.Len() != 0 {
		t.Fatalf("exit=%d stderr=%q", code, stderr.String())
	}
	if tracked := deps.Agents.Agents(); len(tracked) != 1 || tracked[0].Kind != "devin" || tracked[0].State != agents.Working {
		t.Fatalf("Devin's run of a Claude hook made agents %+v", tracked)
	}
	// Its own hook for the same prompt is the same turn of the same agent.
	if code := runWith([]string{"internal", "agent-event", "devin"}, withStdin(t, env, payload)); code != 0 {
		t.Fatalf("exit=%d", code)
	}
	if tracked := deps.Agents.Agents(); len(tracked) != 1 || tracked[0].Kind != "devin" || tracked[0].Starts != 1 {
		t.Fatalf("agents=%+v", tracked)
	}
}

func TestAdapterPrintsEachAgentsFile(t *testing.T) {
	env, stderr := testEnv(&fakeTmux{})
	for _, name := range []string{"claude", "codex", "devin"} {
		var stdout bytes.Buffer
		env.stdout = &stdout
		var settings struct {
			Hooks map[string][]struct {
				Matcher string `json:"matcher"`
				Hooks   []struct {
					Command string `json:"command"`
				} `json:"hooks"`
			} `json:"hooks"`
		}
		if code := runWith([]string{"agent", "adapter", name}, env); code != 0 || json.Unmarshal(stdout.Bytes(), &settings) != nil {
			t.Fatalf("%s: exit=%d out=%q stderr=%s", name, code, stdout.String(), stderr)
		}
		stop := settings.Hooks["Stop"]
		if len(stop) != 1 || stop[0].Hooks[0].Command != "muxsy internal agent-event "+name {
			t.Fatalf("%s Stop hook=%+v", name, stop)
		}
	}
	var stdout bytes.Buffer
	env.stdout = &stdout
	if code := runWith([]string{"agent", "adapter", "pi"}, env); code != 0 || !strings.Contains(stdout.String(), "/v1/agent") {
		t.Fatalf("pi: exit=%d", code)
	}
	if code := runWith([]string{"agent", "adapter", "vim"}, env); code != 2 {
		t.Fatalf("unknown adapter exit=%d", code)
	}
}

func TestKillThroughTheDaemonFindsASessionByNameOrShortID(t *testing.T) {
	backend := muxtest.New(muxtest.Session("$1", "alpha"), muxtest.Session("$2", "beta"))
	runDaemonFor(t, backend)
	t.Setenv("MUXSY_DAEMON", "1")
	t.Setenv("TMUX_PANE", "")
	env, stderr := testEnv(&fakeTmux{failWith: errors.New("kill ran tmux in process")})
	if code := runWith([]string{"session", "kill", "beta"}, env); code != 0 {
		t.Fatalf("exit=%d stderr=%s", code, stderr)
	}
	if code := runWith([]string{"session", "kill", "s1"}, env); code != 0 {
		t.Fatalf("by short id: exit=%d stderr=%s", code, stderr)
	}
	if code := runWith([]string{"session", "kill", "nope"}, env); code != 1 || !strings.Contains(stderr.String(), `"nope" not found`) {
		t.Fatalf("unknown: exit=%d stderr=%s", code, stderr)
	}
	if !slices.Contains(backend.Log(), "kill $2") || !slices.Contains(backend.Log(), "kill $1") {
		t.Fatalf("operations=%q", backend.Log())
	}
}

func TestAPeersTokenIsForTheDestinationItWasPairedThrough(t *testing.T) {
	ctx := context.Background()
	tokens := storeTokens{sqlitetest.Open(t).Peers()}
	paired := host.Config{Name: "supermicro", Target: "nick@supermicro"}
	if err := tokens.SetToken(ctx, paired, "mxs_secret"); err != nil {
		t.Fatal(err)
	}
	if token, err := tokens.Token(ctx, paired); err != nil || token != "mxs_secret" {
		t.Fatal("the token was not kept")
	}
	moved := host.Config{Name: "supermicro", Target: "nick@elsewhere"}
	if token, err := tokens.Token(ctx, moved); err != nil || token != "" {
		t.Fatalf("the other destination got a token: present=%t err=%v", token != "", err)
	}
	if err := tokens.SetToken(ctx, moved, "alternate"); err != nil {
		t.Fatal(err)
	}
	if token, err := tokens.Token(ctx, paired); err != nil || token != "mxs_secret" {
		t.Fatal("the alternate route replaced the original pairing")
	}
}

// onlyAlpha lists only the session named alpha.
type onlyAlpha struct{}

func (onlyAlpha) Fire(spec hook.Spec, payloads []hook.Table) []hook.Result {
	results := make([]hook.Result, len(payloads))
	for index, payload := range payloads {
		// SAFETY: hook.TableOf builds every session as a Table of strings.
		if payload["session"].(hook.Table)["name"] != "alpha" {
			results[index].Veto = "hidden"
		}
	}
	return results
}
