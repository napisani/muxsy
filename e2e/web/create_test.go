package web_test

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mxschmitt/playwright-go"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/e2e/browser"
	"github.com/napisani/muxsy/e2e/remote"
	"github.com/napisani/muxsy/e2e/sandbox"
)

// openForm opens the new-session form from Sessions.
func openForm(t *testing.T, s *sandbox.Sandbox) *browser.Page {
	t.Helper()
	page := browser.Open(t, s, browser.Desktop, "#/sessions")
	page.Click(playwright.AriaRoleLink, "New session")
	page.ExpectRoute("#/new")
	page.ExpectVisible(page.Role(playwright.AriaRoleHeading, "New session"), "the form")
	return page
}

// created waits until the page opens the session called name.
func created(t *testing.T, s *sandbox.Sandbox, page *browser.Page, name string) {
	t.Helper()
	page.ExpectRoute(sessionRoute(t, s, name))
	page.ExpectVisible(page.Role(playwright.AriaRoleHeading, name), name+"'s panel")
}

func TestCreateFromInbox(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	page := browser.Open(t, s, browser.Phone, "#/inbox")
	page.Expect("Nothing needs you")
	page.Click(playwright.AriaRoleLink, "New session")
	page.ExpectVisible(page.Role(playwright.AriaRoleHeading, "New session"), "the form")
	page.Click(playwright.AriaRoleLink, "Cancel")
	page.ExpectRoute("#/inbox")
	page.Click(playwright.AriaRoleLink, "New session")
	page.Fill("Name", "delta")
	skip := page.Locator("a[href='#main']")
	if err := skip.Focus(); err != nil {
		t.Fatal(err)
	}
	page.Press("Enter")
	if err := playwright.NewPlaywrightAssertions(5000).Locator(page.Locator("main")).ToBeFocused(); err != nil {
		t.Fatal(err)
	}
	page.Click(playwright.AriaRoleButton, "Create and open")
	created(t, s, page, "delta")
}

func TestCreatingASessionInTheHomeDirectoryOpensIt(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	page := openForm(t, s)
	page.Click(playwright.AriaRoleButton, "Create and open")
	page.Expect("Type a session name.")
	expect := playwright.NewPlaywrightAssertions(5000)
	if err := expect.Locator(page.Role(playwright.AriaRoleTextbox, "Name")).ToBeFocused(); err != nil {
		t.Fatal(err)
	}
	page.Fill("Name", "delta")
	page.Click(playwright.AriaRoleButton, "Create and open")
	created(t, s, page, "delta")
	if home, _ := filepath.EvalSymlinks(s.Home); paneDir(s, "delta") != home {
		t.Fatalf("delta starts in %s, not %s", paneDir(s, "delta"), home)
	}
}

func TestBrowserCreatesOnlyOnTheSelectedHost(t *testing.T) {
	s := world(t, `hosts = { remote = "remote" }`)
	peer := remote.Start(t, s, "remote")
	peer.Run("tmux -L default new-session -d -s db")
	page := openForm(t, s)
	page.ExpectIn(page.Role(playwright.AriaRoleCombobox, "Host"), "remote", "the available hosts")
	page.Choose("Host", "remote")
	page.Fill("Name", "made-there")
	page.Click(playwright.AriaRoleButton, "Create and open")
	created(t, s, page, "made-there")
	if got := session(t, s, "made-there"); got.Host != "remote" {
		t.Fatalf("created session on %q", got.Host)
	}
	peer.Run("tmux -L default has-session -t =made-there")
	if s.Command("tmux", "has-session", "-t", "=made-there").Run() == nil {
		t.Fatal("remote create also created a local session")
	}
}

// One pairing reaches a linked host's panes: the page streams them through the
// daemon that serves it.
func TestAnotherHostsPaneStreamsAndTakesKeysOnTheSamePage(t *testing.T) {
	s := world(t, `hosts = { remote = "remote" }`)
	peer := remote.Start(t, s, "remote")
	peer.Run("tmux -L default new-session -d -s db")
	page := browser.Open(t, s, browser.Phone, sessionRoute(t, s, "db"))
	terminal := page.Role(playwright.AriaRoleRegion, "db's terminal")
	page.Expect("Live · select Type to use the pane")
	page.ExpectGone("Read-only.")
	if err := terminal.Click(); err != nil {
		t.Fatal(err)
	}
	page.Expect("Typing into the pane")
	page.Type("echo typed-from-the-web")
	page.Press("Enter")
	page.ExpectIn(terminal, "typed-from-the-web", "db's terminal")
	s.Eventually(10*time.Second, func() (bool, string) {
		screen := peer.Run("tmux -L default capture-pane -p -t =db:")
		return strings.Count(screen, "typed-from-the-web") >= 2, "db's screen on remote:\n" + screen
	})
	sized := func() string {
		return peer.Run("tmux -L default show-options -w -v -t =db: window-size")
	}
	s.Eventually(5*time.Second, func() (bool, string) {
		size := sized()
		return size == "manual", "while typing, db's window-size is " + size
	})
	page.Click(playwright.AriaRoleButton, "Stop typing")
	peer.Run("muxsy daemon stop")
	page.Expect("Reconnecting")
	page.Expect("Live · select Type to use the pane")
	if err := terminal.Click(); err != nil {
		t.Fatal(err)
	}
	page.Type("echo typed-after-a-restart")
	page.Press("Enter")
	page.ExpectIn(terminal, "typed-after-a-restart", "db's terminal after its daemon restarted")

	page.Goto("#/sessions")
	s.Eventually(5*time.Second, func() (bool, string) {
		size := sized()
		return size != "manual", "after leaving the page, db's window-size is " + size
	})
}

