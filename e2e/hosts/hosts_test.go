package hosts_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
	"github.com/napisani/muxsy/e2e/remote"
	"github.com/napisani/muxsy/e2e/sandbox"
	"github.com/napisani/muxsy/e2e/tui"
)

// linked is a sandbox whose init.lua lists one other host, called remote,
// running in a container with a session db.
func linked(t *testing.T, options ...remote.Option) (*sandbox.Sandbox, *remote.Host) {
	t.Helper()
	return linkedAs(t, `"remote"`, options...)
}

// linkedAs is linked with remote's entry in hosts written as entry.
func linkedAs(t *testing.T, entry string, options ...remote.Option) (*sandbox.Sandbox, *remote.Host) {
	t.Helper()
	s := sandbox.New(t)
	host := remote.Start(t, s, "remote", options...)
	host.Run("tmux new-session -d -s db -x 120 -y 40")
	s.WriteConfig(`hosts = { remote = ` + entry + ` }`)
	s.NewSession("main")
	return s, host
}

// remoteSession waits until the daemon lists the session called name on
// remote, live, and returns it.
func remoteSession(t *testing.T, s *sandbox.Sandbox, name string) api.Session {
	t.Helper()
	var found api.Session
	s.Eventually(60*time.Second, func() (bool, string) {
		list, err := s.Client().ListSessions(context.Background())
		if err != nil {
			return false, err.Error()
		}
		for _, session := range list.All {
			if session.Host == "remote" && session.Name == name && session.Freshness == api.Live {
				found = session
				return true, ""
			}
		}
		return false, fmt.Sprintf("sessions=%v hosts=%+v", list.All, list.HostStates)
	})
	return found
}

func gone(host *remote.Host, session string) bool {
	return host.Run("tmux has-session -t ="+session+" 2>/dev/null && echo here || echo gone") == "gone"
}

func TestAnotherHostsSessionsAreListedAndChangedThroughItsDaemon(t *testing.T) {
	t.Parallel()
	s, host := linked(t)
	remoteSession(t, s, "db")
	hello, err := apiclient.FetchHello(context.Background(), apiclient.Paths{Dir: s.Runtime}.Socket())
	if err != nil || hello.Port != 0 || hello.Capabilities == nil || !hello.Capabilities.FederationDial || hello.Capabilities.FederationAccept {
		t.Fatalf("the outbound-only daemon opened a listener or misreported policy: %+v, %v", hello, err)
	}
	// A prefix names a host only when it is linked, as the daemon reads it.
	for address, want := range map[string]string{"remote/db": "remote", "db": "", "local/db": "", "feat/x": ""} {
		if got, err := s.Client().HostOf(context.Background(), address); err != nil || got != want {
			t.Errorf("%s names host %q, want %q (err=%v)", address, got, want, err)
		}
	}
	if list := s.Muxsy("session", "list"); !strings.Contains(list.Stdout, "remote/db") {
		t.Fatalf("list:\n%s%s", list.Stdout, list.Stderr)
	}
	if result := s.Muxsy("session", "set", "remote/db", "alert", "tests failed"); result.Code != 0 {
		t.Fatalf("set: %s", result.Stderr)
	}
	s.Eventually(10*time.Second, func() (bool, string) {
		alert := remoteSession(t, s, "db").Alert
		return alert == "tests failed", "alert " + alert
	})
	if _, err := s.Client().CreateSession(context.Background(), api.SessionCreateParams{Host: "remote", Name: "made-here"}); err != nil {
		t.Fatal(err)
	}
	if gone(host, "made-here") {
		t.Fatal("the session was not made on remote")
	}
	if result := s.Muxsy("session", "kill", "remote/db"); result.Code != 0 {
		t.Fatalf("kill: %s", result.Stderr)
	}
	if !gone(host, "db") {
		t.Fatal("remote/db is still there")
	}
}

