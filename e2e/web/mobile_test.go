package web_test

import (
	"strings"
	"testing"
	"time"

	"github.com/mxschmitt/playwright-go"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/e2e/browser"
)

func tap(t *testing.T, target playwright.Locator) {
	t.Helper()
	if err := target.Tap(); err != nil {
		t.Fatal(err)
	}
}

func TestPhoneInboxOpensAFullScreenAgentWithExclusiveViews(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	id := spawnReplied(t, s)
	phone := browser.Size{Width: 320, Height: 640, Phone: true}
	page := browser.Open(t, s, phone, "#/inbox")
	expect := playwright.NewPlaywrightAssertions(10_000)
	text := page.Role(playwright.AriaRoleButton, "Text")
	terminal := page.Role(playwright.AriaRoleButton, "Terminal")
	if err := expect.Locator(text).ToHaveAttribute("aria-pressed", "true"); err != nil {
		t.Fatal(err)
	}
	expectSideBySide(t, text, terminal)
	row := page.Link("agent")
	tap(t, row)
	page.ExpectRoute("#/inbox/" + id)
	reply := page.Role(playwright.AriaRoleRegion, "Last reply")
	live := page.Role(playwright.AriaRoleRegion, "claude in agent's terminal")
	message := page.Role(playwright.AriaRoleTextbox, "Message claude")
	page.ExpectIn(reply, "ok: say hello", "the full-screen reply")
	expectMajority(t, reply, phone.Height)
	if err := expect.Locator(row).ToBeHidden(); err != nil {
		t.Fatal(err)
	}
	if err := expect.Locator(live).ToHaveCount(0); err != nil {
		t.Fatal(err)
	}
	expectSideBySide(t, message, page.Role(playwright.AriaRoleButton, "Send"))
	if err := expect.Locator(message).ToBeInViewport(playwright.LocatorAssertionsToBeInViewportOptions{Ratio: playwright.Float(1)}); err != nil {
		t.Fatal(err)
	}

	tap(t, page.Role(playwright.AriaRoleButton, "📌 Pin"))
	page.ExpectVisible(page.Role(playwright.AriaRoleButton, "📌 Unpin"), "the pin action above the reply")
	tap(t, terminal)
	page.ExpectIn(live, "-- INSERT --", "the full-screen terminal")
	expectMajority(t, live, phone.Height)
	if err := expect.Locator(reply).ToHaveCount(0); err != nil {
		t.Fatal(err)
	}
	if err := expect.Locator(message).ToHaveCount(0); err != nil {
		t.Fatal(err)
	}

	tap(t, text)
	page.Fill("Message claude", "send from the Inbox")
	tap(t, page.Role(playwright.AriaRoleButton, "Send"))
	lastReply(t, s, "agent", "ok: send from the Inbox")
	page.ExpectIn(reply, "ok: send from the Inbox", "the new reply")
	if _, err := page.Playwright().GoBack(); err != nil {
		t.Fatal(err)
	}
	if err := expect.Locator(row).ToBeFocused(); err != nil {
		t.Fatal(err)
	}
	if _, err := page.Playwright().GoForward(); err != nil {
		t.Fatal(err)
	}
	page.ExpectIn(reply, "ok: send from the Inbox", "the detail reopened from history")
	tap(t, page.Link("Inbox"))
	page.ExpectVisible(row, "the Inbox list after using Back to Inbox")
}

func TestPhoneInboxBackRestoresTheSelectedRowAndListScroll(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	id := spawn(t, s, "first", "first reply")
	lastReply(t, s, "first", "ok: first reply")
	for _, name := range []string{"second", "third", "fourth"} {
		spawn(t, s, name, "another reply")
		lastReply(t, s, name, "ok: another reply")
	}
	page := browser.Open(t, s, browser.Size{Width: 320, Height: 300, Phone: true}, "#/inbox")
	// A late settle can move a row between sections and shift the scroll anchor.
	page.ExpectVisible(page.Role(playwright.AriaRoleHeading, "Unread 4"), "all four agents settled")
	list := page.Role(playwright.AriaRoleRegion, "Inbox agents")
	row := page.Playwright().Locator("main a[href='#/inbox/" + id + "']")
	if err := row.ScrollIntoViewIfNeeded(); err != nil {
		t.Fatal(err)
	}
	before, err := list.Evaluate("el => el.scrollTop", nil)
	if err != nil || before == float64(0) {
		t.Fatalf("fixture did not scroll the list: position=%v, err=%v", before, err)
	}
	tap(t, row)
	page.ExpectRoute("#/inbox/" + id)
	tap(t, page.Role(playwright.AriaRoleLink, "Back to Inbox"))
	expect := playwright.NewPlaywrightAssertions(10_000)
	if err := expect.Locator(row).ToBeFocused(); err != nil {
		t.Fatal(err)
	}
	after, err := list.Evaluate("el => el.scrollTop", nil)
	if err != nil || before != after {
		t.Fatalf("list scroll was not restored: before=%v after=%v err=%v", before, after, err)
	}
}

