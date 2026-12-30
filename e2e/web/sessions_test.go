package web_test

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/mxschmitt/playwright-go"

	"github.com/napisani/muxsy/e2e/browser"
	"github.com/napisani/muxsy/e2e/sandbox"
)

// A link muxsy web prints pairs the browser, which then lists the sessions.
func TestALinkFromMuxsyWebPairsTheBrowser(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	page := browser.Open(t, s, browser.Desktop, "#/sessions")
	for _, name := range []string{"alpha", "beta", "gamma"} {
		page.Expect(name)
	}
}

// Revoking the browser's pairing closes its connection, and the page asks
// for a new code.
func TestARevokedBrowserIsAskedToPairAgain(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	page := browser.Open(t, s, browser.Desktop, "#/sessions")
	page.Expect("alpha")
	if result := s.Muxsy("host", "revoke", "browser"); result.Code != 0 {
		t.Fatalf("revoke: %s", result.Stderr)
	}
	page.Expect("pairing was revoked")
}

// The filter narrows the list, and a row opens its session beside it.
func TestTheFilterNarrowsTheSessionsAndOneOpens(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	page := browser.Open(t, s, browser.Desktop, "#/sessions")
	page.Expect("beta")
	page.Fill("Search sessions", "GMA")
	page.ExpectGone("beta")
	if err := page.Link("gamma").Click(); err != nil {
		t.Fatal(err)
	}
	page.ExpectRoute(sessionRoute(t, s, "gamma"))
	page.ExpectVisible(page.Role(playwright.AriaRoleHeading, "gamma"), "gamma's panel")
}

func TestBrowserRestoresTheLostSessionWithoutASessionRow(t *testing.T) {
	t.Parallel()
	s := sandbox.New(t)
	s.WriteConfig(browser.Listen + `poll_interval = 1
on("session.listing", function(ev) return ev.session.name ~= "fresh" end)`)
	s.LoseSession("lost")
	page := browser.Open(t, s, browser.Phone, "#/sessions")
	page.Expect("0 sessions")
	page.ExpectGone("Restore workspace")
	page.Click(playwright.AriaRoleLink, "Settings")
	page.ExpectRoute("#/settings")
	page.Click(playwright.AriaRoleButton, "Restore missing sessions")
	page.Expect("local: restored 1, started 0, skipped 0 already live.")
	page.Click(playwright.AriaRoleLink, "Sessions")
	page.ExpectVisible(page.Link("lost"), "restored session")
	if got := s.Tmux("list-sessions", "-F", "#{session_name}"); got != "fresh\nlost" {
		t.Fatalf("sessions after restore: %q", got)
	}
}

func TestRestoreIsReachableWithoutASessionRow(t *testing.T) {
	t.Parallel()
	s := world(t, `on("session.listing", function() return false end)`)
	page := browser.Open(t, s, browser.Phone, "#/sessions")
	page.Expect("0 sessions")
	page.Click(playwright.AriaRoleLink, "Settings")
	page.Click(playwright.AriaRoleButton, "Restore missing sessions")
	page.Expect("no saved layout is pinned")
}