// A host whose daemon goes away is shown stale, then live once the link
// starts its daemon again.
func TestAHostWhoseDaemonStopsIsStaleUntilItsBack(t *testing.T) {
	t.Parallel()
	s, host := linked(t)
	original := remoteSession(t, s, "db")
	host.Run("muxsy daemon stop; tmux -L default rename-session -t =db renamed")
	s.Eventually(60*time.Second, func() (bool, string) {
		list, err := s.Client().ListSessions(context.Background())
		if err != nil {
			return false, err.Error()
		}
		for _, state := range list.HostStates {
			if state.Name == "remote" && state.Freshness == api.Stale {
				return true, ""
			}
		}
		return false, fmt.Sprintf("hosts=%+v", list.HostStates)
	})
	recovered := remoteSession(t, s, "renamed")
	list, err := s.Client().ListSessions(t.Context())
	if err != nil || len(list.All) != 2 || recovered.ShortID != original.ShortID {
		t.Fatalf("after peer restart: %+v, %v", list.All, err)
	}
	for _, row := range list.All {
		if row.Host == api.LocalHost && row.Name != "main" || row.Host == "remote" && row.Name != "renamed" {
			t.Fatalf("replayed an obsolete row: %+v", row)
		}
	}
}

// muxsy doctor shows another host's own report, from its daemon, held to
// this muxsy's build, even from a daemon it has just started.
func TestTheDoctorReportsWhatAnotherHostFindsOfItself(t *testing.T) {
	t.Parallel()
	s, _ := linked(t)
	remoteSession(t, s, "db")
	if stopped := s.Muxsy("daemon", "stop"); stopped.Code != 0 {
		t.Fatalf("stop: %s", stopped.Stderr)
	}
	result := s.Muxsy("doctor", "--json")
	var check api.HostCheck
	if err := json.Unmarshal([]byte(result.Stdout), &check); err != nil || len(check.Hosts) != 2 {
		t.Fatalf("doctor: %v\n%s%s", err, result.Stdout, result.Stderr)
	}
	theirs := check.Hosts[1]
	if theirs.Host != "remote" || theirs.Protocol != api.Current.String() || theirs.Version != check.Hosts[0].Version {
		t.Fatalf("remote's report: %+v", theirs)
	}
	areas := map[api.Area]bool{}
	for _, found := range theirs.Checks {
		areas[found.Area] = true
	}
	if !areas[api.AreaHost] || !areas[api.AreaDaemon] || !areas[api.AreaConfig] || !areas[api.AreaWorktree] {
		t.Fatalf("remote's checks: %+v", theirs.Checks)
	}
}

// Switching to another host's session moves the terminal to a window onto
// that host, whose tmux client shows the session.
func TestSwitchingToAnotherHostsSessionShowsItInAWindowOntoTheHost(t *testing.T) {
	t.Parallel()
	s, host := linked(t)
	switchToRemote(t, s, host)
}

func TestTheRelayAndTerminalUseTheSameFallbackDestination(t *testing.T) {
	t.Parallel()
	s, remote := linkedAs(t, `{ ssh = { "127.0.0.2", "remote" } }`)
	switchToRemote(t, s, remote)
	report := s.Muxsy("doctor", "--json")
	if !strings.Contains(report.Stdout, "connected via remote") || !strings.Contains(report.Stdout, "127.0.0.2") {
		t.Fatalf("doctor did not report both destinations: %s", report.Stdout)
	}
}

// The window reaches the host over mosh when its entry asks.
func TestAWindowOntoAHostCanAttachOverMosh(t *testing.T) {
	if _, err := exec.LookPath("mosh"); err != nil {
		t.Skip("mosh is not installed")
	}
	s, host := linkedAs(t, `{ ssh = "remote", attach = "mosh" }`, remote.Mosh)
	switchToRemote(t, s, host)
	if clients := host.Run("pgrep -c mosh-server || true"); clients == "0" {
		t.Fatal("the window reached remote without mosh")
	}
}