func TestInboxResizeKeepsTheDraftAndTerminal(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	id := spawnReplied(t, s)
	route := "#/inbox/" + id
	page := browser.Open(t, s, browser.Phone, route)
	expect := playwright.NewPlaywrightAssertions(10_000)
	draft := page.Role(playwright.AriaRoleTextbox, "Message claude")
	row := page.Link("agent")
	page.Fill("Message claude", "an unsent draft")
	for _, size := range []struct {
		width, height int
		split         bool
	}{{640, 360, false}, {895, 900, false}, {896, 900, true}, {1199, 800, true}, {1200, 800, true}, {320, 640, false}} {
		if err := page.Playwright().SetViewportSize(size.width, size.height); err != nil {
			t.Fatal(err)
		}
		visible := expect.Locator(row)
		if !size.split {
			visible = visible.Not()
		}
		if err := visible.ToBeVisible(); err != nil {
			t.Fatalf("%dpx: %v", size.width, err)
		}
		if err := expect.Locator(draft).ToHaveValue("an unsent draft"); err != nil {
			t.Fatalf("%dpx: %v", size.width, err)
		}
		if page.Route() != route {
			t.Fatalf("%dpx: route changed to %s", size.width, page.Route())
		}
	}

	page.Click(playwright.AriaRoleButton, "Terminal")
	live := page.Role(playwright.AriaRoleRegion, "claude in agent's terminal")
	page.ExpectIn(live, "-- INSERT --", "the live terminal")
	if _, err := live.Evaluate(`element => { element.firstElementChild.dataset.resizeProbe = "original"; }`, nil); err != nil {
		t.Fatal(err)
	}
	for _, width := range []int{896, 1280, 390, 896} {
		if err := page.Playwright().SetViewportSize(width, 800); err != nil {
			t.Fatal(err)
		}
		if err := expect.Locator(live.Locator("[data-resize-probe=original]")).ToHaveCount(1); err != nil {
			t.Fatalf("%dpx: terminal was remounted: %v", width, err)
		}
	}
	tap(t, page.Role(playwright.AriaRoleButton, "Type"))
	page.ExpectVisible(page.Role(playwright.AriaRoleGroup, "Keys"), "terminal keys on a tablet with touch")
}

func TestInboxTerminalOpensAtTheBottomAndCanResumeFollowing(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	id := spawnReplied(t, s)
	page := browser.Open(t, s, browser.Size{Width: 640, Height: 360, Phone: true}, "#/inbox/"+id)
	page.Click(playwright.AriaRoleButton, "Terminal")
	live := page.Role(playwright.AriaRoleRegion, "claude in agent's terminal")
	page.ExpectIn(live, "-- INSERT --", "the live terminal")
	atEnd := func() (bool, string) {
		end, err := live.Evaluate("el => el.scrollHeight > el.clientHeight && el.scrollHeight - el.scrollTop - el.clientHeight < 4", nil)
		if err != nil {
			return false, err.Error()
		}
		return end == true, "the scrollable terminal is not at the bottom"
	}
	s.Eventually(5*time.Second, atEnd)
	if _, err := live.Evaluate("el => { el.scrollTop = 0; }", nil); err != nil {
		t.Fatal(err)
	}
	jump := page.Role(playwright.AriaRoleButton, "Jump to latest")
	page.ExpectVisible(jump, "the terminal's jump button while scrolled up")
	if err := page.Playwright().SetViewportSize(620, 355); err != nil {
		t.Fatal(err)
	}
	page.ExpectVisible(jump, "the terminal stays paused after resize")
	tap(t, jump)
	s.Eventually(5*time.Second, atEnd)
}