func TestRefreshingAndOpeningTheSelectedReview(t *testing.T) {
	t.Parallel()
	s, root := repoWorld(t, "poll_interval = 1")
	s.ReviewSession(root)
	if output, err := s.Command("git", "-C", root, "branch", "-m", "a-branch-with-a-name-long-enough-to-fill-a-phone").CombinedOutput(); err != nil {
		t.Fatalf("rename the branch: %v %s", err, output)
	}
	page := browser.Open(t, s, browser.Phone, "#/sessions")
	page.Click(playwright.AriaRoleButton, "Session view options")
	page.Click(playwright.AriaRoleButton, "Refresh all session metadata")
	page.Expect("Refreshed metadata for all sessions.")
	page.Goto("#/inbox")
	page.Click(playwright.AriaRoleButton, "Inbox actions")
	page.Click(playwright.AriaRoleButton, "Refresh all session metadata")
	page.Expect("Refreshed metadata for all sessions.")
	page.Goto(sessionRoute(t, s, "review"))
	chip := workChip(page)
	page.ExpectIn(chip, "#17", "the refreshed review")
	if err := playwright.NewPlaywrightAssertions(5000).Locator(chip).ToBeInViewport(playwright.LocatorAssertionsToBeInViewportOptions{Ratio: playwright.Float(1)}); err != nil {
		t.Fatalf("a phone cuts the chip off: %v", err)
	}
	if err := chip.Click(); err != nil {
		t.Fatal(err)
	}
	link := page.Role(playwright.AriaRoleLink, "Open pull request")
	if href, err := link.GetAttribute("href"); err != nil || href != "https://github.com/example/app/pull/17" {
		t.Fatalf("pull request href=%q err=%v", href, err)
	}
	if err := playwright.NewPlaywrightAssertions(5000).Locator(link).ToBeInViewport(playwright.LocatorAssertionsToBeInViewportOptions{Ratio: playwright.Float(1)}); err != nil {
		t.Fatalf("a phone cuts the panel off: %v", err)
	}
	page.Press("Escape")
	desktop := browser.Open(t, s, browser.Desktop, sessionRoute(t, s, "review"))
	heading := desktop.Role(playwright.AriaRoleHeading, "review")
	desktop.ExpectVisible(heading, "the session's name")
	if whole, err := heading.Evaluate(`name => name.scrollWidth <= name.clientWidth`, nil); err != nil || whole != true {
		t.Fatalf("the name is cut before the facts beside it: %v %v", whole, err)
	}
	page.Goto("#/sessions")
	page.Fill("Search sessions", "#17")
	page.ExpectVisible(page.Link("review"), "the session of pull request 17")
	page.ExpectGone("gamma")
}

// Going back to a terminal shown a moment ago shows it at once, up to date:
// its stream stayed open. The page keeps the last four.
func TestReturningToATerminalNeedsNoOpening(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	for _, name := range []string{"one", "two", "three"} {
		s.NewSession(name)
	}
	page := browser.Open(t, s, browser.Desktop, "#/sessions")
	open := func(name string) {
		t.Helper()
		page.Goto(sessionRoute(t, s, name))
		page.ExpectVisible(page.Role(playwright.AriaRoleRegion, name+"'s terminal"), name+"'s terminal")
		page.Expect("Live · select Type to use the pane")
	}
	opened := func(name string) int {
		pane := s.Tmux("display-message", "-p", "-t", "="+name+":", "#{pane_id}")
		return strings.Count(s.DaemonLog(), "msg=terminal.open pane="+pane+" ")
	}
	open("alpha")
	open("beta")
	s.Tmux("send-keys", "-t", "=alpha:", "echo printed-$((40+2))-while-away", "Enter")
	s.Eventually(5*time.Second, func() (bool, string) {
		screen := s.Tmux("capture-pane", "-p", "-t", "=alpha:")
		return strings.Contains(screen, "printed-42-while-away"), screen
	})
	open("alpha")
	page.ExpectIn(page.Role(playwright.AriaRoleRegion, "alpha's terminal"), "printed-42-while-away", "what alpha printed meanwhile")
	if n := opened("alpha"); n != 1 {
		t.Fatalf("alpha's terminal was opened %d times", n)
	}
	for _, name := range []string{"beta", "gamma", "one", "two", "three"} {
		open(name)
	}
	open("alpha")
	s.Eventually(5*time.Second, func() (bool, string) {
		return opened("alpha") == 2, fmt.Sprintf("alpha's terminal was opened %d times, though five were shown since", opened("alpha"))
	})
}

func TestOpeningASessionInTextIsReadyToType(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	spawn(t, s, "first", "one")
	spawn(t, s, "second", "two")
	lastReply(t, s, "second", "ok: two")
	page := browser.Open(t, s, browser.Desktop, sessionRoute(t, s, "first"))
	page.Click(playwright.AriaRoleButton, "Text")
	page.Goto("#/sessions")
	for _, name := range []string{"second", "first"} {
		if err := page.Link(name).Click(); err != nil {
			t.Fatal(err)
		}
		box := page.Role(playwright.AriaRoleTextbox, "Message claude")
		if err := playwright.NewPlaywrightAssertions(5000).Locator(box).ToBeFocused(); err != nil {
			t.Fatalf("opening %s: %v", name, err)
		}
		page.Type("typed in " + name)
		if err := playwright.NewPlaywrightAssertions(5000).Locator(box).ToHaveValue("typed in " + name); err != nil {
			t.Fatal(err)
		}
	}
	phone := browser.Open(t, s, browser.Phone, sessionRoute(t, s, "first"))
	box := phone.Role(playwright.AriaRoleTextbox, "Message claude")
	phone.ExpectVisible(box, "the message box")
	if focused, err := box.Evaluate("box => box === document.activeElement", nil); err != nil || focused != false {
		t.Fatalf("a phone opens no keyboard: focused=%v %v", focused, err)
	}
}

