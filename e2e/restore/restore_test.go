package restore_test

import (
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/e2e/agents"
	"github.com/napisani/muxsy/e2e/agents/fakes"
	"github.com/napisani/muxsy/e2e/sandbox"
	agentsapi "github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/kinds"
	_ "modernc.org/sqlite"
)

// The saved layout as a person reads it: its format is the contract these
// tests hold muxsy to, so they decode it themselves.
type snap struct {
	BootID   string         `json:"boot_id"`
	Sessions []savedSession `json:"sessions"`
}

type savedSession struct {
	Name     string            `json:"name"`
	Category string            `json:"category"`
	Labels   map[string]string `json:"labels"`
	Windows  []struct {
		Name   string   `json:"name"`
		Layout paneNode `json:"layout"`
	} `json:"windows"`
}

type paneNode struct {
	Pane   *savedPane `json:"pane"`
	First  *paneNode  `json:"first"`
	Second *paneNode  `json:"second"`
}

type savedPane struct {
	Program string      `json:"program"`
	Agent   *savedAgent `json:"agent"`
}

type savedAgent struct {
	Kind         string `json:"kind"`
	Conversation string `json:"conversation"`
	Transcript   string `json:"transcript"`
}

// panes are the panes of the layout, in order.
func (n paneNode) panes() []*savedPane {
	if n.Pane != nil {
		return []*savedPane{n.Pane}
	}
	var all []*savedPane
	for _, child := range []*paneNode{n.First, n.Second} {
		if child != nil {
			all = append(all, child.panes()...)
		}
	}
	return all
}

// polling makes the daemon look often, so a layout is saved within seconds.
const polling = "poll_interval = 1\n"

func muxsy(t *testing.T, s *sandbox.Sandbox, args ...string) string {
	t.Helper()
	result := s.Muxsy(args...)
	if result.Code != 0 {
		t.Fatalf("muxsy %s: exit %d\n%s%s", strings.Join(args, " "), result.Code, result.Stdout, result.Stderr)
	}
	return strings.TrimSpace(result.Stdout)
}

// snapshot reads a saved layout from the layouts table of the sandbox's
// database, "current" or "previous", and reports whether there is one.
func snapshot(t *testing.T, s *sandbox.Sandbox, slot string) (snap, bool) {
	t.Helper()
	path := filepath.Join(s.State, "muxsy.db")
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return snap{}, false
	}
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro&_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	var body string
	err = db.QueryRow("SELECT body FROM layouts WHERE slot = ?", slot).Scan(&body)
	if errors.Is(err, sql.ErrNoRows) {
		return snap{}, false
	}
	if err != nil {
		t.Fatal(err)
	}
	var found snap
	if err := json.Unmarshal([]byte(body), &found); err != nil {
		t.Fatalf("%s: %v\n%s", slot, err, body)
	}
	return found, true
}

// saves waits until the current snapshot satisfies ok.
func saves(t *testing.T, s *sandbox.Sandbox, why string, ok func(snap) bool) snap {
	t.Helper()
	var latest snap
	s.Eventually(30*time.Second, func() (bool, string) {
		var found bool
		latest, found = snapshot(t, s, "current")
		return found && ok(latest), "waiting for " + why
	})
	return latest
}

func restart(t *testing.T, s *sandbox.Sandbox) snap {
	t.Helper()
	s.RestartTmux()
	var pinned snap
	s.Eventually(30*time.Second, func() (bool, string) {
		var found bool
		pinned, found = snapshot(t, s, "previous")
		return found, "waiting for the old layout to be pinned"
	})
	return pinned
}

func session(layout snap, name string) (savedSession, bool) {
	for _, found := range layout.Sessions {
		if found.Name == name {
			return found, true
		}
	}
	return savedSession{}, false
}

func real(t *testing.T, path string) string {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatal(err)
	}
	return resolved
}