// chooseApp picks the repo app once the host's repos have arrived.
func chooseApp(t *testing.T, page *browser.Page) {
	t.Helper()
	page.Expect("A repo opens in its own session")
	page.ExpectIn(page.Playwright().GetByLabel("Where"), "app", "the repos")
	page.Choose("Where", "app")
	page.Expect("Open as")
}

func TestCreatingASessionInARepoRootNamesItAfterTheRepo(t *testing.T) {
	t.Parallel()
	s, root := repoWorld(t, "")
	page := openForm(t, s)
	chooseApp(t, page)
	page.Click(playwright.AriaRoleButton, "Create and open")
	created(t, s, page, "app")
	if got := paneDir(s, "app"); got != root {
		t.Fatalf("app starts in %s, not %s", got, root)
	}
}

func TestCreatingASessionInANewWorktreeMakesTheWorktree(t *testing.T) {
	t.Parallel()
	s, _ := repoWorld(t, "")
	page := openForm(t, s)
	chooseApp(t, page)
	if err := page.Playwright().GetByLabel("New worktree").Check(); err != nil {
		t.Fatal(err)
	}
	page.Click(playwright.AriaRoleButton, "Create and open")
	page.Expect("Type a worktree name.")
	page.Fill("Name", "feat")
	page.Click(playwright.AriaRoleButton, "Create and open")
	created(t, s, page, "feat")
	listed, err := s.Client().WorktreeList(context.Background(), api.WorktreeListParams{Repo: "app"})
	if err != nil || len(listed.Worktrees) != 1 || listed.Worktrees[0].Line != "feat" || paneDir(s, "feat") != listed.Worktrees[0].Path {
		t.Fatalf("worktrees=%+v pane in %s err=%v", listed.Worktrees, paneDir(s, "feat"), err)
	}
}

func TestAWorktreeNameWithASlashNamesItsBranchAndSession(t *testing.T) {
	t.Parallel()
	s, _ := repoWorld(t, "")
	page := openForm(t, s)
	chooseApp(t, page)
	if err := page.Playwright().GetByLabel("New worktree").Check(); err != nil {
		t.Fatal(err)
	}
	page.Expect("Use the branch name.")
	page.Fill("Name", "feat/x")
	page.Click(playwright.AriaRoleButton, "Create and open")
	created(t, s, page, "feat-x")
	listed, err := s.Client().WorktreeList(context.Background(), api.WorktreeListParams{Repo: "app"})
	if err != nil || len(listed.Worktrees) != 1 || listed.Worktrees[0].Name != "feat-x" || listed.Worktrees[0].Line != "feat/x" {
		t.Fatalf("worktrees=%+v err=%v", listed.Worktrees, err)
	}
}

func TestBrowserShowsHowToSetUpAForkPullRequest(t *testing.T) {
	t.Parallel()
	s, root := repoWorld(t, "")
	s.ForkPullRequest(root)
	page := openForm(t, s)
	chooseApp(t, page)
	page.Choose("Start from", "Pull request")
	page.Fill("Pull request", "9")
	page.Click(playwright.AriaRoleButton, "Create and open")
	created(t, s, page, "app")
	page.Expect("comes from a fork")
	page.Expect("setup --files muxsy-pr-9")
}

func TestMobileNewFromABranchMakesAnIndependentWorktree(t *testing.T) {
	t.Parallel()
	s, root := repoWorld(t, "")
	if output, err := s.Command("git", "-C", root, "branch", "release/2.x").CombinedOutput(); err != nil {
		t.Fatalf("git branch: %v\n%s", err, output)
	}
	page := browser.Open(t, s, browser.Phone, "#/new")
	chooseApp(t, page)
	page.Choose("Start from", "Branch")
	page.Fill("Branch", "release/2.x")
	if err := page.Playwright().GetByLabel("New worktree").Check(); err != nil {
		t.Fatal(err)
	}
	page.Fill("Name", "feature/from-release")
	page.Click(playwright.AriaRoleButton, "Create and open")
	created(t, s, page, "feature-from-release")
	page.Expect("Created worktree at")
	listed, err := s.Client().WorktreeList(t.Context(), api.WorktreeListParams{Repo: "app"})
	if err != nil || len(listed.Worktrees) != 1 || listed.Worktrees[0].Line != "feature/from-release" || listed.Worktrees[0].Base != "release/2.x" {
		t.Fatalf("worktrees=%+v, err=%v", listed.Worktrees, err)
	}
}