// categoryTab is the tab of the category called name.
func categoryTab(page *browser.Page, name string) playwright.Locator {
	return page.Playwright().GetByRole(*playwright.AriaRoleNavigation, playwright.PageGetByRoleOptions{Name: "Categories"}).
		GetByRole(*playwright.AriaRoleButton).Filter(playwright.LocatorFilterOptions{HasText: name}).First()
}

func TestASessionMovesToAnotherCategoryAndItsTab(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	page := browser.Open(t, s, browser.Desktop, sessionRoute(t, s, "beta"))
	page.Click(playwright.AriaRoleButton, "Session actions")
	page.Choose("Category", "Review")
	page.Expect("Moved beta to Review")
	s.Eventually(5*time.Second, func() (bool, string) {
		got := session(t, s, "beta").Category
		return got == "Review", "beta's category is " + got
	})
	page.Goto("#/sessions")
	page.Expect("gamma")
	page.ExpectGone("beta")
	if err := categoryTab(page, "Review").Click(); err != nil {
		t.Fatal(err)
	}
	page.Expect("beta")
	page.ExpectGone("gamma")
}

func TestRemovedCategoryKeepsItsSessions(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	if result := s.Muxsy("session", "set", "beta", "category", "Review"); result.Code != 0 {
		t.Fatal(result.Stderr)
	}
	page := browser.Open(t, s, browser.Desktop, "#/sessions")
	page.Expect("gamma")
	s.WriteConfig(browser.Listen + `categories = {"Active"}`)
	page.Expect("Uncategorized")
	page.ExpectGone("beta")
	if err := categoryTab(page, "Uncategorized").Click(); err != nil {
		t.Fatal(err)
	}
	page.Expect("beta [Review]")
	s.WriteConfig(browser.Listen + `categories = {"Active", "Review"}`)
	page.ExpectGone("Uncategorized")
	if err := categoryTab(page, "Review").Click(); err != nil {
		t.Fatal(err)
	}
	page.Expect("beta")
	if got := session(t, s, "beta").Category; got != "Review" {
		t.Fatalf("stored category %q", got)
	}
}

func TestTheSortOrderAndTabAreRememberedForTheNextLaunch(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	page := browser.Open(t, s, browser.Desktop, "#/sessions")
	page.Click(playwright.AriaRoleButton, "Session view options")
	page.Choose("Sort by", "Branch")
	page.Press("Escape")
	if err := categoryTab(page, "Review").Click(); err != nil {
		t.Fatal(err)
	}
	s.Eventually(5*time.Second, func() (bool, string) {
		settings, err := s.Client().UIGet(context.Background(), "web")
		return err == nil && settings["sort"] == "branch" && settings["category"] == "Review", "web settings: " + strings.Join([]string{settings["sort"], settings["category"]}, ", ")
	})
	page.Reload()
	page.Click(playwright.AriaRoleButton, "Session view options")
	if err := playwright.NewPlaywrightAssertions(5000).Locator(page.Role(playwright.AriaRoleCombobox, "Sort by")).ToHaveValue("branch"); err != nil {
		t.Fatalf("the branch sort after a reload: %v", err)
	}
	if pressed, err := categoryTab(page, "Review").GetAttribute("aria-pressed"); err != nil || pressed != "true" {
		t.Fatalf("the Review tab is not the one shown after a reload: %q %v", pressed, err)
	}
}

func TestRemovingASessionKillsIt(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	page := browser.Open(t, s, browser.Desktop, sessionRoute(t, s, "gamma"))
	page.Click(playwright.AriaRoleButton, "Session actions")
	page.Click(playwright.AriaRoleButton, "Remove…")
	page.Expect("Remove gamma and what runs in it?")
	page.Click(playwright.AriaRoleButton, "Remove")
	page.ExpectRoute("#/sessions")
	page.ExpectGone("gamma")
	if err := s.Command("tmux", "has-session", "-t", "=gamma").Run(); err == nil {
		t.Fatal("gamma is still in tmux")
	}
}