func TestSessionsWindowsSplitsAndDirectoriesComeBackAfterARestart(t *testing.T) {
	t.Parallel()
	s := sandbox.New(t)
	s.WriteConfig(polling + `restore = { programs = { sleep = "sleep 601" } }`)
	// A tab or a newline in a directory's name must not shift what is saved.
	code, logs := real(t, filepath.Join(s.Home, "code")), real(t, filepath.Join(s.Home, "lo\tgs\nand more"))
	s.Tmux("new-session", "-d", "-s", "web", "-n", "code", "-x", "120", "-y", "40", "-c", code)
	s.Tmux("split-window", "-h", "-t", "web:code", "-c", logs)
	s.Tmux("send-keys", "-t", "web:code.0", "sleep 600", "Enter")
	s.Tmux("new-window", "-t", "web", "-n", "tail", "-c", logs)
	s.Tmux("select-window", "-t", "web:code")
	s.Client()
	muxsy(t, s, "session", "set", "web", "category", "work")
	muxsy(t, s, "session", "set", "web", "label", "area=ui")

	latest := saves(t, s, "the layout with the sleep", func(layout snap) bool {
		web, ok := session(layout, "web")
		return ok && web.Category == "work" && web.Labels["area"] == "ui" && len(web.Windows) == 2 && web.Windows[0].Layout.panes()[0].Program == "sleep"
	})
	if latest.BootID == "" {
		t.Fatalf("no boot id in %+v", latest)
	}
	pinned := restart(t, s)
	if web, ok := session(pinned, "web"); !ok || len(web.Windows) != 2 {
		t.Fatalf("pinned=%+v", pinned)
	}

	dry := muxsy(t, s, "restore", "--dry-run")
	if !strings.Contains(dry, "would restore: web") || s.Tmux("list-sessions", "-F", "#{session_name}") != "fresh" {
		t.Fatalf("a dry run:\n%s", dry)
	}
	layoutPlan := muxsy(t, s, "restore", "--layout-only", "--dry-run")
	if !strings.Contains(layoutPlan, "would restore: web") || strings.Contains(layoutPlan, "sleep") || s.Tmux("list-sessions", "-F", "#{session_name}") != "fresh" {
		t.Fatalf("layout-only preview: %s", layoutPlan)
	}
	shells := muxsy(t, s, "restore", "--layout-only")
	if !strings.Contains(shells, "restored: web") || strings.Contains(shells, "started") || s.Tmux("display-message", "-p", "-t", "web:code.0", "#{pane_current_path}") != code || s.Tmux("display-message", "-p", "-t", "web:code.1", "#{pane_current_path}") != logs {
		t.Fatalf("layout-only restore: %s", shells)
	}
	if cmd := s.Tmux("display-message", "-p", "-t", "web:code.0", "#{pane_current_command}"); cmd == "sleep" {
		t.Fatal("layout-only relaunched sleep")
	}
	s.Tmux("kill-session", "-t", "=web")
	report := muxsy(t, s, "restore")
	if !strings.Contains(report, "restored: web") || !strings.Contains(report, "started sleep in web") {
		t.Fatalf("restore said:\n%s", report)
	}
	if labelled := muxsy(t, s, "session", "list", "--filter", "area=ui"); labelled != "web" {
		t.Fatalf("sessions labelled area=ui after the restore: %q", labelled)
	}

	windows := strings.Split(s.Tmux("list-windows", "-t", "web", "-F", "#{window_name}"), "\n")
	if !slices.Equal(windows, []string{"code", "tail"}) {
		t.Fatalf("windows=%v", windows)
	}
	// The directory with a newline in it makes one line of output a tab and a
	// newline long, so panes are read one at a time.
	paneDir := func(target string) string {
		return s.Tmux("display-message", "-p", "-t", target, "#{pane_current_path}")
	}
	if first, second := paneDir("web:code.0"), paneDir("web:code.1"); first != code || second != logs {
		t.Fatalf("panes=%q, %q", first, second)
	}
	if dir := paneDir("web:tail"); dir != logs {
		t.Fatalf("tail's directory=%q", dir)
	}
	s.Eventually(10*time.Second, func() (bool, string) {
		screen := s.Tmux("capture-pane", "-p", "-t", "web:code.0")
		return strings.Contains(screen, "sleep 601"), screen
	})
	// The allowlist is all that started: the second pane runs only its shell.
	if command := s.Tmux("display-message", "-p", "-t", "web:code.1", "#{pane_current_command}"); command == "sleep" {
		t.Fatalf("the unlisted pane runs %s", command)
	}
	if view := muxsy(t, s, "session", "list"); !strings.Contains(view, "web") {
		t.Fatalf("session list:\n%s", view)
	}

	again := muxsy(t, s, "restore")
	if !strings.Contains(again, "skipped, already live: web") || strings.Contains(again, "restored:") {
		t.Fatalf("a second restore:\n%s", again)
	}
	muxsy(t, s, "restore", "--discard")
	if result := s.Muxsy("restore"); result.Code == 0 || !strings.Contains(result.Stderr, "nothing to restore") {
		t.Fatalf("after discarding: code=%d %s%s", result.Code, result.Stdout, result.Stderr)
	}
}