// switchToRemote picks remote/db in the picker and returns the terminal,
// once it shows the session.
func switchToRemote(t *testing.T, s *sandbox.Sandbox, host *remote.Host) *tui.Terminal {
	t.Helper()
	host.Run(`tmux send-keys -t db: 'echo REMOTE-$((6 * 7))' Enter`)
	remoteSession(t, s, "db")
	s.Tmux("bind-key", "f", "display-popup", "-E", "muxsy tui")
	term := tui.Attach(t, s, "main")
	term.Press("Ctrl+b")
	term.Type("f")
	term.Expect("muxsy · ")
	term.Type("db")
	term.Expect("remote")
	term.Press("Enter")
	// The picker's preview shows the session too, so the window is known by
	// the picker having closed.
	term.ExpectGone("muxsy · ")
	term.Expect("REMOTE-42")
	if shown := s.Tmux("list-clients", "-F", "#{client_session}"); !strings.HasPrefix(shown, "_muxsy_") {
		t.Fatalf("the terminal shows %s, not a window onto remote", shown)
	}
	return term
}

// A window whose connection drops says so and reconnects to the session it
// showed.
func TestAWindowWhoseConnectionDropsReconnects(t *testing.T) {
	t.Parallel()
	s, host := linked(t)
	term := switchToRemote(t, s, host)
	// attach-client becomes the window's tmux client there.
	host.Run("kill -9 $(tmux list-clients -F '#{client_pid}')")
	term.Expect("the connection to remote closed")
	host.Run(`tmux send-keys -t db: 'echo BACK-$((6 * 7))' Enter`)
	term.Expect("BACK-42")
}

func TestHostWindowReconnectsWhenSSHStopsResponding(t *testing.T) {
	t.Parallel()
	s, host := linked(t)
	term := switchToRemote(t, s, host)
	// Freeze only the viewer's sshd so the socket stays open and the
	// relay and new SSH connections still work.
	host.Run(`client=$(tmux -L default list-clients -F '#{client_pid}')
		parent=$(ps -o ppid= -p "$client" | tr -d ' ')
		test "$(ps -o comm= -p "$parent")" = sshd && kill -STOP "$parent"`)
	host.Run(`tmux -L default send-keys -t db: 'echo RESUMED-$((6 * 7))' Enter`)
	s.Eventually(40*time.Second, func() (bool, string) {
		screen := term.Screen()
		return strings.Contains(screen, "RESUMED-42"), screen
	})
}