func TestARemovalInitLuaRefusesShowsItsReason(t *testing.T) {
	t.Parallel()
	s := world(t, `on("session.removing", function(ev)
  if ev.session.name == "gamma" then return false, "gamma is precious" end
end, { mode = "blocking" })`)
	page := browser.Open(t, s, browser.Desktop, sessionRoute(t, s, "gamma"))
	page.Click(playwright.AriaRoleButton, "Session actions")
	page.Click(playwright.AriaRoleButton, "Remove…")
	page.Click(playwright.AriaRoleButton, "Remove")
	page.Expect("gamma is precious")
	if err := s.Command("tmux", "has-session", "-t", "=gamma").Run(); err != nil {
		t.Fatal("gamma was removed")
	}
}

func TestASessionsAlertShowsOnThePage(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	if result := s.Muxsy("session", "set", "beta", "alert", "tests failed"); result.Code != 0 {
		t.Fatalf("set alert: %s", result.Stderr)
	}
	page := browser.Open(t, s, browser.Desktop, "#/sessions")
	page.Expect("tests failed")
}

// A session's windows unfold under it, and one opens on its own screen.
func TestAWindowRowOpensThatWindow(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	s.Tmux("new-window", "-d", "-t", "beta:", "-n", "logs")
	s.Tmux("send-keys", "-t", "beta:logs", "echo in-the-logs-window", "Enter")
	page := browser.Open(t, s, browser.Desktop, "#/sessions")
	page.Click(playwright.AriaRoleButton, "Show the 2 windows of beta")
	windows := page.Playwright().GetByRole(*playwright.AriaRoleList, playwright.PageGetByRoleOptions{Name: "Windows of beta"})
	if err := windows.GetByRole(*playwright.AriaRoleLink).Filter(playwright.LocatorFilterOptions{HasText: "logs"}).First().Click(); err != nil {
		t.Fatal(err)
	}
	page.ExpectVisible(page.Role(playwright.AriaRoleHeading, "beta · logs"), "the logs window's panel")
	page.ExpectIn(page.Role(playwright.AriaRoleRegion, "beta · logs's terminal"), "in-the-logs-window", "the logs window's terminal")
}

// A split window lists its panes, and one beside the agent opens without
// changing the pane tmux shows.
func TestAPaneBesideAnAgentOpensFromTheSessionsPanel(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	spawn(t, s, "review", "look around")
	lastReply(t, s, "review", "ok: look around")
	agentPane := s.Tmux("display-message", "-p", "-t", "=review:", "#{pane_id}")
	shell := s.Tmux("split-window", "-d", "-P", "-F", "#{pane_id}", "-t", "=review:", "sh -c 'echo in-the-shell-pane; exec sleep 600'")
	page := browser.Open(t, s, browser.Desktop, sessionRoute(t, s, "review"))
	panes := page.Role(playwright.AriaRoleNavigation, "Panes")
	page.ExpectIn(panes, "claude", "the agent's pane")
	if err := playwright.NewPlaywrightAssertions(10000).Locator(panes.GetByRole(*playwright.AriaRoleLink, playwright.LocatorGetByRoleOptions{Name: "claude"})).ToHaveAttribute("aria-current", "true"); err != nil {
		t.Fatal(err)
	}
	// A multicall build of sleep reports its executable as coreutils.
	program := s.Tmux("display-message", "-p", "-t", shell, "#{pane_current_command}")
	if err := panes.GetByRole(*playwright.AriaRoleLink, playwright.LocatorGetByRoleOptions{Name: program, Exact: playwright.Bool(true)}).Click(); err != nil {
		t.Fatal(err)
	}
	page.ExpectRoute(strings.TrimSuffix(sessionRoute(t, s, "review"), "/") + "/")
	if !strings.HasSuffix(page.Route(), "/"+url.PathEscape(shell)) {
		t.Fatalf("the address does not keep the pane: %s", page.Route())
	}
	page.Expect("in-the-shell-pane")
	if active := s.Tmux("display-message", "-p", "-t", "=review:", "#{pane_id}"); active != agentPane {
		t.Fatalf("tmux shows %s, not the agent's %s", active, agentPane)
	}
	if err := panes.GetByRole(*playwright.AriaRoleLink, playwright.LocatorGetByRoleOptions{Name: "claude"}).Click(); err != nil {
		t.Fatal(err)
	}
	page.ExpectVisible(page.Role(playwright.AriaRoleButton, "Text"), "the agent's own views")
}