func TestARestartedEmptyServerDoesNotReplaceTheLayoutToRestore(t *testing.T) {
	t.Parallel()
	s := sandbox.New(t)
	s.WriteConfig(polling)
	s.NewSession("keep")
	s.Client()
	saves(t, s, "the first layout", func(layout snap) bool { _, ok := session(layout, "keep"); return ok })
	pinned := restart(t, s)
	// The new server's own layout is saved beside the pin, never over it.
	saves(t, s, "the new layout", func(layout snap) bool { _, ok := session(layout, "fresh"); return ok })
	if _, ok := session(pinned, "keep"); !ok {
		t.Fatalf("pinned=%+v", pinned)
	}
	if again, _ := snapshot(t, s, "previous"); !slices.EqualFunc(again.Sessions, pinned.Sessions, func(a, b savedSession) bool { return a.Name == b.Name }) {
		t.Fatalf("the pinned layout changed: %+v", again)
	}
	if report := muxsy(t, s, "restore"); !strings.Contains(report, "restored: keep") {
		t.Fatalf("restore said:\n%s", report)
	}
}

func TestRestoreKeepsTheLastOpenSessionsAfterRemoval(t *testing.T) {
	t.Parallel()
	s := sandbox.New(t)
	s.WriteConfig(polling + `
categories = { "default", "work" }
restore = { programs = { pi = true, sleep = "sleep 601" } }
`)
	// A Nix sleep is coreutils' multi-call binary, which macOS reports by that name.
	sleep := "sleep"
	if _, err := os.Stat("/bin/sleep"); err == nil {
		sleep = "/bin/sleep"
	}
	s.Tmux("new-session", "-d", "-s", "keep", "-n", "tool", sleep, "600")
	s.NewSession("closed")
	s.Client()
	saves(t, s, "both sessions", func(layout snap) bool {
		keep, found := session(layout, "keep")
		_, closed := session(layout, "closed")
		return found && closed && keep.Windows[0].Layout.panes()[0].Program == "sleep"
	})

	var agent api.Spawned
	if err := json.Unmarshal([]byte(muxsy(t, s, "agent", "spawn", "--json", "--in", "keep", "pi", "hello")), &agent); err != nil {
		t.Fatal(err)
	}
	if got := muxsy(t, s, "agent", "wait", "--timeout", "30s", agent.Send); got != "reached" {
		t.Fatalf("the first turn: %q", got)
	}
	muxsy(t, s, "session", "set", "keep", "category", "work")
	muxsy(t, s, "session", "kill", "closed")
	s.RestartTmux()
	report := muxsy(t, s, "restore")
	for _, want := range []string{"restored: keep", "started pi in keep as ", "started sleep in keep"} {
		if !strings.Contains(report, want) {
			t.Fatalf("restore after closing a session is missing %q:\n%s", want, report)
		}
	}
	list, err := s.Client().ListSessions(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	categories := make(map[string]string)
	for _, session := range list.Visible() {
		categories[session.Name] = session.Category
	}
	if _, fresh := categories["fresh"]; !fresh || len(categories) != 2 || categories["keep"] != "work" {
		t.Fatalf("restored sessions and categories: %v", categories)
	}
}

func TestRestoreDoesNotBringBackAnExplicitlyClosedLastSession(t *testing.T) {
	t.Parallel()
	s := sandbox.New(t)
	s.WriteConfig(polling)
	s.NewSession("closed")
	s.Client()
	saves(t, s, "the only session", func(layout snap) bool { _, ok := session(layout, "closed"); return ok })

	muxsy(t, s, "session", "kill", "closed")
	s.NewSession("fresh")
	if report := muxsy(t, s, "restore"); strings.Contains(report, "closed") {
		t.Fatalf("restore after closing the last session:\n%s", report)
	}
	if names := s.Tmux("list-sessions", "-F", "#{session_name}"); names != "fresh" {
		t.Fatalf("open sessions: %q", names)
	}
}

// runFiles are the arguments each fake of program ran with, by the file that
// recorded them. The files are named by process id, so their order says
// nothing about which run came last.
func runFiles(t *testing.T, s *sandbox.Sandbox, program string) map[string][]string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(s.Agents(), program+".*.json"))
	if err != nil {
		t.Fatal(err)
	}
	all := map[string][]string{}
	for _, file := range files {
		if strings.HasSuffix(file, ".hooks.jsonl") {
			continue
		}
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var args []string
		if err := json.Unmarshal(data, &args); err != nil {
			continue
		}
		all[file] = args
	}
	return all
}

