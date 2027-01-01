package picker_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/e2e/sandbox"
	"github.com/napisani/muxsy/e2e/tui"
)

// header starts the first line the picker draws.
const header = "muxsy · "

// world is a sandbox with sessions alpha, beta and gamma, alpha attached in a
// real terminal, and prefix f bound to the picker as dotfiles binds it.
func world(t *testing.T) (*sandbox.Sandbox, *tui.Terminal) {
	t.Helper()
	s := sandbox.New(t)
	for _, name := range []string{"alpha", "beta", "gamma"} {
		s.NewSession(name)
	}
	s.Tmux("bind-key", "f", "display-popup", "-E", "muxsy tui")
	return s, tui.Attach(t, s, "alpha")
}

// pick opens the picker through its key binding.
// popupCorner is the top left of tmux's popup border.
const popupCorner = "┌"

func pick(term *tui.Terminal) {
	term.Press("Ctrl+b")
	term.Type("f")
	term.Expect(header)
}

// closed waits until the picker has exited and tmux has closed its popup:
// its screen clears first, and the popup takes keys until tmux closes it.
func closed(s *sandbox.Sandbox, term *tui.Terminal) {
	term.ExpectGone(header)
	term.ExpectGone(popupCorner)
	s.Eventually(5*time.Second, func() (bool, string) {
		for _, process := range s.Processes() {
			if strings.Contains(process, "muxsy tui") {
				return false, process + " is still running"
			}
		}
		return true, ""
	})
}

// shown is the session the terminal's tmux client shows.
func shown(s *sandbox.Sandbox) string { return s.Tmux("list-clients", "-F", "#{client_session}") }

func waitShown(s *sandbox.Sandbox, want string) {
	s.Eventually(5*time.Second, func() (bool, string) {
		got := shown(s)
		return got == want, "the client shows " + got
	})
}

func session(t *testing.T, s *sandbox.Sandbox, name string) api.Session {
	t.Helper()
	list, err := s.Client().ListSessions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, session := range list.All {
		if session.Name == name {
			return session
		}
	}
	return api.Session{}
}

func TestThePickerSwitchesTheClientToTheChosenSession(t *testing.T) {
	t.Parallel()
	s, term := world(t)
	pick(term)
	for _, name := range []string{"alpha", "beta", "gamma"} {
		term.Expect(name)
	}
	term.Type("gma")
	term.ExpectGone("beta")
	term.Press("Enter")
	closed(s, term)
	waitShown(s, "gamma")
}

// Escape leaves the filter for normal mode, where it does nothing more; q
// closes the picker.
func TestTUIOpensTheRequestedViewWithoutCreatingASession(t *testing.T) {
	for view, screen := range map[string]string{"inbox": "muxsy · Inbox", "automations": "AUTOMATIONS", "create": "New session"} {
		t.Run(view, func(t *testing.T) {
			s, term := world(t)
			s.Tmux("bind-key", "f", "display-popup", "-E", "muxsy tui "+view)
			term.Press("Ctrl+b")
			term.Type("f")
			term.Expect(screen)
			if view == "inbox" {
				term.Expect("Nothing needs you")
				term.Type("/zz")
				term.Expect("No agents match")
				term.Press("Escape")
				term.Expect("NORMAL  / zz")
				term.Type("P")
				term.ExpectGone(screen)
				term.Expect("beta")
			}
			if got := s.Tmux("list-sessions", "-F", "#{session_name}"); got != "alpha\nbeta\ngamma" {
				t.Fatalf("opening %s changed sessions: %q", view, got)
			}
		})
	}
}

func TestPickerRestoresTheLostSession(t *testing.T) {
	t.Parallel()
	s := sandbox.New(t)
	s.WriteConfig("poll_interval = 1")
	s.LoseSession("lost")
	s.Tmux("bind-key", "f", "display-popup", "-E", "muxsy tui")
	term := tui.Attach(t, s, "fresh")
	pick(term)
	term.Press("Escape")
	term.Type("U")
	term.Expect("restored lost")
	if got := s.Tmux("list-sessions", "-F", "#{session_name}"); got != "fresh\nlost" {
		t.Fatalf("sessions after restore: %q", got)
	}
}

func TestRestoreFromThePickerReportsWhenNothingIsPinned(t *testing.T) {
	s, term := world(t)
	pick(term)
	term.Press("Escape")
	term.Type("U")
	term.Expect("Nothing to restore")
	if got := s.Tmux("list-sessions", "-F", "#{session_name}"); got != "alpha\nbeta\ngamma" {
		t.Fatalf("restore changed live sessions: %q", got)
	}
}

func TestQClosesThePickerWhereItWas(t *testing.T) {
	t.Parallel()
	s, term := world(t)
	pick(term)
	term.Press("Escape")
	term.Expect("NORMAL")
	term.Press("Escape")
	term.Type("q")
	closed(s, term)
	if got := shown(s); got != "alpha" {
		t.Fatalf("the client moved to %s", got)
	}
}