func TestTallTerminalScrollsThePaneBeforeItsHistory(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	s.Tmux("resize-window", "-t", "=alpha:", "-x", "100", "-y", "90")
	page := browser.Open(t, s, browser.Desktop, sessionRoute(t, s, "alpha"))
	live := page.Role(playwright.AriaRoleRegion, "alpha's terminal")
	page.Expect("Live · select Type to use the pane")
	s.Tmux("send-keys", "-t", "=alpha:", "seq 1 300; echo last-row", "Enter")
	page.ExpectIn(live.Locator(".xterm-rows"), "last-row", "the bottom of the pane")
	s.Eventually(5*time.Second, func() (bool, string) {
		ok, err := live.Evaluate("el => el.scrollTop > 100 && el.scrollHeight - el.scrollTop - el.clientHeight < 4", nil)
		if err != nil {
			return false, err.Error()
		}
		return ok == true, "the tall pane is not at the bottom"
	})
	if _, err := live.Evaluate("el => { el.scrollTop -= 35 }", nil); err != nil {
		t.Fatal(err)
	}
	if err := playwright.NewPlaywrightAssertions(3000).Locator(page.Role(playwright.AriaRoleButton, "Jump to latest")).ToBeVisible(); err != nil {
		t.Fatal(err)
	}
	if err := live.Hover(playwright.LocatorHoverOptions{Position: &playwright.Position{X: 40, Y: 50}}); err != nil {
		t.Fatal(err)
	}
	if err := page.Playwright().Mouse().Wheel(0, -80); err != nil {
		t.Fatal(err)
	}
	s.Eventually(3*time.Second, func() (bool, string) {
		ok, err := live.Evaluate("el => el.scrollHeight - el.scrollTop - el.clientHeight > 40 && el.querySelector('.xterm-rows').textContent.includes('last-row')", nil)
		if err != nil {
			return false, err.Error()
		}
		return ok == true, "the wheel should pan the frame without also scrolling xterm history"
	})
}

// The live terminal types into a session's pane, which takes the page's size
// while typing and gives it back after.
func TestTheLiveTerminalTypesIntoAPaneAndFitsIt(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	page := browser.Open(t, s, browser.Desktop, sessionRoute(t, s, "alpha"))
	terminal := page.Role(playwright.AriaRoleRegion, "alpha's terminal")
	page.ExpectVisible(terminal, "alpha's terminal")
	page.Expect("Live · select Type to use the pane")
	if _, err := page.Playwright().WaitForFunction(`() => {
		const rows = document.querySelector('.xterm-rows');
		const family = '"Muxsy JetBrains Mono"';
		return rows && getComputedStyle(rows).fontFamily.startsWith(family) &&
			document.fonts.check('400 14px ' + family);
	}`, nil, playwright.PageWaitForFunctionOptions{Timeout: playwright.Float(5000)}); err != nil {
		t.Fatalf("the live terminal did not switch to loaded JetBrains Mono: %v", err)
	}
	if err := terminal.Click(); err != nil {
		t.Fatal(err)
	}
	page.Expect("Typing into the pane")
	page.Type("echo typed-from-the-web")
	page.Press("Enter")
	s.Eventually(10*time.Second, func() (bool, string) {
		screen := s.Tmux("capture-pane", "-p", "-t", "=alpha:")
		return strings.Count(screen, "typed-from-the-web") >= 2, "alpha's screen:\n" + screen
	})
	page.ExpectIn(terminal, "typed-from-the-web", "alpha's terminal")
	s.Eventually(5*time.Second, func() (bool, string) {
		pinned := s.Tmux("show-options", "-w", "-v", "-t", "=alpha:", "window-size")
		return pinned == "manual", "while typing, alpha's window-size is " + pinned
	})
	page.Click(playwright.AriaRoleButton, "Stop typing")
	s.Eventually(5*time.Second, func() (bool, string) {
		pinned := s.Tmux("show-options", "-w", "-v", "-t", "=alpha:", "window-size")
		return pinned == "", "after typing, alpha's window-size is " + pinned
	})
}

