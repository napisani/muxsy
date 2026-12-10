package web_test

import (
	"strings"
	"testing"
	"time"

	"github.com/mxschmitt/playwright-go"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/e2e/browser"
	"github.com/napisani/muxsy/e2e/sandbox"
)

// The page shows each session's agents' states, live: working, then done,
// with the picker's icons.
func TestThePageShowsItsSessionsAgentsAsTheyWork(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	spawn(t, s, "agent", "think it over [slow 4s]")
	page := browser.Open(t, s, browser.Desktop, "#/sessions")
	row := page.Link("agent")
	page.ExpectIn(row, "🤖", "agent's row while it works")
	page.ExpectIn(row, "✅", "agent's row once it finished")
}

// spawnReplied starts claude in session agent and waits for its first reply.
func spawnReplied(t *testing.T, s *sandbox.Sandbox) string {
	t.Helper()
	id := spawn(t, s, "agent", "say hello")
	lastReply(t, s, "agent", "ok: say hello")
	return id
}

// The open agent shows its live terminal, or its last reply rendered alone.
func TestTheTerminalAndTextViewsShowTheAgent(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	spawnReplied(t, s)
	page := browser.Open(t, s, browser.Desktop, sessionRoute(t, s, "agent"))
	terminal := page.Role(playwright.AriaRoleRegion, "claude in agent's terminal")
	page.ExpectIn(terminal, "-- INSERT --", "the agent's terminal")
	page.ExpectIn(terminal, "ok: say hello", "the agent's terminal")
	expect := playwright.NewPlaywrightAssertions(10_000)
	if err := expect.Locator(page.Role(playwright.AriaRoleTextbox, "Message claude")).ToHaveCount(0); err != nil {
		t.Fatal(err)
	}
	page.Click(playwright.AriaRoleButton, "Text")
	page.ExpectGone("-- INSERT --")
	reply := page.Role(playwright.AriaRoleRegion, "Last reply")
	page.ExpectIn(reply, "ok: say hello", "the last reply only")
	page.ExpectVisible(page.Role(playwright.AriaRoleTextbox, "Message claude"), "the Text reply field")
	page.Click(playwright.AriaRoleButton, "Terminal")
	page.ExpectIn(terminal, "-- INSERT --", "the agent's terminal again")
	if err := expect.Locator(reply).ToHaveCount(0); err != nil {
		t.Fatal(err)
	}
	if err := expect.Locator(page.Role(playwright.AriaRoleTextbox, "Message claude")).ToHaveCount(0); err != nil {
		t.Fatal(err)
	}
}

func TestInboxDefaultsToTheSelectedAgentsLastReplyAndKeepsItsOwnView(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	id := spawnReplied(t, s)
	spawn(t, s, "second", "a different response")
	lastReply(t, s, "second", "ok: a different response")
	page := browser.Open(t, s, browser.Desktop, "#/inbox/"+id)
	page.Expect("ok: say hello")
	page.ExpectGone("-- INSERT --")
	if err := page.Link("second").Click(); err != nil {
		t.Fatal(err)
	}
	page.Expect("ok: a different response")
	page.ExpectGone("ok: say hello")

	page.Click(playwright.AriaRoleButton, "Terminal")
	page.ExpectIn(page.Role(playwright.AriaRoleRegion, "claude in second's terminal"), "-- INSERT --", "the selected agent's terminal")
	s.Eventually(5*time.Second, func() (bool, string) {
		settings, err := s.Client().UIGet(t.Context(), "web")
		return err == nil && settings["inbox_view"] == "terminal", "waiting for the Inbox view to be saved"
	})
	page.Reload()
	page.ExpectIn(page.Role(playwright.AriaRoleRegion, "claude in second's terminal"), "-- INSERT --", "the remembered Inbox terminal view")
	page.Click(playwright.AriaRoleButton, "Text")
	page.Expect("ok: a different response")
	page.Goto(sessionRoute(t, s, "second"))
	page.ExpectIn(page.Role(playwright.AriaRoleRegion, "claude in second's terminal"), "-- INSERT --", "Sessions' unchanged terminal default")
}