func TestASessionMovesToAnotherCategoryAndItsTab(t *testing.T) {
	t.Parallel()
	s, term := world(t)
	pick(term)
	term.Type("beta")
	term.Press("Escape")
	term.Type("m")
	term.Type("l")
	term.Press("Enter")
	term.Expect("Moved to Review")
	if got := session(t, s, "beta").Category; got != "Review" {
		t.Fatalf("beta's category is %q", got)
	}
	term.Type("/")
	term.Press("Backspace", "Backspace", "Backspace", "Backspace")
	term.ExpectGone("beta")
	term.Press("Ctrl+n")
	term.Expect("beta")
	term.ExpectGone("gamma")
}

func TestRemovedCategoryKeepsItsSessions(t *testing.T) {
	t.Parallel()
	s, term := world(t)
	if result := s.Muxsy("session", "set", "beta", "category", "Review"); result.Code != 0 {
		t.Fatal(result.Stderr)
	}
	pick(term)
	s.WriteConfig(`categories = {"Active"}`)
	term.Expect("Uncategorized")
	term.ExpectGone("beta")
	term.Press("Ctrl+n")
	term.Expect("beta [Review]")
	s.WriteConfig(`categories = {"Active", "Review"}`)
	term.ExpectGone("Uncategorized")
	term.Press("Ctrl+n")
	term.Expect("beta")
	if got := session(t, s, "beta").Category; got != "Review" {
		t.Fatalf("stored category %q", got)
	}
}

func TestTheSortOrderAndTabAreRememberedForTheNextLaunch(t *testing.T) {
	t.Parallel()
	s, term := world(t)
	pick(term)
	term.Expect("sort: recency")
	term.Press("Escape")
	term.Type("s")
	term.Expect("sort: branch")
	term.Type("n")
	term.Type("q")
	closed(s, term)

	pick(term)
	term.Expect("sort: branch")
	settings, err := s.Client().UIGet(context.Background(), "picker")
	if err != nil || settings["sort"] != "branch" || settings["category"] != "Review" {
		t.Fatalf("picker settings=%v err=%v", settings, err)
	}
}

func TestRemovingASessionKillsIt(t *testing.T) {
	t.Parallel()
	s, term := world(t)
	pick(term)
	term.Type("gamma")
	term.Press("Escape")
	term.Type("x")
	term.Expect("Remove gamma? It ends its window.")
	term.Press("Escape")
	term.ExpectGone("Remove gamma?")
	if err := s.Command("tmux", "has-session", "-t", "=gamma").Run(); err != nil {
		t.Fatal("cancelling confirmation removed gamma")
	}
	term.Type("x")
	term.Expect("Remove gamma? It ends its window.")
	term.Press("Enter")
	term.Expect("✓ Removed")
	if err := s.Command("tmux", "has-session", "-t", "=gamma").Run(); err == nil {
		t.Fatal("gamma is still in tmux")
	}
}

func TestSwitchAfterRemovingASession(t *testing.T) {
	for _, removed := range []string{"alpha", "gamma"} {
		t.Run(removed, func(t *testing.T) {
			t.Parallel()
			s, term := world(t)
			pick(term)
			term.Type(removed)
			term.Press("Escape")
			term.Type("x")
			term.Expect("Remove " + removed + "?")
			term.Press("Enter")
			term.Expect("✓ Removed")
			term.ExpectGone("No matching sessions")
			target := "beta"
			if shown(s) == target {
				target = "gamma"
			}
			term.Type("/")
			term.Type(target)
			term.Press("Enter")
			closed(s, term)
			waitShown(s, target)
		})
	}
}

func TestARemovalInitLuaRefusesShowsItsReason(t *testing.T) {
	t.Parallel()
	s, term := world(t)
	s.WriteConfig(`on("session.removing", function(ev)
  if ev.session.name == "gamma" then return false, "gamma is precious" end
end, { mode = "blocking" })`)
	pick(term)
	term.Type("gamma")
	term.Press("Escape")
	term.Type("x")
	term.Type("x")
	term.Expect("gamma is precious")
	if err := s.Command("tmux", "has-session", "-t", "=gamma").Run(); err != nil {
		t.Fatal("gamma was removed")
	}
}

// repoWorld is world with a repo app under ~/code, trusted, which init.lua's
// repos offers.
func repoWorld(t *testing.T) (*sandbox.Sandbox, *tui.Terminal, string) {
	t.Helper()
	s, term := world(t)
	home, err := filepath.EvalSymlinks(s.Home)
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(home, "code", "app")
	for _, args := range [][]string{
		{"init", "-q", "-b", "main", root},
		{"-C", root, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-q", "--allow-empty", "-m", "first"},
	} {
		if output, err := s.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, output)
		}
	}
	if err := os.WriteFile(filepath.Join(root, ".muxsy.lua"), []byte("return {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if result := s.Muxsy("repo", "trust", "--yes", root); result.Code != 0 {
		t.Fatalf("trust: %s", result.Stderr)
	}
	s.WriteConfig(`repos = { roots = { "~/code" } }`)
	s.Eventually(10*time.Second, func() (bool, string) {
		listed := s.Muxsy("repo", "list")
		return strings.Contains(listed.Stdout, root), "repo list: " + listed.Stdout + listed.Stderr
	})
	return s, term, root
}

// shownPath is the directory of the pane the terminal's client shows.
func shownPath(s *sandbox.Sandbox) string {
	return s.Tmux("display-message", "-p", "-t", shown(s), "#{pane_current_path}")
}