// TestAnotherHostsReposAndWorktreesAreItsDaemons lists, trusts and opens a
// repo on remote from here: remote's daemon reads its own repos setting,
// home directory and trust.
func TestAnotherHostsReposAndWorktreesAreItsDaemons(t *testing.T) {
	t.Parallel()
	s, host := linked(t)
	remoteSession(t, s, "db")
	host.Run(`git init -q -b main ~/code/app && git -C ~/code/app -c user.name=T -c user.email=t@example.com commit -q --allow-empty -m first ` +
		`&& echo 'return {}' > ~/code/app/.muxsy.lua ` +
		`&& mkdir -p ~/.config/muxsy && echo 'repos = { roots = { "~/code" } }' >> ~/.config/muxsy/init.lua`)
	const root = "/home/muxsy/code/app"
	s.Eventually(30*time.Second, func() (bool, string) {
		listed := s.Muxsy("repo", "list", "--host", "remote")
		return strings.Contains(listed.Stdout, root), "repo list: " + listed.Stdout + listed.Stderr
	})
	if listed := s.Muxsy("repo", "list"); strings.Contains(listed.Stdout, root) {
		t.Fatalf("this host lists remote's repo:\n%s", listed.Stdout)
	}

	created, err := s.Client().CreateSession(context.Background(), api.SessionCreateParams{Host: "remote", Name: "app", Dir: "~/code/app"})
	if err != nil {
		t.Fatal(err)
	}
	if got := host.Run("tmux display-message -p -t '" + created.ID + "' '#{pane_current_path}'"); got != root {
		t.Fatalf("the session starts in %q", got)
	}

	if result := s.Muxsy("worktree", "create", "--host", "remote", "--dir", "~/code/app", "feat"); result.Code == 0 || !strings.Contains(result.Stderr, "not trusted") {
		t.Fatalf("an untrusted repo got a worktree: %s%s", result.Stdout, result.Stderr)
	}
	if result := s.Muxsy("repo", "trust", "--host", "remote", "--yes", "~/code/app"); result.Code != 0 {
		t.Fatalf("trust: %s", result.Stderr)
	}
	result := s.Muxsy("worktree", "create", "--host", "remote", "--dir", "~/code/app", "--json", "feat")
	if result.Code != 0 {
		t.Fatalf("create: %s", result.Stderr)
	}
	var worktree api.WorktreeCreated
	if err := json.Unmarshal([]byte(result.Stdout), &worktree); err != nil {
		t.Fatalf("%v: %s", err, result.Stdout)
	}
	if host.Run("git -C ~/code/app worktree list") == "" || gone(host, worktree.SessionName) {
		t.Fatalf("no worktree session on remote: %+v", worktree)
	}
	listed, err := s.Client().WorktreeList(context.Background(), api.WorktreeListParams{Host: "remote"})
	if err != nil || len(listed.Worktrees) != 1 || listed.Worktrees[0].Line != "feat" {
		t.Fatalf("worktrees=%+v err=%v", listed.Worktrees, err)
	}
	if local, _ := s.Client().WorktreeList(context.Background(), api.WorktreeListParams{}); len(local.Worktrees) != 0 {
		t.Fatalf("this host lists remote's worktree: %+v", local.Worktrees)
	}
	before, err := s.Client().ListSessions(t.Context())
	if err != nil || len(before.HostStates) != 1 || before.HostStates[0].Capabilities == nil || !before.HostStates[0].Capabilities.Worktrees {
		t.Fatalf("initial owner advertisement: %+v, %v", before.HostStates, err)
	}
	tip := host.Run("git -C ~/code/app rev-parse feat")
	host.Run("echo 'capabilities.vcs = { worktrees = false }' >> ~/.config/muxsy/init.lua && muxsy daemon stop")
	s.Eventually(60*time.Second, func() (bool, string) {
		list, err := s.Client().ListSessions(t.Context())
		for _, state := range list.HostStates {
			if state.Name == "remote" && state.Freshness == api.Live && state.Capabilities != nil && !state.Capabilities.Worktrees {
				return true, ""
			}
		}
		return false, fmt.Sprintf("advertised capabilities: %+v, %v", list.HostStates, err)
	})
	// The client made this choice using the earlier advertisement.
	_, err = s.Client().WorktreeRemove(t.Context(), api.WorktreeRemoveParams{Host: "remote", Worktree: worktree.Worktree.Path, Force: true})
	var refused *api.Error
	if !errors.As(err, &refused) || refused.Code != api.CodeDisabled {
		t.Fatalf("remove on disabled owner: %v", err)
	}
	if gone(host, worktree.SessionName) || host.Run("git -C "+worktree.Worktree.Path+" rev-parse HEAD") != tip {
		t.Fatal("refused removal changed the owner's session or checkout")
	}
}

// The picker's form makes a session on another host and switches to it there,
// though the new session has no short id yet.
func TestThePickerCreatesASessionOnAnotherHostAndSwitchesToIt(t *testing.T) {
	t.Parallel()
	s, host := linked(t)
	remoteSession(t, s, "db")
	s.Tmux("bind-key", "f", "display-popup", "-E", "muxsy tui")
	term := tui.Attach(t, s, "main")
	term.Press("Ctrl+b")
	term.Type("f")
	term.Expect("muxsy · ")
	term.Type("db")
	term.Expect("remote")
	term.Press("Escape")
	term.Type("c")
	term.Expect("New session")
	term.Expect("remote")
	term.Press("Shift+Tab")
	term.Type("made-there")
	term.Press("Enter")
	s.Eventually(60*time.Second, func() (bool, string) {
		shown := host.Run("tmux list-clients -F '#{client_session}' 2>/dev/null || true")
		return strings.Contains(shown, "made-there"), "remote clients show: " + shown
	})
	// The terminal moves to the window once the remote switch is done.
	s.Eventually(30*time.Second, func() (bool, string) {
		shown := s.Tmux("list-clients", "-F", "#{client_session}")
		return strings.HasPrefix(shown, "_muxsy_"), "the terminal shows " + shown + ", not a window onto remote"
	})
}