func TestInboxTextFollowsUntilTheReaderScrollsUp(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	prompt := strings.Repeat("This reply has enough words to scroll. ", 85)
	id := spawn(t, s, "agent", prompt+"First ending.")
	lastReply(t, s, "agent", "ok: "+prompt+"First ending.")
	page := browser.Open(t, s, browser.Phone, "#/inbox/"+id)
	expect := playwright.NewPlaywrightAssertions(10_000)
	content := page.Role(playwright.AriaRoleRegion, "Reply text")
	page.ExpectIn(content, "First ending.", "the long reply")
	atEnd := func() bool {
		t.Helper()
		end, err := content.Evaluate("el => el.scrollHeight > el.clientHeight && el.scrollHeight - el.scrollTop - el.clientHeight < 4", nil)
		if err != nil {
			t.Fatal(err)
		}
		return end == true
	}
	if !atEnd() {
		t.Fatal("the reply did not open at the bottom")
	}
	if _, err := content.Evaluate("el => { el.scrollTop = 0; }", nil); err != nil {
		t.Fatal(err)
	}
	jump := page.Role(playwright.AriaRoleButton, "Jump to latest")
	page.ExpectVisible(jump, "the jump button when reading earlier text")
	page.Fill("Message claude", prompt+"New ending.")
	page.Press("Enter")
	page.ExpectIn(content, "New ending.", "the updated reply while scrolled up")
	if atEnd() {
		t.Fatal("new output pulled the reader to the bottom")
	}
	tap(t, jump)
	if err := expect.Locator(jump).ToBeHidden(); err != nil {
		t.Fatal(err)
	}
	if !atEnd() {
		t.Fatal("Jump to latest did not resume following")
	}
}

func TestNarrowPhoneKeepsDetailNamesAndActionsReadable(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	const name = "improve-mobile-session-list-and-agent-inbox"
	id := spawnWaiting(t, s, name, "write the file [ask]", api.AgentAwaitingApproval)
	phone := browser.Size{Width: 320, Height: 720, Phone: true}
	page := browser.Open(t, s, phone, "#/inbox/"+id)

	expectUnclippedHeading(t, page.Role(playwright.AriaRoleHeading, name))
	expectSideBySide(t, page.Role(playwright.AriaRoleButton, "Settle"), page.Role(playwright.AriaRoleButton, "Snooze 1h"))

	page.Goto(sessionRoute(t, s, name))
	expectUnclippedHeading(t, page.Role(playwright.AriaRoleHeading, name))
	expectSideBySide(t, page.Role(playwright.AriaRoleButton, "Remove…"), page.Playwright().GetByLabel("Category"))
	if err := page.Text("More").Tap(); err != nil {
		t.Fatal(err)
	}
	refresh := page.Role(playwright.AriaRoleButton, "Refresh project and PR")
	menuItem, err := refresh.BoundingBox()
	if err != nil || menuItem == nil || menuItem.X < 0 || menuItem.X+menuItem.Width > float64(phone.Width) {
		t.Fatalf("the More menu is not fully visible: item=%+v, error=%v", menuItem, err)
	}
}

func expectMajority(t *testing.T, content playwright.Locator, viewportHeight int) {
	t.Helper()
	box, err := content.BoundingBox()
	if err != nil || box == nil || box.Height <= float64(viewportHeight)/2 {
		t.Fatalf("output does not fill most of the phone: box=%+v, error=%v", box, err)
	}
}

func expectUnclippedHeading(t *testing.T, heading playwright.Locator) {
	t.Helper()
	fits, err := heading.Evaluate(`heading => heading.scrollWidth <= heading.clientWidth`, nil)
	if err != nil || fits != true {
		t.Fatalf("the heading's text is clipped: fits=%v, error=%v", fits, err)
	}
}

func expectSideBySide(t *testing.T, left, right playwright.Locator) {
	t.Helper()
	a, err := left.BoundingBox()
	if err != nil || a == nil {
		t.Fatalf("the first action is not visible: %v", err)
	}
	b, err := right.BoundingBox()
	if err != nil || b == nil {
		t.Fatalf("the second action is not visible: %v", err)
	}
	if a.Height < 44 || b.Height < 44 {
		t.Fatalf("actions are shorter than 44px: first=%.1fpx, second=%.1fpx", a.Height, b.Height)
	}
	if b.X < a.X+a.Width || b.Y >= a.Y+a.Height || a.Y >= b.Y+b.Height {
		t.Fatalf("actions are not side by side: first=%+v, second=%+v", a, b)
	}
}