// openForm opens the create form, which starts on the prompt; Escape leaves
// the filter for normal mode first.
func openForm(term *tui.Terminal) {
	term.Press("Escape")
	term.Type("c")
	term.Expect("New session")
	term.Expect("Prompt")
}

func TestCreateFromInbox(t *testing.T) {
	t.Parallel()
	s, term := world(t)
	pick(term)
	term.Press("Escape")
	term.Type("I")
	term.Expect("Nothing needs you")
	term.Type("/ccc")
	term.Expect("No agents match")
	term.Press("Escape")
	term.Type("c")
	term.Expect("New session")
	term.Press("Escape")
	term.Expect("NORMAL  / ccc")
	term.Type("c")
	term.Expect("New session")
	term.Press("Shift+Tab")
	term.Type("delta")
	term.Expect("delta")
	term.Press("Enter")
	closed(s, term)
	waitShown(s, "delta")
}

func TestCreatingASessionInTheHomeDirectorySwitchesToIt(t *testing.T) {
	t.Parallel()
	s, term := world(t)
	pick(term)
	openForm(term)
	// From the prompt, back to the name of the home session.
	term.Press("Shift+Tab")
	term.Type("delta")
	term.Expect("delta")
	term.Press("Enter")
	closed(s, term)
	waitShown(s, "delta")
	if home, _ := filepath.EvalSymlinks(s.Home); shownPath(s) != home {
		t.Fatalf("delta starts in %s, not %s", shownPath(s), home)
	}
}

// chooseApp moves the form from the prompt to the repo field and picks app,
// once the host's repos have arrived.
func chooseApp(term *tui.Terminal) {
	term.Press("Shift+Tab", "Shift+Tab")
	term.Expect(" app ")
	term.Type("a")
	term.Expect("Open as")
}

func TestCreatingASessionInARepoRootNamesItAfterTheRepo(t *testing.T) {
	t.Parallel()
	s, term, root := repoWorld(t)
	pick(term)
	openForm(term)
	chooseApp(term)
	term.Press("Enter")
	closed(s, term)
	waitShown(s, "app")
	if got := shownPath(s); got != root {
		t.Fatalf("app starts in %s, not %s", got, root)
	}
}

func TestCreatingASessionInANewWorktreeMakesTheWorktree(t *testing.T) {
	t.Parallel()
	s, term, _ := repoWorld(t)
	pick(term)
	openForm(term)
	chooseApp(term)
	term.Press("Tab", "Tab", "Right", "Tab")
	term.Expect("Name")
	term.Expect("branch name")
	term.Press("Enter")
	term.Expect("Type a worktree name")
	term.Type("feat")
	term.Press("Enter")
	closed(s, term)
	waitShown(s, "feat")
	listed, err := s.Client().WorktreeList(context.Background(), api.WorktreeListParams{Repo: "app"})
	if err != nil || len(listed.Worktrees) != 1 || listed.Worktrees[0].Line != "feat" || shownPath(s) != listed.Worktrees[0].Path {
		t.Fatalf("worktrees=%+v shown=%s err=%v", listed.Worktrees, shownPath(s), err)
	}
}

func TestAWorktreeNameWithASlashNamesItsBranchAndSession(t *testing.T) {
	t.Parallel()
	s, term, _ := repoWorld(t)
	pick(term)
	openForm(term)
	chooseApp(term)
	term.Press("Tab", "Tab", "Right", "Tab")
	term.Expect("branch name")
	term.Type("feat/x")
	term.Press("Enter")
	closed(s, term)
	waitShown(s, "feat-x")
	listed, err := s.Client().WorktreeList(context.Background(), api.WorktreeListParams{Repo: "app"})
	if err != nil || len(listed.Worktrees) != 1 || listed.Worktrees[0].Name != "feat-x" || listed.Worktrees[0].Line != "feat/x" {
		t.Fatalf("worktrees=%+v err=%v", listed.Worktrees, err)
	}
}

func TestNewFromBranchSwitchesToASessionInTheExistingCheckout(t *testing.T) {
	t.Parallel()
	s, term, root := repoWorld(t)
	if output, err := s.Command("git", "-C", root, "switch", "-q", "-c", "release/2.x").CombinedOutput(); err != nil {
		t.Fatalf("git switch: %v\n%s", err, output)
	}
	pick(term)
	openForm(term)
	chooseApp(term)
	term.Press("Tab", "Right", "Tab")
	term.Expect("branch name, e.g. release/2.x")
	term.Type("release/2.x")
	term.Press("Tab", "Tab")
	term.Type("inspect-release")
	term.Press("Enter")
	closed(s, term)
	waitShown(s, "inspect-release")
	if got := shownPath(s); got != root {
		t.Fatalf("session is in %s, not %s", got, root)
	}
}

func TestPickerShowsForkReviewInstructionsBeforeSwitching(t *testing.T) {
	t.Parallel()
	s, term, root := repoWorld(t)
	s.ForkReview(root)
	current := shown(s)
	pick(term)
	openForm(term)
	chooseApp(term)
	term.Press("Tab")
	term.Type("p")
	term.Press("Tab")
	term.Type("9")
	term.Press("Enter")
	term.Expect("comes from a fork")
	term.Expect("setup --files muxsy-pr-9")
	if got := shown(s); got != current {
		t.Fatalf("switched to %q before showing the review instructions", got)
	}
	term.Press("Enter")
	closed(s, term)
	waitShown(s, "app")
}

