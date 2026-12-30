package web_test

import (
	"slices"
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

func TestMobileHostPickerOpensAtItsField(t *testing.T) {
	t.Parallel()
	page := browser.Open(t, world(t, ""), browser.Size{Width: 400, Height: 781, Phone: true}, "#/settings")
	host := page.Role(playwright.AriaRoleCombobox, "Host")
	supported, err := host.Evaluate(`() => CSS.supports("appearance: base-select") && CSS.supports("selector(::picker(select))")`, nil)
	if err != nil {
		t.Fatal(err)
	}
	if supported != true {
		t.Skip("the operating system draws this browser's select picker")
	}
	tap(t, host)
	anchored, err := host.Evaluate(`field => {
		const trigger = field.getBoundingClientRect();
		const first = field.options[0].getBoundingClientRect();
		return first.height >= 44 && first.left < trigger.right && first.right > trigger.left &&
			first.top >= trigger.bottom && first.top <= trigger.bottom + 8;
	}`, nil)
	if err != nil || anchored != true {
		t.Fatalf("the Host options did not open against their field with touch targets: %v, %v", anchored, err)
	}
	page.Press("Escape")
	page.ExpectRoute("#/settings")
}

func TestPhoneSessionContainsFocusAndReturnsItOnEscape(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	page := browser.Open(t, s, browser.Phone, "#/sessions")
	opener := page.Link("beta")
	if err := opener.Focus(); err != nil {
		t.Fatal(err)
	}
	page.Press("Enter")
	page.ExpectRoute(sessionRoute(t, s, "beta"))
	expect := playwright.NewPlaywrightAssertions(5000)
	closeButton := page.Role(playwright.AriaRoleButton, "Close")
	if err := expect.Locator(closeButton).ToBeFocused(); err != nil {
		t.Fatal(err)
	}
	// The dialog's last control comes with the terminal, and Tab wraps after it.
	page.ExpectVisible(page.Role(playwright.AriaRoleButton, "Type"), "the terminal's controls")
	page.Press("Shift+Tab")
	if err := expect.Locator(page.Locator("dialog[open] :focus")).ToBeVisible(); err != nil {
		t.Fatal(err)
	}
	page.Press("Tab")
	if err := expect.Locator(closeButton).ToBeFocused(); err != nil {
		t.Fatal(err)
	}
	page.Press("Escape")
	if err := expect.Locator(opener).ToBeFocused(); err != nil {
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
	if err := expect.Locator(terminal).ToBeHidden(); err != nil {
		t.Fatal(err)
	}
	row := page.Link("agent")
	tap(t, row)
	page.ExpectRoute("#/inbox/" + id)
	reply := page.Role(playwright.AriaRoleRegion, "Conversation")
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

	tap(t, page.Role(playwright.AriaRoleButton, "Session actions"))
	tap(t, page.Role(playwright.AriaRoleButton, "Pin"))
	page.ExpectVisible(page.Role(playwright.AriaRoleButton, "Unpin"), "the pin action in More")
	page.Press("Escape")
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
	tap(t, page.Role(playwright.AriaRoleLink, "Back to Inbox"))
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
	page := browser.Open(t, s, browser.Size{Width: 834, Height: 1112, Phone: true}, "#/inbox")
	expect := playwright.NewPlaywrightAssertions(10_000)
	draft := page.Role(playwright.AriaRoleTextbox, "Message claude")
	row := page.Link("agent")
	page.Fill("Message claude", "an unsent draft")
	page.ExpectRoute(route)
	for _, size := range []struct {
		width, height int
		split         bool
	}{{640, 360, false}, {799, 900, false}, {800, 900, true}, {834, 1112, true}, {844, 390, false}, {1199, 800, true}, {1200, 800, true}, {320, 640, false}} {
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

func TestTabletSwitchingToTerminalAndBackKeepsScrollInTheOutput(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	prompt := strings.Repeat("Long tablet reply. ", 220) + "Last line."
	id := spawn(t, s, "agent", prompt)
	lastReply(t, s, "agent", "ok: "+prompt)
	page := browser.Open(t, s, browser.Size{Width: 834, Height: 700, Phone: true}, "#/inbox/"+id)
	reply := page.Role(playwright.AriaRoleRegion, "Messages")
	live := page.Role(playwright.AriaRoleRegion, "claude in agent's terminal")
	draft := page.Role(playwright.AriaRoleTextbox, "Message claude")
	page.ExpectIn(reply, "Last line.", "the long reply")
	page.Fill("Message claude", "keep this draft")

	for _, size := range []struct {
		width, height int
	}{{834, 700}, {1024, 520}, {720, 470}} {
		if err := page.Playwright().SetViewportSize(size.width, size.height); err != nil {
			t.Fatal(err)
		}
		tap(t, page.Role(playwright.AriaRoleButton, "Terminal"))
		page.Expect("Live · select Type to use the pane")
		// The last round's typing fitted the pane to the page, and releasing that may come late.
		s.Eventually(10*time.Second, func() (bool, string) {
			s.Tmux("resize-window", "-x", "200", "-y", "120", "-t", "agent")
			tall, err := live.Evaluate(`el => el.scrollHeight > el.clientHeight + 1`, nil)
			return err == nil && tall == true, "the terminal is not taller than its frame"
		})
		page.ExpectIn(live, "Long tablet reply.", "the tall terminal")
		expectLocalScroll(t, live)
		tap(t, page.Role(playwright.AriaRoleButton, "Type"))
		keys := page.Role(playwright.AriaRoleGroup, "Keys")
		page.ExpectVisible(keys, "touch keys while typing")
		// Mobile keyboards can resize just the visual viewport, not the CSS viewport.
		if _, err := page.Playwright().Evaluate(`() => {
			const viewport = window.visualViewport;
			Object.defineProperties(viewport, {
				height: { configurable: true, value: innerHeight - 180 },
				offsetTop: { configurable: true, value: 24 },
			});
			viewport.dispatchEvent(new Event("resize"));
		}`); err != nil {
			t.Fatal(err)
		}
		if fits, err := keys.Evaluate(`el => el.getBoundingClientRect().bottom <= visualViewport.offsetTop + visualViewport.height + 1`, nil); err != nil || fits != true {
			t.Fatalf("%d×%d: terminal keys fall outside the viewport above the keyboard: %v (%v)", size.width, size.height, fits, err)
		}
		tap(t, page.Role(playwright.AriaRoleButton, "Text"))
		if _, err := page.Playwright().Evaluate(`() => {
			const viewport = window.visualViewport;
			delete viewport.height;
			delete viewport.offsetTop;
			viewport.dispatchEvent(new Event("resize"));
		}`); err != nil {
			t.Fatal(err)
		}
		page.ExpectIn(reply, "Last line.", "the text view after typing in the terminal")
		expectLocalScroll(t, reply)
		assert := playwright.NewPlaywrightAssertions(5000).Locator(draft)
		if err := assert.ToHaveValue("keep this draft"); err != nil {
			t.Fatal(err)
		}
		if err := assert.ToBeInViewport(playwright.LocatorAssertionsToBeInViewportOptions{Ratio: playwright.Float(1)}); err != nil {
			t.Fatal(err)
		}
	}
}

func expectLocalScroll(t *testing.T, output playwright.Locator) {
	t.Helper()
	result, err := output.Evaluate(`el => {
		const before = el.scrollTop;
		el.scrollTop = before > 0 ? 0 : el.scrollHeight;
		const moved = el.scrollTop !== before;
		const ancestors = [];
		for (let parent = el.parentElement; parent; parent = parent.parentElement) {
			const overflow = getComputedStyle(parent).overflowY;
			if (parent.scrollTop || (parent.scrollHeight > parent.clientHeight + 1 && overflow !== "clip")) {
				ancestors.push([parent.tagName, parent.scrollTop, parent.scrollHeight, parent.clientHeight]);
			}
		}
		const box = el.getBoundingClientRect();
		el.scrollTop = before;
		const fits = box.top >= 0 && box.bottom <= innerHeight + 1 && box.left >= 0 && box.right <= innerWidth + 1;
		return moved && !ancestors.length && fits ? null : { moved, ancestors, fits };
	}`, nil)
	if err != nil || result != nil {
		t.Fatalf("scroll must stay inside the output: %v (%v)", result, err)
	}
}

func TestLandscapeAgentActionsStayByTheirButton(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	id := spawnReplied(t, s)
	page := browser.Open(t, s, browser.Size{Width: 844, Height: 390, Phone: true}, "#/inbox/"+id)
	more := page.Role(playwright.AriaRoleButton, "Session actions")
	tap(t, more)
	page.ExpectVisible(page.Role(playwright.AriaRoleButton, "Pin"), "the agent actions")
	anchored, err := more.Evaluate(`button => {
		const trigger = button.getBoundingClientRect();
		const menu = button.popoverTargetElement.getBoundingClientRect();
		const gap = Math.max(menu.top - trigger.bottom, trigger.top - menu.bottom);
		return menu.left < trigger.right && menu.right > trigger.left && gap >= 0 && gap <= 8;
	}`, nil)
	if err != nil || anchored != true {
		t.Fatalf("the menu did not open against More: %v, %v", anchored, err)
	}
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
	content := page.Role(playwright.AriaRoleRegion, "Messages")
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
	s := world(t, "dev_feedback = true\n")
	const name = "improve-mobile-session-list-and-agent-inbox"
	id := spawnWaiting(t, s, name, "write the file [ask]", api.AgentAwaitingApproval)
	phone := browser.Size{Width: 320, Height: 720, Phone: true}
	page := browser.Open(t, s, phone, "#/inbox/"+id)

	heading := page.Role(playwright.AriaRoleHeading, name)
	expectSingleLineHeading(t, heading)
	tap(t, page.Playwright().Locator("button[title='Show agent details']"))
	details := page.Role(playwright.AriaRoleDialog, "Agent details")
	page.ExpectIn(details, "Waiting for input", "the approval wait")
	box, err := details.BoundingBox()
	if err != nil || box == nil || box.X != 0 || box.Width != float64(phone.Width) || box.Y+box.Height != float64(phone.Height) {
		t.Fatalf("agent details should be a bottom sheet: %+v, error=%v", box, err)
	}
	tap(t, page.Role(playwright.AriaRoleButton, "Close agent details"))
	page.ExpectRoute("#/inbox/" + id)
	if err := page.Playwright().SetViewportSize(393, 424); err != nil {
		t.Fatal(err)
	}
	tap(t, page.Role(playwright.AriaRoleButton, "Terminal"))
	expectSingleLineHeading(t, heading)
	if err := page.Playwright().SetViewportSize(phone.Width, phone.Height); err != nil {
		t.Fatal(err)
	}
	tap(t, page.Role(playwright.AriaRoleButton, "Session actions"))
	expectSideBySide(t, page.Role(playwright.AriaRoleButton, "Settle"), page.Role(playwright.AriaRoleButton, "Snooze 1h"))

	page.Goto(sessionRoute(t, s, name))
	expectSingleLineHeading(t, page.Role(playwright.AriaRoleHeading, name))
	trigger := page.Role(playwright.AriaRoleButton, "Session actions")
	page.ExpectVisible(page.Link("Changes"), "Changes outside the menu")
	tap(t, trigger)
	expectSideBySide(t, page.Role(playwright.AriaRoleButton, "Text"), page.Role(playwright.AriaRoleButton, "Terminal"))
	expectSideBySide(t, page.Role(playwright.AriaRoleButton, "Settle"), page.Role(playwright.AriaRoleButton, "Snooze 1h"))
	category := page.Playwright().GetByLabel("Category")
	page.ExpectVisible(category, "session category")
	menu := page.Role(playwright.AriaRoleGroup, "Session actions")
	refresh := menu.GetByRole(*playwright.AriaRoleButton, playwright.LocatorGetByRoleOptions{Name: "Refresh all session metadata"})
	expect := playwright.NewPlaywrightAssertions(5000)
	if err := expect.Locator(refresh).ToHaveCount(0); err != nil {
		t.Fatal(err)
	}
	menuItem, err := category.BoundingBox()
	if err != nil || menuItem == nil || menuItem.X < 0 || menuItem.X+menuItem.Width > float64(phone.Width) {
		t.Fatalf("the session menu is not fully visible: item=%+v, error=%v", menuItem, err)
	}
	tap(t, page.Role(playwright.AriaRoleButton, "Remove…"))
	page.Press("Escape")
	if err := expect.Locator(category).ToBeHidden(); err != nil {
		t.Fatal(err)
	}
	tap(t, trigger)
	page.ExpectVisible(page.Role(playwright.AriaRoleButton, "Remove…"), "dismissed confirmation")
	page.Press("Escape")
	page.ExpectRoute(sessionRoute(t, s, name))
	page.Goto("#/sessions")
	tap(t, page.Role(playwright.AriaRoleButton, "Session view options"))
	page.ExpectVisible(page.Role(playwright.AriaRoleButton, "Refresh all session metadata"), "list refresh")
}

func expectMajority(t *testing.T, content playwright.Locator, viewportHeight int) {
	t.Helper()
	box, err := content.BoundingBox()
	if err != nil || box == nil || box.Height <= float64(viewportHeight)/2 {
		t.Fatalf("output does not fill most of the phone: box=%+v, error=%v", box, err)
	}
}

func expectSingleLineHeading(t *testing.T, heading playwright.Locator) {
	t.Helper()
	var fits any
	var err error
	// A page just resized or opened is still laying itself out.
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		fits, err = heading.Evaluate(`heading => {
			const style = getComputedStyle(heading);
			return heading.clientWidth > 0 && heading.clientHeight <= Math.ceil(parseFloat(style.lineHeight))
				&& style.textOverflow === "ellipsis" && heading.title === heading.textContent;
		}`, nil)
		if err == nil && fits == true {
			return
		}
	}
	t.Fatalf("expected a one-line heading with its full name available: fits=%v, error=%v", fits, err)
}

// settledBoxes measures controls once two reads in a row agree: a page that is
// opening a menu or was just resized is still laying itself out.
func settledBoxes(t *testing.T, controls ...playwright.Locator) []playwright.Rect {
	t.Helper()
	read := func() []playwright.Rect {
		var boxes []playwright.Rect
		for _, control := range controls {
			box, err := control.BoundingBox(playwright.LocatorBoundingBoxOptions{Timeout: playwright.Float(5000)})
			if err != nil || box == nil {
				return nil
			}
			boxes = append(boxes, *box)
		}
		return boxes
	}
	last := read()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
		time.Sleep(100 * time.Millisecond)
		next := read()
		if next != nil && slices.Equal(last, next) {
			return next
		}
		last = next
	}
	t.Fatalf("the controls did not settle: %+v", last)
	return nil
}

func expectSideBySide(t *testing.T, left, right playwright.Locator) {
	t.Helper()
	boxes := settledBoxes(t, left, right)
	a, b := boxes[0], boxes[1]
	if a.Height < 44 || b.Height < 44 {
		t.Fatalf("actions are shorter than 44px: first=%.1fpx, second=%.1fpx", a.Height, b.Height)
	}
	if b.X < a.X+a.Width || b.Y >= a.Y+a.Height || a.Y >= b.Y+b.Height {
		t.Fatalf("actions are not side by side: first=%+v, second=%+v", a, b)
	}
}