// A prompt starts init.lua's default agent in the new session, with the
// prompt as its first message.
func TestAPromptStartsTheDefaultAgentInTheNewSession(t *testing.T) {
	t.Parallel()
	s, root := repoWorld(t, `default_agent = "pi"`)
	s.Eventually(10*time.Second, func() (bool, string) {
		kinds, err := s.Client().AgentKinds(context.Background(), api.AgentKindsParams{})
		return err == nil && kinds.Default == "pi", fmt.Sprintf("kinds=%+v err=%v", kinds, err)
	})
	page := openForm(t, s)
	chooseApp(t, page)
	page.Fill("Prompt", "say hello")
	page.Choose("Agent", "devin-cloud")
	page.ExpectGone("Model")
	page.Choose("Agent", "devin")
	page.Fill("Model", "swe-2-1-low")
	page.Choose("Agent", "pi (default)")
	page.Fill("Model", "anthropic/claude-e2e")
	page.Choose("Effort", "high")
	page.ExpectIn(page.Playwright().GetByLabel("Agent", playwright.PageGetByLabelOptions{Exact: playwright.Bool(true)}), "pi (default)", "the agent choices")
	page.Click(playwright.AriaRoleButton, "Create and open")
	created(t, s, page, "app")
	if got := paneDir(s, "app"); got != root {
		t.Fatalf("app starts in %s, not %s", got, root)
	}
	s.Eventually(10*time.Second, func() (bool, string) {
		agent := agentOf(t, s, "app")
		return agent.Kind == "pi", fmt.Sprintf("app's agent is %+v", agent)
	})
	lastReply(t, s, "app", "ok: say hello")
	s.ExpectPiTuning("anthropic/claude-e2e", "high")
}

func TestWebRecoversAnUnsentPrompt(t *testing.T) {
	t.Parallel()
	s := sandbox.New(t)
	cfg, repair := s.FailLaunch("pi")
	s.WriteConfig(browser.Listen + cfg)
	s.NewSession("alpha")
	page := openForm(t, s)
	page.Fill("Name", "broken")
	page.Fill("Prompt", "try once")
	page.Click(playwright.AriaRoleButton, "Create and open")
	created(t, s, page, "broken")
	page.Expect("exited before reporting ready")
	page.Expect("Extension failed")
	repair()
	page.Click(playwright.AriaRoleButton, "Retry and send unsent prompt")
	lastReply(t, s, "broken", "ok: try once")
}

// Fork… on an agent starts a copy of its conversation in a new worktree off
// its line, and opens it.
func TestForkingAnAgentOpensTheCopy(t *testing.T) {
	t.Parallel()
	s, root := repoWorld(t, "")
	var source api.Spawned
	spawned := s.Muxsy("agent", "spawn", "--json", "--name", "work", "--dir", root, "claude", "hello")
	if spawned.Code != 0 || json.Unmarshal([]byte(spawned.Stdout), &source) != nil {
		t.Fatalf("spawn: %s%s", spawned.Stdout, spawned.Stderr)
	}
	if waited := s.Muxsy("agent", "wait", "--timeout", "30s", source.Send); waited.Code != 0 {
		t.Fatalf("the source's first turn: %s%s", waited.Stdout, waited.Stderr)
	}
	page := browser.Open(t, s, browser.Desktop, "#/inbox/"+source.Agent)
	page.Click(playwright.AriaRoleButton, "Session actions")
	if err := page.Link("Fork…").Click(); err != nil {
		t.Fatal(err)
	}
	page.ExpectRoute("#/fork/" + source.Agent)
	page.Fill("Name", "other-way")
	page.Fill("Model", "reviewer")
	page.Fill("Effort", "high")
	page.Click(playwright.AriaRoleButton, "Fork and open")
	created(t, s, page, "other-way")
	s.ExpectTuning("claude", "reviewer", "high")
	s.Eventually(20*time.Second, func() (bool, string) {
		agent := agentOf(t, s, "other-way")
		return agent.ID != "" && agent.ID != source.Agent, fmt.Sprintf("other-way's agent is %+v", agent)
	})
	if got := paneDir(s, "other-way"); got != root+"__worktrees/other-way" {
		t.Fatalf("the fork runs in %s", got)
	}
}