// A message from the Text view reaches the agent between turns.
func TestAReplyFromThePageReachesTheAgent(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	spawnReplied(t, s)
	page := browser.Open(t, s, browser.Desktop, sessionRoute(t, s, "agent"))
	page.Click(playwright.AriaRoleButton, "Text")
	page.Fill("Message claude", "and again")
	page.Press("Enter")
	lastReply(t, s, "agent", "ok: and again")
	page.Expect("ok: and again")
}

// An agent that asks a question is answered from its live terminal, key by
// key, as at the desk.
func TestAQuestionIsAnsweredFromTheLiveTerminal(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	id := spawnWaiting(t, s, "asker", "pick a file [question]", api.AgentAwaitingInput)
	page := browser.Open(t, s, browser.Desktop, "#/inbox/"+id)
	page.ExpectVisible(page.Text("💬"), "the asking icon")
	page.Click(playwright.AriaRoleButton, "Terminal")
	terminal := page.Role(playwright.AriaRoleRegion, "claude in asker's terminal")
	page.ExpectIn(terminal, "1. probe.txt", "the question")
	if err := terminal.Click(); err != nil {
		t.Fatal(err)
	}
	page.Expect("Typing into the pane")
	page.Press("ArrowDown")
	page.ExpectIn(terminal, "❯ 2. other.txt", "the moved choice")
	page.Press("Enter")
	lastReply(t, s, "asker", "ok: pick a file (chose other.txt)")
}

// A dialog nothing reports shows as a blocked agent, answered the same way.
func TestABlockedAgentIsAnsweredFromTheLiveTerminal(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	id := spawnWaiting(t, s, "deployer", "deploy it [dialog]", api.AgentBlocked)
	page := browser.Open(t, s, browser.Desktop, "#/inbox/"+id)
	page.ExpectVisible(page.Text("⏸"), "the blocked icon")
	page.Click(playwright.AriaRoleButton, "Terminal")
	terminal := page.Role(playwright.AriaRoleRegion, "claude in deployer's terminal")
	page.ExpectIn(terminal, "1. staging", "the dialog")
	if err := terminal.Click(); err != nil {
		t.Fatal(err)
	}
	page.Press("ArrowDown", "Enter")
	lastReply(t, s, "deployer", "ok: deploy it (chose production)")
}

// The inbox puts what asks first, then what finished; marking the finished
// one seen moves it to idle, and a row opens its agent.
func TestTheInboxListsWhatNeedsYouAndOpensIt(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	needs := spawn(t, s, "needs", "write the file [ask]")
	spawn(t, s, "done", "say hello")
	s.Eventually(30*time.Second, func() (bool, string) {
		return status(t, s, "needs") == api.AttentionNeedsYou && status(t, s, "done") == api.AttentionUnread,
			"needs is " + string(status(t, s, "needs")) + ", done is " + string(status(t, s, "done"))
	})
	page := browser.Open(t, s, browser.Desktop, "#/inbox")
	sections := page.Playwright().Locator("main h2")
	page.ExpectIn(sections.Nth(0), "Needs you", "the first section")
	page.ExpectIn(sections.Nth(1), "Unread", "the second section")
	page.Expect("waiting for approval")
	if err := page.Link("done").Click(); err != nil {
		t.Fatal(err)
	}
	page.Click(playwright.AriaRoleButton, "Mark seen")
	s.Eventually(10*time.Second, func() (bool, string) {
		return status(t, s, "done") == api.AttentionIdle, "done is " + string(status(t, s, "done"))
	})
	page.Expect("Idle")
	if err := page.Link("needs").Click(); err != nil {
		t.Fatal(err)
	}
	page.ExpectRoute("#/inbox/" + needs)
	page.ExpectVisible(page.Role(playwright.AriaRoleHeading, "needs"), "needs' panel")
}