// A window row of another host's session shows that window there.
func TestAnotherHostsWindowRowShowsThatWindow(t *testing.T) {
	t.Parallel()
	s, host := linked(t)
	host.Run("tmux new-window -d -t db: -n logs")
	remoteSession(t, s, "db")
	s.Tmux("bind-key", "f", "display-popup", "-E", "muxsy tui")
	term := tui.Attach(t, s, "main")
	term.Press("Ctrl+b")
	term.Type("f")
	term.Expect("muxsy · ")
	term.Type("db")
	term.Expect("/ db▌")
	term.Expect("db ▸2")
	term.Press("Escape", "Tab")
	term.Expect("└─ 1:logs")
	term.Press("Down", "Down", "Enter")
	term.ExpectGone("muxsy · ")
	s.Eventually(10*time.Second, func() (bool, string) {
		window := host.Run(`tmux display-message -p -t db: '#{window_name}'`)
		return window == "logs", "db shows window " + window
	})
}

// asker is an agent on a host with no agent programs: bash, under a name of
// its own so muxsy takes it for an agent program as it takes claude, reports
// a turn waiting on an approval through Claude's hook, and asks with read.
const asker = `cp /bin/bash ~/asker && cat > ~/ask.sh <<'SCRIPT'
report() { printf '%s\n' "$1" | muxsy internal agent-event claude; }
report '{"hook_event_name":"UserPromptSubmit","session_id":"r1","prompt_id":"p1"}'
# The question is on the screen before anyone hears of it.
printf 'Run it? 1 yes, 2 no: '
report '{"hook_event_name":"PermissionRequest","session_id":"r1","prompt_id":"p1","tool_name":"Bash"}'
read -r answer
echo "chose $answer"
SCRIPT
tmux new-session -d -s asker -x 120 -y 40 '~/asker ~/ask.sh; sleep 600'`

// An agent on another host is answered from here: that host's daemon checks
// the screen and presses the keys there.
func TestAnAgentOnAnotherHostIsAnsweredFromHere(t *testing.T) {
	t.Parallel()
	s, host := linked(t)
	remoteSession(t, s, "db")
	host.Run(asker)
	var waiting string
	s.Eventually(30*time.Second, func() (bool, string) {
		list, err := s.Client().ListSessions(context.Background())
		if err != nil {
			return false, err.Error()
		}
		for _, agent := range list.Agents {
			if agent.Host == "remote" && agent.State == api.AgentAwaitingApproval {
				waiting = "remote/" + agent.ID
				return true, ""
			}
		}
		return false, fmt.Sprintf("agents: %+v", list.Agents)
	})
	var read api.ReadResult
	result := s.Muxsy("agent", "read", "--json", waiting)
	if err := json.Unmarshal([]byte(result.Stdout), &read); err != nil || !strings.Contains(read.Screen, "Run it?") {
		t.Fatalf("read %s: %v\n%s%s", waiting, err, result.Stdout, result.Stderr)
	}
	// Text goes through a buffer: as a send-keys argument, tmux would read
	// the trailing ";" as the end of its command.
	typed := s.Muxsy("agent", "input", "--screen", read.ScreenHash, "--text", "2;", waiting)
	if typed.Code != 0 || !strings.Contains(typed.Stdout, "Run it? 1 yes, 2 no: 2;") {
		t.Fatalf("input 2;: exit %d\n%s%s", typed.Code, typed.Stdout, typed.Stderr)
	}
	stale := s.Muxsy("agent", "input", "--screen", read.ScreenHash, waiting, "Enter")
	if stale.Code != 1 || !strings.Contains(stale.Stderr, "screen changed") {
		t.Fatalf("an input on a screen gone: exit %d\n%s%s", stale.Code, stale.Stdout, stale.Stderr)
	}
	hash := strings.TrimPrefix(strings.TrimSpace(typed.Stderr), "screen ")
	if answered := s.Muxsy("agent", "input", "--screen", hash, waiting, "Enter"); answered.Code != 0 || !strings.Contains(answered.Stdout, "chose 2;") {
		t.Fatalf("input Enter: exit %d\n%s%s", answered.Code, answered.Stdout, answered.Stderr)
	}
}