func runs(t *testing.T, s *sandbox.Sandbox, program string) int { return len(runFiles(t, s, program)) }

func TestAListedAgentResumesItsConversation(t *testing.T) {
	t.Parallel()
	for _, fake := range fakes.All() {
		t.Run(fake.Program().Name, func(t *testing.T) {
			t.Parallel()
			agentResumes(t, sandbox.New(t), fake)
		})
	}
}

func agentResumes(t *testing.T, s *sandbox.Sandbox, fake agents.Agent) {
	program := fake.Program().Name
	if _, ok := fakes.Program(fake).(agentsapi.Resumer); !ok {
		t.Skip(program + " cannot be resumed")
	}
	_, byID := fakes.Program(fake).(agentsapi.IDResumer)
	s.WriteConfig(polling + "restore = { programs = { " + program + " = true } }")
	var started api.Spawned
	if err := json.Unmarshal([]byte(muxsy(t, s, "agent", "spawn", "--json", "--name", "work", program, "hello")), &started); err != nil {
		t.Fatal(err)
	}
	if got := muxsy(t, s, "agent", "wait", "--timeout", "30s", started.Send); got != "reached" {
		t.Fatalf("the first turn: %q", got)
	}
	var conversation savedAgent
	saves(t, s, "the agent's conversation", func(layout snap) bool {
		work, ok := session(layout, "work")
		if !ok {
			return false
		}
		for _, pane := range work.Windows[0].Layout.panes() {
			if pane.Agent != nil && pane.Agent.Conversation != "" && (byID || pane.Agent.Transcript != "") {
				conversation = *pane.Agent
				return true
			}
		}
		return false
	})
	before := runFiles(t, s, program)
	restart(t, s)
	plan := muxsy(t, s, "restore", "--dry-run")
	if !strings.Contains(plan, "work") || len(runFiles(t, s, program)) != len(before) {
		t.Fatalf("dry run started a program or omitted work: %s", plan)
	}
	if err := s.Command("tmux", "has-session", "-t", "=work").Run(); err == nil {
		t.Fatal("dry run created the session")
	}
	if pinned, ok := snapshot(t, s, "previous"); !ok {
		t.Fatal("dry run discarded the restore point")
	} else if _, ok := session(pinned, "work"); !ok {
		t.Fatal("dry run lost the pinned session")
	}

	report := muxsy(t, s, "restore")
	if !strings.Contains(report, "started "+program+" in work as ") {
		t.Fatalf("restore said:\n%s", report)
	}
	var resumed []string
	s.Eventually(20*time.Second, func() (bool, string) {
		for file, args := range runFiles(t, s, program) {
			if _, old := before[file]; !old {
				resumed = args
				return true, ""
			}
		}
		return false, "waiting for the resumed agent to start"
	})
	resumer, ok := kinds.All()[agentsapi.Kind(program)].(agentsapi.Resumer)
	if !ok {
		t.Fatalf("%s cannot resume", program)
	}
	launcher, ok := fakes.Program(fake).(agentsapi.Launcher)
	if !ok {
		t.Fatalf("%s cannot be started", program)
	}
	want, ok := resumer.Resume(launcher.Command(), agentsapi.Conversation{ID: conversation.Conversation, Transcript: conversation.Transcript})
	if !ok || !slices.Equal(resumed[:len(want)-1], want[1:]) {
		t.Fatalf("started with %v, want it to begin with %v", resumed, want[1:])
	}
}