// A phone put away keeps its connection open, so the page itself must give the
// pane back to the desk.
func TestAHiddenPageGivesThePaneItsSizeBackUntilItShows(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	page := browser.Open(t, s, browser.Phone, sessionRoute(t, s, "alpha"))
	page.Expect("Live · select Type to use the pane")
	page.Click(playwright.AriaRoleButton, "Type")
	page.Expect("Typing into the pane")
	for _, step := range []struct {
		hidden bool
		size   string
	}{{false, "manual"}, {true, ""}, {false, "manual"}} {
		page.Eval(`(hidden) => {
			Object.defineProperty(document, "hidden", { configurable: true, value: hidden });
			document.dispatchEvent(new Event("visibilitychange"));
		}`, step.hidden)
		s.Eventually(5*time.Second, func() (bool, string) {
			size := s.Tmux("show-options", "-w", "-v", "-t", "=alpha:", "window-size")
			return size == step.size, fmt.Sprintf("hidden=%v: alpha's window-size is %q", step.hidden, size)
		})
	}
	// A keyboard that closes resizes the page just before it hides.
	page.Eval(`async () => {
		document.querySelector(".xterm").closest("[role=region]").style.height = "200px";
		await new Promise((done) => setTimeout(done, 100));
		Object.defineProperty(document, "hidden", { configurable: true, value: true });
		document.dispatchEvent(new Event("visibilitychange"));
		await new Promise((done) => setTimeout(done, 1000));
	}`, nil)
	if size := s.Tmux("show-options", "-w", "-v", "-t", "=alpha:", "window-size"); size != "" {
		t.Fatalf("a hidden page took the pane's size back: %q", size)
	}
}

// A row's own menu acts on it without opening it, from either list.
func TestARowsMenuActsOnItsSessionWhileAnotherIsOpen(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	open := spawn(t, s, "reading", "say one")
	lastReply(t, s, "reading", "ok: say one")
	spawn(t, s, "browsed", "say two")
	lastReply(t, s, "browsed", "ok: say two")
	page := browser.Open(t, s, browser.Desktop, "#/inbox/"+open)
	page.Expect("ok: say one")
	need := playwright.NewPlaywrightAssertions(5000)
	list := page.Role(playwright.AriaRoleRegion, "Inbox agents")
	menu := page.Role(playwright.AriaRoleButton, "Actions for browsed")
	if err := need.Locator(menu).ToHaveCSS("opacity", "0"); err != nil {
		t.Fatalf("a row at rest shows its menu: %v", err)
	}
	if err := list.GetByRole(*playwright.AriaRoleLink, playwright.LocatorGetByRoleOptions{Name: "browsed"}).Hover(); err != nil {
		t.Fatal(err)
	}
	if err := need.Locator(menu).ToHaveCSS("opacity", "1"); err != nil {
		t.Fatalf("a row pointed at hides its menu: %v", err)
	}
	page.Click(playwright.AriaRoleButton, "Actions for browsed")
	page.Click(playwright.AriaRoleButton, "Pin")
	page.ExpectVisible(page.Role(playwright.AriaRoleHeading, "Pinned 1"), "the pinned section")
	page.ExpectRoute("#/inbox/" + open)

	remove := func(name string) {
		t.Helper()
		page.Click(playwright.AriaRoleButton, "Actions for "+name)
		page.Click(playwright.AriaRoleButton, "Remove…")
		page.Click(playwright.AriaRoleButton, "Remove")
		if err := need.Locator(page.Role(playwright.AriaRoleButton, "Actions for "+name)).ToHaveCount(0); err != nil {
			t.Fatalf("%s is still listed: %v", name, err)
		}
	}
	remove("browsed")
	page.ExpectRoute("#/inbox/" + open)
	page.Expect("ok: say one")

	// A session with no agent has only what is done to the session.
	page.Goto(sessionRoute(t, s, "reading"))
	page.Click(playwright.AriaRoleButton, "Actions for alpha")
	page.ExpectVisible(page.Role(playwright.AriaRoleButton, "Remove…"), "the session's menu")
	if err := need.Locator(page.Role(playwright.AriaRoleGroup, "Agent marks")).ToHaveCount(0); err != nil {
		t.Fatal(err)
	}
	page.Press("Escape")
	remove("alpha")
	page.ExpectVisible(page.Role(playwright.AriaRoleHeading, "reading"), "the session still open")

	// Removing the one that is open leaves it.
	remove("reading")
	page.ExpectGone("That session is gone.")
}