// A prompt starts init.lua's default agent in the new session, with the
// prompt as its first message.
func TestAPromptStartsTheDefaultAgentInTheNewSession(t *testing.T) {
	t.Parallel()
	s, term, root := repoWorld(t)
	s.WriteConfig(`repos = { roots = { "~/code" } }
default_agent = "pi"`)
	s.Eventually(10*time.Second, func() (bool, string) {
		kinds, err := s.Client().AgentKinds(context.Background(), api.AgentKindsParams{})
		return err == nil && kinds.Default == "pi", fmt.Sprintf("kinds=%+v err=%v", kinds, err)
	})
	pick(term)
	openForm(term)
	chooseApp(term)
	// Past start, open as and name, to the prompt.
	term.Press("Tab", "Tab", "Tab", "Tab")
	term.Type("say hello")
	term.Expect("Agent")
	term.Expect("Creates a session running pi")
	term.Press("Tab", "Tab")
	term.Type("anthropic/claude-e2e")
	term.Press("Tab")
	term.Type("h")
	term.Press("Enter")
	closed(s, term)
	waitShown(s, "app")
	s.ExpectPiTuning("anthropic/claude-e2e", "high")
	if got := shownPath(s); got != root {
		t.Fatalf("app starts in %s, not %s", got, root)
	}
	var started string
	s.Eventually(10*time.Second, func() (bool, string) {
		list, err := s.Client().ListSessions(context.Background())
		if err != nil {
			return false, err.Error()
		}
		for _, agent := range list.Agents {
			for _, window := range session(t, s, "app").Windows {
				for _, pane := range window.Panes {
					if agent.Kind == "pi" && agent.Pane == pane.ID {
						started = agent.ID
						return true, ""
					}
				}
			}
		}
		return false, fmt.Sprintf("agents=%+v", list.Agents)
	})
	// The fake agent answers its first message with "ok: " and the message.
	s.Eventually(20*time.Second, func() (bool, string) {
		reply := s.Muxsy("agent", "read", "--last-reply", started)
		return strings.TrimSpace(reply.Stdout) == "ok: say hello", "last reply: " + reply.Stdout + reply.Stderr
	})
}

func TestASessionsAlertShowsInThePicker(t *testing.T) {
	t.Parallel()
	s, term := world(t)
	if result := s.Muxsy("session", "set", "beta", "alert", "tests failed"); result.Code != 0 {
		t.Fatalf("set alert: %s", result.Stderr)
	}
	pick(term)
	term.Type("beta")
	term.Expect("tests failed")
}

// tag is the quick-jump tag on the row of the session called name.
func tag(t *testing.T, term *tui.Terminal, name string) string {
	t.Helper()
	for _, line := range strings.Split(term.Screen(), "\n") {
		fields := strings.Fields(strings.Trim(line, "│ "))
		for index, field := range fields {
			if field == name && index > 0 {
				return fields[index-1]
			}
		}
	}
	t.Fatalf("no row for %s:\n%s", name, term.Screen())
	return ""
}

func TestASessionKeepsItsTagFromOneLaunchToTheNext(t *testing.T) {
	t.Parallel()
	s, term := world(t)
	pick(term)
	before := map[string]string{}
	for _, name := range []string{"alpha", "beta", "gamma"} {
		before[name] = tag(t, term, name)
	}
	term.Press("Escape")
	term.Type("q")
	closed(s, term)
	// A new session, attached last, sorts first next time.
	s.NewSession("delta")
	pick(term)
	term.Expect("delta")
	for name, want := range before {
		if got := tag(t, term, name); got != want {
			t.Errorf("%s was tagged %s, now %s", name, want, got)
		}
	}
	if tag(t, term, "delta") == "" {
		t.Error(fmt.Sprint("delta has no tag:\n", term.Screen()))
	}
}

// The picker shows each session's agents' states, live: working, then done.
func TestThePickerShowsItsSessionsAgentsAsTheyWork(t *testing.T) {
	t.Parallel()
	s, term := world(t)
	if result := s.Muxsy("agent", "spawn", "--name", "agent", "claude", "think it over [slow 4s]"); result.Code != 0 {
		t.Fatalf("spawn: %s", result.Stderr)
	}
	pick(term)
	term.Type("agent")
	term.Expect("🤖")
	term.Expect("✅")
}

// Tab lists a session's windows under it, and Enter on one shows it.
func TestAWindowRowSwitchesToThatWindow(t *testing.T) {
	t.Parallel()
	s, term := world(t)
	s.Tmux("new-window", "-d", "-t", "beta:", "-n", "logs")
	pick(term)
	term.Type("beta")
	term.Expect("beta ▸2")
	term.Press("Escape", "Tab")
	term.Expect("└─ 1:logs")
	term.Press("Down", "Down", "Enter")
	closed(s, term)
	waitShown(s, "beta")
	if window := s.Tmux("display-message", "-p", "-t", "beta:", "#{window_name}"); window != "logs" {
		t.Fatalf("beta shows window %q", window)
	}
}

