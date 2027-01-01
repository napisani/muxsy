package web_test

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/mxschmitt/playwright-go"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/e2e/browser"
	"github.com/napisani/muxsy/e2e/sandbox"
)

func TestThePageShowsItsSessionsAgentsAsTheyWork(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	spawn(t, s, "agent", "think it over [slow 4s]")
	page := browser.Open(t, s, browser.Desktop, "#/sessions")
	row := page.Link("agent")
	for _, state := range []string{"working", "finished"} {
		icon := row.GetByRole(*playwright.AriaRoleImg, playwright.LocatorGetByRoleOptions{Name: state})
		page.ExpectVisible(icon, "the session’s agent status: "+state)
	}
}

// spawnReplied starts claude in session agent and waits for its first reply.
func spawnReplied(t *testing.T, s *sandbox.Sandbox) string {
	t.Helper()
	id := spawn(t, s, "agent", "say hello")
	lastReply(t, s, "agent", "ok: say hello")
	return id
}

func TestOpeningASessionAcknowledgesOnlyItsDisplayedResult(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	first := spawnReplied(t, s)
	second, err := s.Client().Spawn(t.Context(), api.SpawnParams{Kind: "pi", In: "agent", Prompt: "another conversation"})
	if err != nil {
		t.Fatal(err)
	}
	wait := func(a, b api.AttentionStatus) {
		t.Helper()
		s.Eventually(15*time.Second, func() (bool, string) {
			states := map[string]api.AttentionStatus{}
			for _, agent := range list(t, s).Agents {
				if agent.Attention != nil {
					states[agent.ID] = agent.Attention.Status
				}
			}
			return states[first] == a && states[second.Agent] == b, "claude: " + string(states[first]) + " pi: " + string(states[second.Agent])
		})
	}
	wait(api.AttentionUnread, api.AttentionUnread)
	page := browser.Open(t, s, browser.Desktop, "#/sessions")
	choices := page.Role(playwright.AriaRoleGroup, "Agents here")
	page.ExpectVisible(choices, "the preview of both agents")
	wait(api.AttentionUnread, api.AttentionUnread)
	if err := page.Link("agent").Click(); err != nil {
		t.Fatal(err)
	}
	wait(api.AttentionIdle, api.AttentionUnread)
	page.Expect("claude-fake · effort medium")
	if err := page.Locator("button[title='Show agent details']").Click(); err != nil {
		t.Fatal(err)
	}
	details := page.Role(playwright.AriaRoleDialog, "Agent details")
	page.ExpectIn(details, "Last turn", "the selected agent's last turn")
	page.Click(playwright.AriaRoleButton, "Close agent details")
	page.ExpectVisible(page.Role(playwright.AriaRoleRegion, "claude in agent's terminal"), "the same agent after marking it seen")
	if _, err := s.Client().Send(t.Context(), api.SendParams{Agent: first, Text: "reply again"}); err != nil {
		t.Fatal(err)
	}
	page.Expect("ok: reply again")
	wait(api.AttentionUnread, api.AttentionUnread)
	if err := choices.Locator(`button[aria-pressed="false"]`).Click(); err != nil {
		t.Fatal(err)
	}
	wait(api.AttentionUnread, api.AttentionIdle)
	page.Expect("fake/pi-test · effort high")
	page.Expect("~88% left")
	if err := page.Text("~88% left").Click(); err != nil {
		t.Fatal(err)
	}
	page.ExpectIn(details, "fake/pi-test", "the second agent's model")
	page.ExpectIn(details, "~7,168 of 8,192", "estimated remaining context")
	page.ExpectIn(details, "123 ms", "native request duration")
	page.Press("Escape")
	page.ExpectGone("Last request")
	wait(api.AttentionUnread, api.AttentionIdle)
}