func TestAnAgentOutsideTheListIsNotStartedAgain(t *testing.T) {
	t.Parallel()
	s := sandbox.New(t)
	s.WriteConfig(polling)
	var started api.Spawned
	if err := json.Unmarshal([]byte(muxsy(t, s, "agent", "spawn", "--json", "--name", "work", "claude", "hello")), &started); err != nil {
		t.Fatal(err)
	}
	muxsy(t, s, "agent", "wait", "--timeout", "30s", started.Send)
	saves(t, s, "the agent", func(layout snap) bool {
		work, ok := session(layout, "work")
		return ok && work.Windows[0].Layout.Pane != nil && work.Windows[0].Layout.Pane.Agent != nil
	})
	before := runs(t, s, "claude")
	restart(t, s)
	report := muxsy(t, s, "restore")
	if !strings.Contains(report, "restored: work") || strings.Contains(report, "started") {
		t.Fatalf("restore said:\n%s", report)
	}
	time.Sleep(time.Second)
	if after := runs(t, s, "claude"); after != before {
		t.Fatalf("claude ran %d times, then %d", before, after)
	}
}

func TestALayoutTooBigForTheDefaultWindowSizeStillComesBack(t *testing.T) {
	t.Parallel()
	s := sandbox.New(t)
	s.WriteConfig(polling)
	s.Tmux("new-session", "-d", "-s", "big", "-x", "200", "-y", "50")
	s.Tmux("split-window", "-h", "-t", "big", "-l", "12")
	for range 3 {
		s.Tmux("split-window", "-h", "-t", "big:0.{last}", "-l", "50%")
	}
	if count := len(strings.Split(s.Tmux("list-panes", "-t", "big", "-F", "#{pane_id}"), "\n")); count != 5 {
		t.Fatalf("panes made: %d", count)
	}
	s.Client()
	saves(t, s, "the big layout", func(layout snap) bool { _, ok := session(layout, "big"); return ok })
	restart(t, s)
	if report := muxsy(t, s, "restore"); !strings.Contains(report, "restored: big") {
		t.Fatalf("restore said:\n%s", report)
	}
	if count := len(strings.Split(s.Tmux("list-panes", "-t", "big", "-F", "#{pane_id}"), "\n")); count != 5 {
		t.Fatalf("panes restored: %d", count)
	}
	// Room for the saved splits is what the session is made at.
	if size := s.Tmux("display-message", "-p", "-t", "big", "#{window_width}x#{window_height}"); size != "200x50" {
		t.Fatalf("the restored window is %s", size)
	}
}

// With the daemon looking only once an hour, nothing but a call it serves can
// notice the restart: restore must pin the old layout itself.
func TestRestoringRightAfterARestartDoesNotWaitForTheDaemonsNextLook(t *testing.T) {
	t.Parallel()
	s := sandbox.New(t)
	s.WriteConfig("poll_interval = 3600\n")
	s.NewSession("keep")
	s.Client()
	// A layout is saved by a look that finds it unchanged for a few seconds,
	// and only a call that changes something makes the daemon look.
	s.Eventually(30*time.Second, func() (bool, string) {
		muxsy(t, s, "session", "set", "keep", "alert", "look")
		time.Sleep(time.Second)
		layout, found := snapshot(t, s, "current")
		_, named := session(layout, "keep")
		return found && named, "waiting for the layout to be saved"
	})
	s.RestartTmux()
	if report := muxsy(t, s, "restore"); !strings.Contains(report, "restored: keep") {
		t.Fatalf("restore said:\n%s", report)
	}
}