func TestRefreshingAndOpeningTheSelectedReview(t *testing.T) {
	t.Parallel()
	s, term, root := repoWorld(t)
	s.ReviewSession(root)
	pick(term)
	term.Type("review")
	term.Expect("#17 Review checkout")
	term.Press("Escape")
	term.Expect("NORMAL")
	term.Type("M")
	term.Expect("Project and review refreshed")
	gh := filepath.Join(s.Bin, "gh")
	script, err := os.ReadFile(gh)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(gh, []byte(strings.ReplaceAll(string(script), "Review checkout", "Updated elsewhere")), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Client().RefreshMetadata(t.Context()); err != nil {
		t.Fatal(err)
	}
	term.Expect("#17 Updated elsewhere")
	term.Type("o")
	term.Expect("Opened the review")
	if opened := s.OpenedPage(); opened != "https://github.com/example/app/pull/17" {
		t.Fatalf("the browser was given %q", opened)
	}
}

// The preview shows the selected session's terminal, and Ctrl-T its agent's
// last reply alone.
func TestThePreviewShowsTheTerminalOrTheAgentsReply(t *testing.T) {
	t.Parallel()
	s, term := world(t)
	if result := s.Muxsy("agent", "spawn", "--name", "agent", "claude", "say hello"); result.Code != 0 {
		t.Fatalf("spawn: %s", result.Stderr)
	}
	s.Eventually(20*time.Second, func() (bool, string) {
		reply := s.Muxsy("agent", "read", "--last-reply", "agent")
		return strings.TrimSpace(reply.Stdout) == "ok: say hello", "last reply: " + reply.Stdout + reply.Stderr
	})
	pick(term)
	term.Type("agent")
	term.Expect("agent › claude finished")
	term.Expect("· terminal")
	term.Expect("-- INSERT --")
	term.Expect("ok: say hello")
	term.Press("Escape")
	term.Type("t")
	term.Expect("· conversation")
	term.ExpectGone("-- INSERT --")
	term.Expect("ok: say hello")
	// Both turns, with the work of the second as one line.
	if result := s.Muxsy("agent", "send", "agent", "[shell echo looked] and the docs?"); result.Code != 0 {
		t.Fatalf("send: %s", result.Stderr)
	}
	term.Expect("ok: and the docs? (shell: looked)")
	term.Expect("[shell echo looked] and the docs?")
	term.Expect("· 1 step")
	term.Expect("ok: say hello")
}

// The preview names who started an agent and its labels, so a person sees
// which job it belongs to (ADR 0038).
func TestThePreviewShowsAnAgentsLabels(t *testing.T) {
	t.Parallel()
	s, term := world(t)
	if result := s.Muxsy("agent", "spawn", "--name", "agent", "--label", "job=explore-7", "claude", "say hello"); result.Code != 0 {
		t.Fatalf("spawn: %s", result.Stderr)
	}
	s.Eventually(20*time.Second, func() (bool, string) {
		reply := s.Muxsy("agent", "read", "--last-reply", "agent")
		return strings.TrimSpace(reply.Stdout) == "ok: say hello", "last reply: " + reply.Stdout + reply.Stderr
	})
	pick(term)
	term.Type("agent")
	term.Expect("agent › claude finished")
	term.Expect("claude-fake · effort medium")
	term.Expect("last turn ")
	term.Expect("· job=explore-7 · terminal")
}

func TestThePickerUsesTheChosenThemeInItsHeaderAndMarkdown(t *testing.T) {
	type ink struct{ rgb, indexed string }
	for _, test := range []struct {
		name, preference string
		header, code     ink
	}{
		{
			name:   "Dragon by default",
			header: ink{rgb: "#c4a7e7", indexed: "182"},
			code:   ink{rgb: "#a3d4d5", indexed: "152"},
		},
		{name: "Mocha by request", preference: `theme = "catppuccin-mocha",`,
			header: ink{rgb: "#89b4fa", indexed: "111"}, code: ink{rgb: "#cba6f7", indexed: "183"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			s := sandbox.New(t)
			s.WriteConfig(`ui_config = { picker = { ` + test.preference + ` preview = true, preview_text = "agent" } }`)
			s.NewSession("alpha")
			s.Tmux("bind-key", "f", "display-popup", "-E", "muxsy tui")
			if result := s.Muxsy("agent", "spawn", "--name", "agent", "claude", "run `check-color`"); result.Code != 0 {
				t.Fatalf("spawn: %s", result.Stderr)
			}
			term := tui.Attach(t, s, "alpha")
			pick(term)
			term.Type("agent")
			term.Expect("· conversation")
			term.ExpectForeground("muxsy", test.header.rgb, test.header.indexed)
			term.ExpectForeground("check-color", test.code.rgb, test.code.indexed)
		})
	}
}

// r types a reply to the selected session's agent, which answers it while
// the picker stays open.
func TestAReplyFromThePickerReachesTheAgent(t *testing.T) {
	t.Parallel()
	s, term := world(t)
	if result := s.Muxsy("agent", "spawn", "--name", "agent", "claude", "say hello"); result.Code != 0 {
		t.Fatalf("spawn: %s", result.Stderr)
	}
	s.Eventually(20*time.Second, func() (bool, string) {
		reply := s.Muxsy("agent", "read", "--last-reply", "agent")
		return strings.TrimSpace(reply.Stdout) == "ok: say hello", "last reply: " + reply.Stdout + reply.Stderr
	})
	pick(term)
	term.Type("agent")
	term.Expect("agent › claude finished")
	term.Expect("· terminal")
	term.Press("Escape")
	term.Type("r")
	term.Expect("Reply to claude in agent:")
	term.Type("and again")
	term.Press("Enter")
	term.Expect("Sent to claude in agent")
	term.Type("t")
	term.Expect("ok: and again")
	term.Expect(header)
}

// ? opens the help in normal mode, and Escape closes the help, not the
// picker.
func TestQuestionMarkOpensTheHelp(t *testing.T) {
	t.Parallel()
	_, term := world(t)
	pick(term)
	term.Press("Escape")
	term.Type("?")
	term.Expect("every session's windows")
	term.Press("Escape")
	term.ExpectGone("every session's windows")
	term.Expect(header)
}

func TestTheAutomationsShowSourcesAndLaunchSettings(t *testing.T) {
	t.Parallel()
	s := sandbox.New(t)
	s.WriteConfig(`automations = {
		["config-rule"] = {
			host = muxsy_host, schedule = { every = "1h" }, prompt = "check in",
			target = { new = "review-{date}", kind = "claude", model = "sonnet", effort = "high",
				dir = "~/code/app", worktree = "review-{date}", profile = "review" },
			close_after = "10m",
		},
	}`)
	s.NewSession("alpha")
	if result := s.Muxsy("automation", "add", "--name", "runtime-rule", "--every", "1h", "--session", "alpha", "check in"); result.Code != 0 {
		t.Fatalf("add runtime rule: %s", result.Stderr)
	}
	s.Tmux("bind-key", "f", "display-popup", "-E", "muxsy tui automations")
	term := tui.Attach(t, s, "alpha")
	pick(term)
	term.Expect("SOURCE")
	term.Expect("config-rule")
	term.Expect("runtime-rule")
	screen := term.Screen()
	for _, row := range []struct{ name, source string }{
		{name: "config-rule", source: "Config"},
		{name: "runtime-rule", source: "Runtime"},
	} {
		found := false
		for line := range strings.SplitSeq(screen, "\n") {
			if strings.Contains(line, row.name) && strings.Contains(line, " "+row.source+" ") {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("missing %s on the %s row:\n%s", row.source, row.name, screen)
		}
	}

	term.Expect("config-rule · definition")
	term.Expect("sonnet")
	detail := strings.Join(strings.Fields(term.Screen()), " ")
	for _, want := range []string{
		"Source Config", "Target New session: review-{date}", "Agent claude", "Model sonnet",
		"Effort high", "Directory ~/code/app", "Worktree review-{date}", "Profile review", "Closes 10m0s after its agent finishes",
	} {
		if !strings.Contains(detail, want) {
			t.Errorf("missing %q from the definition:\n%s", want, detail)
		}
	}

	term.Press("Down")
	term.Expect("runtime-rule · definition")
	term.Expect("Requires an existing agent")
	if detail := strings.Join(strings.Fields(term.Screen()), " "); !strings.Contains(detail, "Source Runtime") {
		t.Fatalf("runtime definition is missing its source:\n%s", detail)
	}
}

func TestAutomationHistoryMeasuresAgentWork(t *testing.T) {
	t.Parallel()
	s, term := world(t)
	if result := s.Muxsy("automation", "add", "--name", "report", "--every", "1h", "--session", "report", "--dir", "~", "--kind", "pi", "measure me"); result.Code != 0 {
		t.Fatal(result.Stderr)
	}
	pick(term)
	term.Press("Escape")
	term.Type("a")
	term.Expect("prompts report")
	term.Type("r")
	term.Expect("120 tokens (100 in, 20 out)")
	term.Expect("Tokens")
	term.Expect("120 │")
	term.Type("r")
	term.Expect("2/2")
	term.Press("Left")
	term.Expect("1/2")
	term.Expect("120 tokens (100 in, 20 out)")
	term.Type("w")
	term.Expect("report · work")
	term.Press("PageDown")
	term.Expect("agent finished")
	term.Expect("result not reported")
}

// a shows the automations: Space pauses one, one added meanwhile appears
// from the daemon's notice, and x twice removes one.
func TestTheAutomationsScreenManagesAutomations(t *testing.T) {
	t.Parallel()
	s, term := world(t)
	add := func(name string) {
		t.Helper()
		if result := s.Muxsy("automation", "add", "--name", name, "--every", "1h", "--session", "alpha", "check in"); result.Code != 0 {
			t.Fatalf("add %s: %s", name, result.Stderr)
		}
	}
	add("nudge")
	pick(term)
	term.Press("Escape")
	term.Type("a")
	term.Expect("AUTOMATIONS")
	term.Expect("THIS HOST")
	term.Expect("every 1h")
	term.Expect("prompts alpha")
	term.Type(" ")
	term.Expect("Paused")
	if list := s.Muxsy("automation", "list"); !strings.Contains(list.Stdout, "paused (user)") {
		t.Fatalf("the pause did not reach the daemon:\n%s", list.Stdout)
	}
	term.Type(" ")
	term.Expect("Resumed")
	term.Type("r")
	term.Expect("max ")
	term.Type("t")
	term.Expect("manual")
	term.Type("t")
	term.Expect("prompts alpha")
	add("later")
	term.Expect("later")
	term.Type("x")
	term.Expect("will not run again")
	term.Type("x")
	term.Expect("Removed")
	if list := s.Muxsy("automation", "list"); strings.Count(list.Stdout, "\n") != 1 {
		t.Fatalf("after removing one of two:\n%s", list.Stdout)
	}
	term.Type("I")
	term.Expect("muxsy · Inbox")
	term.Type("a")
	term.Expect("AUTOMATIONS")
	term.Type("P")
	term.ExpectGone("AUTOMATIONS")
	term.Expect("alpha")
}

// spawnWaiting starts claude in session name on prompt and waits until it
// waits on someone in state.
func spawnWaiting(t *testing.T, s *sandbox.Sandbox, name, prompt string, state api.AgentState) {
	t.Helper()
	if result := s.Muxsy("agent", "spawn", "--name", name, "claude", prompt); result.Code != 0 {
		t.Fatalf("spawn: %s", result.Stderr)
	}
	s.Eventually(40*time.Second, func() (bool, string) {
		list, err := s.Client().ListSessions(context.Background())
		if err != nil {
			return false, err.Error()
		}
		for _, agent := range list.Agents {
			if agent.State == state {
				return true, ""
			}
		}
		return false, fmt.Sprintf("agents: %+v", list.Agents)
	})
}

// lastReply waits until the agent in session name last replied want.
func lastReply(t *testing.T, s *sandbox.Sandbox, name, want string) {
	t.Helper()
	s.Eventually(20*time.Second, func() (bool, string) {
		reply := s.Muxsy("agent", "read", "--last-reply", name)
		return strings.TrimSpace(reply.Stdout) == want, "last reply: " + reply.Stdout + reply.Stderr
	})
}

// r on an agent that asks a question shows its screen, and every key goes
// to the agent, each on the screen the last left, until it stops waiting;
// the picker stays open.
func TestAQuestionIsAnsweredFromThePicker(t *testing.T) {
	t.Parallel()
	s, term := world(t)
	spawnWaiting(t, s, "asker", "pick a file [question]", api.AgentAwaitingInput)
	pick(term)
	term.Type("asker")
	term.Expect("💬")
	term.Press("Escape")
	term.Type("r")
	term.Expect("answering asker › claude asking a question")
	term.Expect("❯ 1. probe.txt")
	term.Expect("^] stop answering")
	term.Press("Down")
	term.Expect("❯ 2. other.txt")
	term.Press("Enter")
	term.Expect("no longer waits; stopped answering")
	lastReply(t, s, "asker", "ok: pick a file (chose other.txt)")
	term.Expect(header)
}

func TestTheInboxAnswersAQuestionInAShortPopup(t *testing.T) {
	t.Parallel()
	s, term := world(t)
	spawnWaiting(t, s, "asker", "pick a file [question]", api.AgentAwaitingInput)
	s.Tmux("new-window", "-t", "asker")
	s.Tmux("bind-key", "f", "display-popup", "-w", "78", "-h", "12", "-E", "muxsy tui inbox")
	pick(term)
	term.Expect("NEEDS YOU (1)")
	term.Expect("asking a question")
	term.Type("r")
	term.Expect("stop answering")
	term.Expect("2. other.txt")
	term.Press("Ctrl+u")
	term.Expect("Which file should I use?")
	term.Expect("newer")
	term.Press("Down")
	term.ExpectGone("newer")
	term.Expect("❯ 2. other.txt")
	term.Press("Enter")
	lastReply(t, s, "asker", "ok: pick a file (chose other.txt)")
	term.Expect("muxsy · Inbox")
	term.Expect("UNREAD (1)")
	waitShown(s, "alpha")
}

// A dialog nothing reports shows as a blocked agent, which r answers too;
// Ctrl-] stops answering, and keys are the picker's again.
func TestABlockedAgentIsAnsweredFromThePicker(t *testing.T) {
	t.Parallel()
	s, term := world(t)
	spawnWaiting(t, s, "deployer", "deploy it [dialog]", api.AgentBlocked)
	pick(term)
	term.Type("deployer")
	term.Expect("⏸")
	term.Press("Escape")
	term.Type("r")
	term.Expect("answering deployer › claude waiting on something on its screen")
	term.Press("Ctrl+]")
	term.Expect("Stopped answering")
	term.Type("r")
	term.Expect("❯ 1. staging")
	term.Press("Down", "Enter")
	lastReply(t, s, "deployer", "ok: deploy it (chose production)")
	term.Expect(header)
}

func TestInboxBulkMarksOnlyMatchingResults(t *testing.T) {
	t.Parallel()
	s, term := world(t)
	for name, prompt := range map[string]string{
		"batch-ask": "approve [ask]", "batch-done": "ready", "batch-failed": "check [fail]", "outside": "later",
	} {
		if result := s.Muxsy("agent", "spawn", "--name", name, "claude", prompt); result.Code != 0 {
			t.Fatalf("spawn %s: %s", name, result.Stderr)
		}
	}
	pick(term)
	term.Press("Escape")
	term.Type("I")
	term.Expect("UNREAD (2)")
	term.Expect("NEEDS YOU (2)")
	term.Type("/batch")
	term.Press("Enter")
	term.Expect("UNREAD (1)")
	term.Type("E")
	term.Expect("Marked seen: 2")
	term.Expect("IDLE (2)")
	term.Expect("NEEDS YOU (1)")
	term.Type("D")
	term.Expect("Settled: 2")
	term.Expect("2 snoozed or settled folded away")
	term.Expect("waiting for approval")
	term.Type("/")
	term.Press("Backspace", "Backspace", "Backspace", "Backspace", "Backspace", "Enter")
	term.Expect("outside")
	term.Expect("UNREAD (1)")
}

func TestTheInboxRemembersCategoryGrouping(t *testing.T) {
	t.Parallel()
	s, term := world(t)
	s.Tmux("bind-key", "f", "display-popup", "-E", "muxsy tui inbox")
	pick(term)
	term.Expect("Nothing needs you")
	term.Type("b")
	s.Eventually(5*time.Second, func() (bool, string) {
		settings, err := s.Client().UIGet(t.Context(), "picker")
		return err == nil && settings["inbox_group"] == "category", "waiting for category grouping to be saved"
	})
	term.Type("q")
	closed(s, term)

	spawnWaiting(t, s, "needs-review", "pick a file [question]", api.AgentAwaitingInput)
	if err := s.Client().SetSession(t.Context(), api.SessionSetParams{
		Session: "needs-review", Setting: api.SettingCategory, Value: "Review",
	}); err != nil {
		t.Fatal(err)
	}
	pick(term)
	term.Expect("NEEDS YOU (1)")
	term.Expect("   Review")
	term.Expect("needs-review")
	term.Type("b")
	term.ExpectGone("   Review")
}

// Capital I shows the inbox: the agent that asks first, then the one that
// finished. Enter leaves the inbox open, marking seen moves the finished
// one to idle, and S switches to the selected agent's session.
func TestTheInboxListsWhatNeedsYouAndOpensIt(t *testing.T) {
	t.Parallel()
	s, term := world(t)
	if result := s.Muxsy("agent", "spawn", "--name", "needs", "claude", "write the file [ask]"); result.Code != 0 {
		t.Fatalf("spawn: %s", result.Stderr)
	}
	if result := s.Muxsy("agent", "spawn", "--name", "done", "claude", "say hello"); result.Code != 0 {
		t.Fatalf("spawn: %s", result.Stderr)
	}
	status := func(session string) api.AttentionStatus {
		list, err := s.Client().ListSessions(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range list.All {
			if row.Name != session {
				continue
			}
			for _, agent := range list.Agents {
				for _, window := range row.Windows {
					for _, pane := range window.Panes {
						if agent.Pane == pane.ID && agent.Attention != nil {
							return agent.Attention.Status
						}
					}
				}
			}
		}
		return ""
	}
	s.Eventually(30*time.Second, func() (bool, string) {
		return status("needs") == api.AttentionNeedsYou && status("done") == api.AttentionUnread, "needs is " + string(status("needs")) + ", done is " + string(status("done"))
	})

	pick(term)
	term.Press("Escape")
	term.Type("I")
	term.Expect("muxsy · Inbox")
	term.Expect("NEEDS YOU (1)")
	term.Expect("UNREAD (1)")
	term.Expect("waiting for approval")
	term.Expect("finished")
	term.Type("P")
	term.ExpectGone("muxsy · Inbox")
	term.Expect("NORMAL")
	term.Type("I")
	term.Expect("muxsy · Inbox")

	term.Expect("S switch")
	term.Type("/NDS")
	term.ExpectGone("UNREAD (1)")
	term.Expect("NEEDS YOU (1)")
	term.Press("Enter")
	term.Expect("NORMAL  / NDS")
	term.Type("/")
	term.Press("Backspace", "Backspace", "Backspace", "Escape")
	term.Expect("UNREAD (1)")
	term.Press("Enter")
	// The selection starts on what needs you; j moves to the finished one.
	term.Type("j")
	term.Type("e")
	term.Expect("Marked seen")
	s.Eventually(10*time.Second, func() (bool, string) { return status("done") == api.AttentionIdle, "done is " + string(status("done")) })
	term.Expect("IDLE (1)")
	term.Type("p")
	term.Expect("Pinned")
	term.Expect("PINNED (1)")
	term.Type("p")
	term.Expect("Unpinned")
	term.ExpectGone("📌")
	term.Type("z")
	term.Expect("folded away")
	term.Type("H")
	term.Expect("SNOOZED (1)")
	term.Type("G")
	term.Type("z")
	term.Expect("IDLE (1)")
	term.Type("d")
	term.Expect("SETTLED (1)")
	term.Type("d")
	term.Expect("IDLE (1)")

	waitShown(s, "alpha")
	term.Type("k")
	term.Type("S")
	closed(s, term)
	waitShown(s, "needs")
}