// Pin, snooze and settle each mark the agent, and the same button undoes it.
func TestAnAgentIsPinnedSnoozedAndSettledFromThePage(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	id := spawn(t, s, "done", "say hello")
	s.Eventually(30*time.Second, func() (bool, string) {
		return status(t, s, "done") == api.AttentionUnread, "done is " + string(status(t, s, "done"))
	})
	page := browser.Open(t, s, browser.Desktop, "#/inbox/"+id)
	attention := func() api.Attention {
		if marked := agentOf(t, s, "done").Attention; marked != nil {
			return *marked
		}
		return api.Attention{}
	}

	page.Click(playwright.AriaRoleButton, "📌 Pin")
	s.Eventually(10*time.Second, func() (bool, string) { return attention().Pinned, "done is not pinned" })
	page.ExpectVisible(page.Role(playwright.AriaRoleImg, "pinned"), "the pin on its row")
	page.Click(playwright.AriaRoleButton, "📌 Unpin")
	s.Eventually(10*time.Second, func() (bool, string) { return !attention().Pinned, "done is still pinned" })

	page.Click(playwright.AriaRoleButton, "Snooze 1h")
	s.Eventually(10*time.Second, func() (bool, string) {
		return status(t, s, "done") == api.AttentionSnoozed, "done is " + string(status(t, s, "done"))
	})
	page.Expect("Show 1 snoozed or settled")
	page.Click(playwright.AriaRoleButton, "End snooze")
	s.Eventually(10*time.Second, func() (bool, string) { return status(t, s, "done") != api.AttentionSnoozed, "done is still snoozed" })

	page.Click(playwright.AriaRoleButton, "Settle")
	s.Eventually(10*time.Second, func() (bool, string) {
		return status(t, s, "done") == api.AttentionSettled, "done is " + string(status(t, s, "done"))
	})
	page.Click(playwright.AriaRoleButton, "Unsettle")
	s.Eventually(10*time.Second, func() (bool, string) { return status(t, s, "done") != api.AttentionSettled, "done is still settled" })
}

// An agent waiting on its first turn still opens its question in Text view.
func TestAPhoneOpensAnAgentFromTheInbox(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	id := spawnWaiting(t, s, "needs", "write the file [ask]", api.AgentAwaitingApproval)
	page := browser.Open(t, s, browser.Phone, "#/inbox")
	tap(t, page.Link("needs"))
	page.ExpectRoute("#/inbox/" + id)
	page.ExpectVisible(page.Role(playwright.AriaRoleHeading, "needs"), "needs' panel")
	page.ExpectIn(page.Role(playwright.AriaRoleRegion, "What it asks"), "Do you want to create probe.txt?", "the plain-text question")
	expect := playwright.NewPlaywrightAssertions(10_000)
	if err := expect.Locator(page.Playwright().GetByRole(*playwright.AriaRoleFigure)).ToHaveCount(0); err != nil {
		t.Fatal(err)
	}
	page.ExpectVisible(page.Role(playwright.AriaRoleTextbox, "Answer claude"), "the answer field")
	page.Fill("Answer claude", "1")
	tap(t, page.Role(playwright.AriaRoleButton, "Answer"))
	lastReply(t, s, "needs", "ok: write the file")
}

// The automations screen lists them, pauses one, shows one added meanwhile
// from the daemon's notice, and removes one.
func TestTheAutomationsScreenManagesAutomations(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	add := func(name string) {
		t.Helper()
		if result := s.Muxsy("automation", "add", "--name", name, "--every", "1h", "--session", "alpha", "check in"); result.Code != 0 {
			t.Fatalf("add %s: %s", name, result.Stderr)
		}
	}
	add("nudge")
	page := browser.Open(t, s, browser.Desktop, "#/inbox")
	if err := page.Link("Automations").Click(); err != nil {
		t.Fatal(err)
	}
	page.Expect("every 1h")
	page.Expect("prompts alpha")
	page.Click(playwright.AriaRoleButton, "Pause")
	page.Expect("Paused.")
	if listed := s.Muxsy("automation", "list"); !strings.Contains(listed.Stdout, "paused (user)") {
		t.Fatalf("the pause did not reach the daemon:\n%s", listed.Stdout)
	}
	page.Click(playwright.AriaRoleButton, "Resume")
	page.Expect("Resumed.")
	page.Click(playwright.AriaRoleButton, "Run now")
	page.Click(playwright.AriaRoleButton, "Runs")
	page.Expect("manual")
	add("later")
	later := page.Link("/later")
	page.ExpectVisible(later, "the automation added meanwhile")
	if err := later.Click(); err != nil {
		t.Fatal(err)
	}
	page.Click(playwright.AriaRoleButton, "Remove…")
	page.Click(playwright.AriaRoleButton, "Remove")
	page.ExpectGone("/later")
	if listed := s.Muxsy("automation", "list"); strings.Count(listed.Stdout, "\n") != 1 {
		t.Fatalf("after removing one of two:\n%s", listed.Stdout)
	}
}