func TestWideSessionKeepsTheAgentHeaderCompact(t *testing.T) {
	t.Parallel()
	s, root := repoWorld(t, "")
	s.ReviewSession(root)
	const name = "review-widget-layout"
	if _, err := s.Client().Spawn(t.Context(), api.SpawnParams{Kind: "pi", Name: name, Dir: root, Prompt: "review the header"}); err != nil {
		t.Fatal(err)
	}
	lastReply(t, s, name, "ok: review the header")
	if _, err := s.Client().RefreshMetadata(t.Context()); err != nil {
		t.Fatal(err)
	}
	page := browser.Open(t, s, browser.Size{Width: 1882, Height: 868}, sessionRoute(t, s, name))
	page.Click(playwright.AriaRoleButton, "Text")
	page.ExpectIn(page.Role(playwright.AriaRoleRegion, "Conversation"), "ok: review the header", "agent output")
	header := page.Playwright().Locator("header").Filter(playwright.LocatorFilterOptions{Has: page.Role(playwright.AriaRoleHeading, name)})
	page.ExpectIn(header, "#17", "session metadata")
	box, err := header.BoundingBox()
	if err != nil || box == nil || box.Height > 36 {
		t.Fatalf("wide agent header crowds out the reply: %+v (%v)", box, err)
	}
	global := page.Role(playwright.AriaRoleBanner, "")
	globalBox, err := global.BoundingBox()
	if err != nil || globalBox == nil || globalBox.Height > 36 {
		t.Fatalf("wide page header wraps the agent counts: %+v (%v)", globalBox, err)
	}
	page.Click(playwright.AriaRoleButton, "Hosts")
	hosts := page.Role(playwright.AriaRoleList, "Hosts")
	page.ExpectVisible(hosts, "the hosts popover")
	page.ExpectIn(hosts, "Serving this page", "the attached daemon")
	page.Press("Escape")
	page.ExpectVisible(header.GetByRole(*playwright.AriaRoleImg, playwright.LocatorGetByRoleOptions{Name: "pi", Exact: playwright.Bool(true)}), "the Pi glyph")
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
	page.ExpectVisible(page.Link("Changes"), "direct access to the view")
	page.ExpectVisible(page.Link("Files"), "direct access to the view")
	if err := playwright.NewPlaywrightAssertions(2000).Locator(page.Role(playwright.AriaRoleButton, "Pin")).ToBeHidden(); err != nil {
		t.Fatal(err)
	}
	page.Click(playwright.AriaRoleButton, "Session actions")
	page.ExpectVisible(page.Role(playwright.AriaRoleButton, "Pin"), "the agent's marks")
	page.ExpectVisible(page.Link("Fork…"), "the fork action")
	page.Press("Escape")
	expect := playwright.NewPlaywrightAssertions(10_000)
	if err := expect.Locator(page.Role(playwright.AriaRoleTextbox, "Message claude")).ToHaveCount(0); err != nil {
		t.Fatal(err)
	}
	page.Click(playwright.AriaRoleButton, "Text")
	page.ExpectGone("-- INSERT --")
	reply := page.Role(playwright.AriaRoleRegion, "Conversation")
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

func TestInboxOffersTheSessionActionsTheSessionsPageHas(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	id := spawnReplied(t, s)
	page := browser.Open(t, s, browser.Phone, "#/inbox/"+id)
	page.Click(playwright.AriaRoleButton, "Session actions")
	page.ExpectVisible(page.Role(playwright.AriaRoleButton, "Remove…"), "session removal from the Inbox")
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
	message := page.Role(playwright.AriaRoleTextbox, "Message claude")
	expect := playwright.NewPlaywrightAssertions(5000)
	if err := expect.Locator(message).ToBeFocused(); err != nil {
		t.Fatal(err)
	}
	page.Type("one more")
	page.Click(playwright.AriaRoleButton, "Send")
	page.Expect("ok: one more")
	if err := expect.Locator(message).ToBeFocused(); err != nil {
		t.Fatal(err)
	}
}

func TestTextAnswerStopsAtTheNextQuestion(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	agent, err := s.Client().Spawn(t.Context(), api.SpawnParams{
		Kind: "pi", Name: "asker", Dir: s.Home, Prompt: "choose twice [question] [ask]",
	})
	if err != nil {
		t.Fatal(err)
	}
	page := browser.Open(t, s, browser.Size{Width: 1569, Height: 769, Phone: true}, sessionRoute(t, s, "asker"))
	page.Click(playwright.AriaRoleButton, "Text")
	pane := page.Role(playwright.AriaRoleRegion, "Waiting pane")
	page.ExpectIn(pane, "2. other.txt", "the first question")
	page.Fill("Answer pi", "2")
	tap(t, page.Role(playwright.AriaRoleButton, "Answer"))
	page.ExpectIn(pane, "enter to answer", "the second question still needs its own answer")
	enter := page.Role(playwright.AriaRoleButton, "Press Enter")
	page.ExpectVisible(enter, "Enter for the typed answer")
	boxes := settledBoxes(t, enter, page.Role(playwright.AriaRoleButton, "Answer"))
	if boxes[0].Y != boxes[1].Y || boxes[1].X < boxes[0].X+boxes[0].Width || boxes[1].X > boxes[0].X+boxes[0].Width+12 {
		t.Fatalf("Press Enter is not beside Answer: %+v", boxes)
	}
	// The empty box offers nothing to answer with, so its Enter is that one.
	page.Press("Enter")
	lastReply(t, s, "asker", "ok: choose twice (chose other.txt)")
	page.Expect(agent.Agent + ": Answer input confirmed.")
}

func TestTextViewKeepsTheFullPaneForLongQuestions(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	spawned, err := s.Client().Spawn(t.Context(), api.SpawnParams{Kind: "pi", Name: "asker", Dir: s.Home, Prompt: "choose a strategy [question]"})
	if err != nil {
		t.Fatal(err)
	}
	s.Eventually(20*time.Second, func() (bool, string) {
		screen := s.Tmux("capture-pane", "-p", "-t", "=asker:")
		return strings.Contains(screen, "Which file should I use?"), "waiting for the fake Pi's dialog"
	})

	const prompt = "How should the new package share its source?"
	const lastOption = "4. Type your own"
	rule := strings.Repeat("─", 40)
	frame := []string{"Old terminal output", rule, " Choose a migration strategy", "", " ←  ☐ Shared source   ☰ Review  →", "", " " + prompt, ""}
	frame = append(frame,
		"❯ 1. Generate a compatibility copy",
		"     Edit migrated code in the new repo.",
		"     A sync check keeps the copy current.",
		"     Existing sessions keep working.",
		"  2. Freeze the old implementation",
		"     Keep the current source in place.",
		"     Migrate a copy into the new repo.",
		"     Fixes will not flow back.",
		"  3. Publish a shared package",
		"     Import a versioned package.",
		"     No source copies are needed.",
		"     Builds require coordination.",
		"  "+lastOption, "", " t question type · Enter confirm", rule, "Terminal footer",
	)
	// Replay the dialog without replacing the agent or letting tmux scroll it out.
	s.Tmux("resize-window", "-t", "=asker:", "-x", "100", "-y", "40")
	tty := s.Tmux("display-message", "-p", "-t", "=asker:", "#{pane_tty}")
	s.Eventually(5*time.Second, func() (bool, string) {
		// The agent draws its own screen again once it hears of the resize.
		if err := os.WriteFile(tty, []byte("\x1b[2J\x1b[H"+strings.Join(frame, "\r\n")), 0); err != nil {
			t.Fatal(err)
		}
		time.Sleep(200 * time.Millisecond)
		screen, err := s.Client().Read(t.Context(), api.ReadParams{Agent: spawned.Agent, Colors: true})
		wholePane := strings.Contains(screen.Screen, "Old terminal output") && strings.Contains(screen.Screen, "Terminal footer")
		return err == nil && wholePane, "waiting for the complete pane snapshot"
	})
	page := browser.Open(t, s, browser.Size{Width: 320, Height: 620, Phone: true}, "#/inbox/"+spawned.Agent)
	pane := page.Role(playwright.AriaRoleRegion, "Waiting pane")
	page.ExpectIn(pane, lastOption, "the last option")
	page.ExpectIn(pane, prompt, "the question prompt")
	page.ExpectIn(pane, "Old terminal output", "the start of the pane")
	page.ExpectIn(pane, "Terminal footer", "the end of the pane")
	if err := page.Role(playwright.AriaRoleRegion, "Messages").Press("Home"); err != nil {
		t.Fatal(err)
	}
	if _, err := page.Playwright().WaitForFunction(`prompt => {
		const region = document.querySelector('[aria-label="Messages"]');
		const text = region?.querySelector('[aria-label="Waiting pane"] p')?.firstChild;
		const start = text?.textContent?.indexOf(prompt) ?? -1;
		if (!region || !text || start < 0 || region.scrollHeight <= region.clientHeight) return false;
		const range = document.createRange();
		range.setStart(text, start);
		range.setEnd(text, start + prompt.length);
		const bounds = range.getBoundingClientRect();
		const view = region.getBoundingClientRect();
		return bounds.top >= view.top && bounds.bottom <= view.bottom;
	}`, prompt); err != nil {
		t.Fatalf("cannot scroll up to read the question prompt: %v", err)
	}
	page.ExpectVisible(page.Role(playwright.AriaRoleTextbox, "Answer pi"), "the answer field")
}

// An agent that asks a question is answered from its live terminal, key by
// key, as at the desk.
func TestAQuestionIsAnsweredFromTheLiveTerminal(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	id := spawnWaiting(t, s, "asker", "pick a file [question]", api.AgentAwaitingInput)
	page := browser.Open(t, s, browser.Desktop, "#/inbox/"+id)
	page.ExpectVisible(page.Role(playwright.AriaRoleImg, "asking a question").First(), "the asking icon")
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
	page.ExpectVisible(page.Role(playwright.AriaRoleImg, "waiting on something on its screen").First(), "the blocked icon")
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
	page.ExpectVisible(page.Role(playwright.AriaRoleImg, "waiting for approval"), "the approval lamp on its row")
	page.Fill("Search agents", "zz")
	page.Expect("No agents match the search.")
	page.Fill("Search agents", "NDS")
	expect := playwright.NewPlaywrightAssertions(10_000)
	if err := expect.Locator(page.Role(playwright.AriaRoleHeading, "Unread")).ToHaveCount(0); err != nil {
		t.Fatal(err)
	}
	page.ExpectVisible(page.Link("needs"), "the fuzzy session match")
	page.Fill("Search agents", "")
	page.ExpectIn(sections.Nth(1), "Unread", "the second section after clearing the filter")
	if err := page.Link("done").Click(); err != nil {
		t.Fatal(err)
	}
	if err := expect.Locator(page.Role(playwright.AriaRoleButton, "Mark seen")).ToHaveCount(0); err != nil {
		t.Fatal(err)
	}
	s.Eventually(10*time.Second, func() (bool, string) {
		return status(t, s, "done") == api.AttentionIdle, "done is " + string(status(t, s, "done"))
	})
	page.ExpectIn(sections.Nth(1), "Idle", "the result moved from Unread to Idle")
	if err := page.Link("needs").Click(); err != nil {
		t.Fatal(err)
	}
	page.ExpectRoute("#/inbox/" + needs)
	page.ExpectVisible(page.Role(playwright.AriaRoleHeading, "needs"), "needs' panel")
	page.Click(playwright.AriaRoleLink, "Sessions")
	page.ExpectRoute("#/sessions")
}

func TestInboxBulkMarksOnlyMatchingResults(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	spawnWaiting(t, s, "batch-ask", "approve [ask]", api.AgentAwaitingApproval)
	spawnWaiting(t, s, "batch-done", "ready", api.AgentSettled)
	spawnWaiting(t, s, "batch-failed", "check [fail]", api.AgentSettled)
	spawnWaiting(t, s, "outside", "later", api.AgentSettled)
	page := browser.Open(t, s, browser.Phone, "#/inbox")
	page.Fill("Search agents", "batch")
	page.Expect("its turn failed")
	menu := page.Role(playwright.AriaRoleButton, "Inbox actions")
	tap(t, menu)
	tap(t, page.Role(playwright.AriaRoleButton, "Mark all seen 2"))
	page.Expect("Marked seen: 2")
	s.Eventually(10*time.Second, func() (bool, string) {
		return status(t, s, "batch-done") == api.AttentionIdle && status(t, s, "batch-failed") == api.AttentionIdle, "waiting for both results to become idle"
	})
	tap(t, menu)
	tap(t, page.Role(playwright.AriaRoleButton, "Settle all 2"))
	page.Expect("Settled: 2")
	page.Expect("Show 2 snoozed or settled")
	page.Fill("Search agents", "")
	page.ExpectVisible(page.Link("batch-ask"), "the unanswered approval")
	page.ExpectVisible(page.Link("outside"), "the excluded result")
	if got := status(t, s, "outside"); got != api.AttentionUnread {
		t.Fatalf("unmatched agent: %s", got)
	}
}

func TestTheInboxRemembersCategoryGrouping(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	page := browser.Open(t, s, browser.Desktop, "#/inbox")
	page.Expect("Nothing needs you.")
	page.Click(playwright.AriaRoleButton, "Filter and group")
	page.Choose("Group by", "Category")
	page.Press("Escape")
	s.Eventually(5*time.Second, func() (bool, string) {
		settings, err := s.Client().UIGet(t.Context(), "web")
		return err == nil && settings["inbox_group"] == "category", "waiting for category grouping to be saved"
	})
	spawnWaiting(t, s, "needs-review", "write the file [ask]", api.AgentAwaitingApproval)
	if err := s.Client().SetSession(t.Context(), api.SessionSetParams{
		Session: "needs-review", Setting: api.SettingCategory, Value: "Review",
	}); err != nil {
		t.Fatal(err)
	}

	page.Reload()
	waiting := page.Locator("section[aria-labelledby='section-needs_you']")
	page.ExpectIn(waiting, "needs-review", "the needs-you section")
	category := page.Role(playwright.AriaRoleHeading, "Review")
	page.ExpectVisible(category, "the remembered category heading")
	page.Click(playwright.AriaRoleButton, "Filter and group")
	page.Choose("Group by", "Nothing")
	expect := playwright.NewPlaywrightAssertions(10_000)
	if err := expect.Locator(category).ToHaveCount(0); err != nil {
		t.Fatal(err)
	}
	page.ExpectIn(waiting, "needs-review", "the needs-you section after ungrouping")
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

	mark := func(name string) {
		t.Helper()
		page.Click(playwright.AriaRoleButton, "Session actions")
		page.Click(playwright.AriaRoleButton, name)
		page.Press("Escape")
	}
	mark("Pin")
	s.Eventually(10*time.Second, func() (bool, string) { return attention().Pinned, "done is not pinned" })
	page.ExpectVisible(page.Role(playwright.AriaRoleImg, "pinned"), "the pin on its row")
	pinned := page.Role(playwright.AriaRoleRegion, "Pinned 1")
	page.ExpectIn(pinned, "done", "the pinned section")
	mark("Settle")
	s.Eventually(10*time.Second, func() (bool, string) {
		return status(t, s, "done") == api.AttentionSettled, "done is " + string(status(t, s, "done"))
	})
	page.ExpectIn(pinned, "settled", "a pinned agent, settled, still in its place")
	mark("Unsettle")
	mark("Unpin")
	s.Eventually(10*time.Second, func() (bool, string) { return !attention().Pinned, "done is still pinned" })
	if err := playwright.NewPlaywrightAssertions(5000).Locator(pinned).ToHaveCount(0); err != nil {
		t.Fatalf("the pinned section outlived its last agent: %v", err)
	}

	mark("Snooze 1h")
	s.Eventually(10*time.Second, func() (bool, string) {
		return status(t, s, "done") == api.AttentionSnoozed, "done is " + string(status(t, s, "done"))
	})
	page.Expect("Show 1 snoozed or settled")
	mark("End snooze")
	s.Eventually(10*time.Second, func() (bool, string) { return status(t, s, "done") != api.AttentionSnoozed, "done is still snoozed" })

	mark("Settle")
	s.Eventually(10*time.Second, func() (bool, string) {
		return status(t, s, "done") == api.AttentionSettled, "done is " + string(status(t, s, "done"))
	})
	mark("Unsettle")
	s.Eventually(10*time.Second, func() (bool, string) { return status(t, s, "done") != api.AttentionSettled, "done is still settled" })
}

// An agent waiting on its first turn still opens its question in Text view.
func TestAPhoneOpensAnAgentFromTheInbox(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	id := spawnWaiting(t, s, "needs", "write the file [ask]", api.AgentAwaitingApproval)
	page := browser.Open(t, s, browser.Phone, "#/inbox")
	page.Fill("Search agents", "nds")
	tap(t, page.Link("needs"))
	page.ExpectRoute("#/inbox/" + id)
	page.ExpectVisible(page.Role(playwright.AriaRoleHeading, "needs"), "needs' panel")
	page.ExpectIn(page.Role(playwright.AriaRoleRegion, "Waiting pane"), "Do you want to create probe.txt?", "the plain-text question")
	expect := playwright.NewPlaywrightAssertions(10_000)
	if err := expect.Locator(page.Playwright().GetByRole(*playwright.AriaRoleFigure)).ToHaveCount(0); err != nil {
		t.Fatal(err)
	}
	page.ExpectVisible(page.Role(playwright.AriaRoleTextbox, "Answer claude"), "the answer field")
	page.Press("Shift+r")
	answer := page.Role(playwright.AriaRoleTextbox, "Answer claude")
	if err := expect.Locator(answer).ToBeFocused(); err != nil {
		t.Fatal(err)
	}
	if err := expect.Locator(answer).ToHaveValue(""); err != nil {
		t.Fatal(err)
	}
	page.Fill("Answer claude", "1")
	page.Click(playwright.AriaRoleLink, "Back to Inbox")
	tap(t, page.Link("needs"))
	if err := expect.Locator(answer).ToHaveValue("1"); err != nil {
		t.Fatal(err)
	}
	tap(t, page.Role(playwright.AriaRoleButton, "Answer"))
	lastReply(t, s, "needs", "ok: write the file")
	page.Expect(id + ": Answer input confirmed.")
	if err := expect.Locator(page.Role(playwright.AriaRoleTextbox, "Message claude")).ToBeFocused(); err != nil {
		t.Fatal(err)
	}
}

func TestTheAutomationsShowSourcesAndLaunchSettings(t *testing.T) {
	t.Parallel()
	s := world(t, `automations = {
		["config-rule"] = {
			host = muxsy_host, schedule = { every = "1h" }, prompt = "check in",
			target = { new = "review-{date}", kind = "claude", model = "sonnet", effort = "high",
				dir = "~/code/app", worktree = "review-{date}", profile = "review" },
			close_after = "10m",
		},
	}`)
	if result := s.Muxsy("automation", "add", "--name", "runtime-rule", "--every", "1h", "--session", "alpha", "check in"); result.Code != 0 {
		t.Fatalf("add runtime rule: %s", result.Stderr)
	}
	page := browser.Open(t, s, browser.Phone, "#/automations")
	configured, runtime := page.Link("/config-rule"), page.Link("/runtime-rule")
	expectSources := func(width int) {
		t.Helper()
		if err := page.Playwright().SetViewportSize(width, 800); err != nil {
			t.Fatal(err)
		}
		label := page.Playwright().GetByText("Source", playwright.PageGetByTextOptions{Exact: playwright.Bool(true)}).First()
		page.ExpectVisible(label, "the source column label")
		page.ExpectIn(configured, "Source: Config", "the configured rule's row")
		page.ExpectIn(runtime, "Source: Runtime", "the runtime rule's row")
	}
	expectField := func(name, value string) {
		t.Helper()
		term := page.Playwright().GetByText(name, playwright.PageGetByTextOptions{Exact: playwright.Bool(true)})
		field := page.Playwright().Locator("dl div").Filter(playwright.LocatorFilterOptions{Has: term}).Locator("dd")
		page.ExpectIn(field, value, "the "+name+" field")
	}

	expectSources(320)
	tap(t, configured)
	for _, field := range []struct{ name, value string }{
		{name: "Source", value: "Config"},
		{name: "Target", value: "New session: review-{date}"},
		{name: "Agent", value: "claude"},
		{name: "Model", value: "sonnet"},
		{name: "Effort", value: "high"},
		{name: "Directory", value: "~/code/app"},
		{name: "Worktree", value: "review-{date}"},
		{name: "Profile", value: "review"},
		{name: "Closes", value: "10m0s after its agent finishes"},
	} {
		expectField(field.name, field.value)
	}
	expectSources(1280)
	if err := runtime.Click(); err != nil {
		t.Fatal(err)
	}
	expectField("Source", "Runtime")
	expectField("Launch", "Requires an existing agent")
}

func TestAutomationHistoryMeasuresAgentWork(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	if result := s.Muxsy("automation", "add", "--name", "report", "--every", "1h", "--session", "report", "--dir", "~", "--kind", "pi", "measure me"); result.Code != 0 {
		t.Fatal(result.Stderr)
	}
	page := browser.Open(t, s, browser.Desktop, "#/automations")
	page.Click(playwright.AriaRoleButton, "Run now")
	page.Expect("120 tokens (100 in, 20 out)")
	page.Expect("Agent time")
	page.Expect("Tokens")
	page.ExpectVisible(page.Playwright().Locator("svg text").GetByText("120", playwright.LocatorGetByTextOptions{Exact: playwright.Bool(true)}), "token ceiling")
	page.Click(playwright.AriaRoleButton, "Run now")
	inspect := page.Role(playwright.AriaRoleSlider, "Inspect run, oldest to newest")
	page.ExpectVisible(inspect, "inspect both measured runs")
	page.Expect("2/2")
	page.Expect("120 tokens (100 in, 20 out)")
	if err := inspect.Press("ArrowLeft"); err != nil {
		t.Fatal(err)
	}
	page.Expect("1/2")
	page.Expect("120 tokens (100 in, 20 out)")
	page.Click(playwright.AriaRoleButton, "Work")
	page.Expect("Agent finished")
	page.Expect("Result not reported")
	page.Expect("Open session")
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
	page.Expect("This host")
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
	page.Expect("Automation duration")
	page.Click(playwright.AriaRoleButton, "Run now")
	inspect := page.Role(playwright.AriaRoleSlider, "Inspect run, oldest to newest")
	page.ExpectVisible(inspect, "both runs before opening Runs")
	if err := inspect.Press("Home"); err != nil {
		t.Fatal(err)
	}
	if value, err := inspect.InputValue(); err != nil || value != "0" {
		t.Fatalf("oldest run: value=%q err=%v", value, err)
	}
	page.Click(playwright.AriaRoleButton, "Runs")
	page.ExpectVisible(inspect, "duration history above Runs")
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
	page.Click(playwright.AriaRoleLink, "Inbox")
	page.ExpectRoute("#/inbox")
	page.Click(playwright.AriaRoleLink, "Automations")
	page.ExpectRoute("#/automations")
	page.Click(playwright.AriaRoleLink, "Sessions")
	page.ExpectRoute("#/sessions")
}
