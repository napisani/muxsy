package web_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mxschmitt/playwright-go"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/e2e/browser"
	"github.com/napisani/muxsy/e2e/sandbox"
)

func TestTheLastReplyIsCopiedAsMarkdown(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	spawn(t, s, "agent", "say **hello**")
	lastReply(t, s, "agent", "ok: say **hello**")
	page := browser.Open(t, s, browser.Desktop, sessionRoute(t, s, "agent"))
	context := page.Playwright().Context()
	if err := context.GrantPermissions([]string{"clipboard-read", "clipboard-write"}); err != nil {
		t.Fatal(err)
	}
	copied := func(how string) {
		t.Helper()
		page.Click(playwright.AriaRoleButton, "Text")
		page.Click(playwright.AriaRoleButton, "Copy reply")
		page.ExpectVisible(page.Text("Copied"), how)
		if got := page.Eval(`() => navigator.clipboard.readText()`, nil); got != "ok: say **hello**" {
			t.Fatalf("%s: the clipboard has %q", how, got)
		}
	}
	copied("over a trusted connection")

	// A page another host serves over plain HTTP is not a secure context.
	page.Eval(`() => navigator.clipboard.writeText("before")`, nil)
	page.Eval(`() => Object.defineProperty(window, "isSecureContext", { value: false })`, nil)
	copied("over plain HTTP")
}

func TestTheChatIsResizedBesideAWidget(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	id := spawnReplied(t, s)
	if _, err := s.Client().OpenWidget(t.Context(), api.WidgetOpenParams{Run: id, Title: "Choices", HTML: "<p>Blue</p>"}); err != nil {
		t.Fatal(err)
	}
	page := browser.Open(t, s, browser.Size{Width: 1600, Height: 800}, sessionRoute(t, s, "agent"))
	page.Click(playwright.AriaRoleButton, "Text")
	widget := page.Role(playwright.AriaRoleComplementary, "Choices")
	page.ExpectVisible(widget, "the widget beside the chat")
	left := func() float64 {
		t.Helper()
		box, err := widget.BoundingBox()
		if err != nil || box == nil {
			t.Fatalf("the widget has no box: %v", err)
		}
		return box.X
	}
	handle := page.Role(playwright.AriaRoleSeparator, "Chat width")
	box, err := handle.BoundingBox()
	if err != nil || box == nil {
		t.Fatalf("the handle has no box: %v", err)
	}
	before := left()
	mouse := page.Playwright().Mouse()
	x, y := box.X+box.Width/2, box.Y+box.Height/2
	// The way there crosses the widget's frame, which must not take the drag.
	for _, step := range []func() error{
		func() error { return mouse.Move(x, y) },
		func() error { return mouse.Down() },
		func() error { return mouse.Move(x+200, y, playwright.MouseMoveOptions{Steps: playwright.Int(8)}) },
		func() error { return mouse.Move(x+150, y, playwright.MouseMoveOptions{Steps: playwright.Int(4)}) },
		func() error { return mouse.Up() },
	} {
		if err := step(); err != nil {
			t.Fatal(err)
		}
	}
	s.Eventually(5*time.Second, func() (bool, string) {
		settings, err := s.Client().UIGet(t.Context(), "web")
		return err == nil && settings["chat_width"] != "", "waiting for the width to be saved"
	})
	moved := left()
	if moved-before < 148 || moved-before > 152 {
		t.Fatalf("dragging 150px moved the widget by %.0f", moved-before)
	}
	page.Reload()
	page.ExpectVisible(widget, "the widget after a reload")
	if now := left(); now != moved {
		t.Fatalf("a reload moved it from %.0f to %.0f", moved, now)
	}
	if err := handle.Dblclick(); err != nil {
		t.Fatal(err)
	}
	s.Eventually(5*time.Second, func() (bool, string) { return left() == before, "a double-click goes back to the usual width" })
}

// Each agent keeps its conversation its own way, and the page shows them alike.
func TestEveryAgentsConversationIsShown(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"claude", "pi", "codex", "devin", "antigravity", "opencode"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			s := world(t, "")
			first := "[shell echo looked] is it fixed?"
			if _, err := s.Client().Spawn(t.Context(), api.SpawnParams{Kind: kind, Name: "agent", Prompt: first}); err != nil {
				t.Fatal(err)
			}
			answered := func(prompt, answer string) {
				t.Helper()
				s.Eventually(20*time.Second, func() (bool, string) {
					page, err := s.Client().History(t.Context(), api.HistoryParams{Agent: agentOf(t, s, "agent").ID})
					if err != nil || len(page.Turns) == 0 {
						return false, fmt.Sprintf("the conversation: %+v %v", page, err)
					}
					last := page.Turns[len(page.Turns)-1]
					return last.Prompt == prompt && last.Answer == answer, fmt.Sprintf("the last turn: %+v", last)
				})
			}
			answered(first, "ok: is it fixed? (shell: looked)")
			page := browser.Open(t, s, browser.Desktop, sessionRoute(t, s, "agent"))
			page.Click(playwright.AriaRoleButton, "Text")
			messages := page.Role(playwright.AriaRoleRegion, "Messages")
			page.ExpectIn(messages, "ok: is it fixed? (shell: looked)", "the answer")
			work := messages.Locator("summary")
			if err := work.Click(); err != nil {
				t.Fatal(err)
			}
			page.ExpectIn(messages.Locator("details"), "echo looked", "the step it took")

			if err := page.Playwright().GetByLabel("Message " + kind).Fill("and the docs?"); err != nil {
				t.Fatal(err)
			}
			page.Press("Enter")
			page.ExpectIn(messages, "ok: and the docs?", "the next turn, without a reload")
			page.ExpectIn(messages, "ok: is it fixed?", "the turn before it")
			answered("and the docs?", "ok: and the docs?")
		})
	}
}

// What runs now is read at a glance, whole, and folds away once it is answered.
func TestTheStepUnderWayIsShownWhole(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	id := spawnReplied(t, s)
	command := "sleep 6; echo " + strings.Repeat("a-long-argument ", 30) + "the-end"
	spoken := "[shell " + command + "] check it"
	if _, err := s.Client().Send(t.Context(), api.SendParams{Agent: id, Text: spoken}); err != nil {
		t.Fatal(err)
	}
	page := browser.Open(t, s, browser.Desktop, sessionRoute(t, s, "agent"))
	page.Click(playwright.AriaRoleButton, "Text")
	work := page.Role(playwright.AriaRoleRegion, "Messages").Locator("article").Last().Locator("details")
	step := work.Locator(`[aria-current="step"]`)
	page.ExpectVisible(step, "the step under way")
	page.ExpectIn(step, command, "all of its command")
	fits, err := step.Locator("span").Evaluate(`text => text.scrollWidth <= text.clientWidth && text.clientHeight > 2 * parseFloat(getComputedStyle(text).lineHeight)`, nil)
	if err != nil || fits != true {
		t.Fatalf("the command wraps in its column: %v %v", fits, err)
	}
	need := playwright.NewPlaywrightAssertions(20000)
	if err := need.Locator(step).ToHaveCount(0); err != nil {
		t.Fatalf("the steps of an answered turn stay open: %v", err)
	}
	if err := need.Locator(work).Not().ToHaveAttribute("open", ""); err != nil {
		t.Fatal(err)
	}
}

func TestOlderMessagesLoadWithoutMovingWhatIsRead(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	id := spawnReplied(t, s)
	transcript := agentRecord(t, s, id)
	file, err := os.OpenFile(transcript, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	const turns = 40
	at := time.Now()
	for turn := range turns {
		at = at.Add(time.Second)
		when, place := at.UTC().Format(time.RFC3339Nano), 3+2*turn
		_, _ = fmt.Fprintf(file, `{"type":"user","uuid":"%d","parentUuid":"%d","timestamp":%q,"message":{"role":"user","content":"question %d"}}`+"\n", place, place-1, when, turn+1)
		_, _ = fmt.Fprintf(file, `{"type":"assistant","uuid":"%d","parentUuid":"%d","timestamp":%q,"message":{"role":"assistant","stop_reason":"end_turn","content":[{"type":"text","text":"answer %d"}]}}`+"\n", place+1, place, when, turn+1)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	page := browser.Open(t, s, browser.Desktop, sessionRoute(t, s, "agent"))
	page.Click(playwright.AriaRoleButton, "Text")
	messages := page.Role(playwright.AriaRoleRegion, "Messages")
	page.ExpectIn(messages, "answer 40", "the latest turn")
	// Each older page keeps the turn at the top where it is, until the first.
	moved, err := messages.Evaluate(`async region => {
		const first = () => region.querySelector("article");
		for (let pages = 0; region.querySelector(":scope > button") && pages < 20; pages++) {
			const reading = first(), id = reading.dataset.turn;
			region.scrollTop = 0;
			const before = reading.getBoundingClientRect().top;
			for (let waited = 0; first().dataset.turn === id && waited < 100; waited++) await new Promise(done => setTimeout(done, 50));
			const after = region.querySelector('[data-turn="' + id + '"]').getBoundingClientRect().top;
			if (Math.abs(after - before) > 2) return "a turn moved from " + before + " to " + after;
		}
		return region.querySelectorAll("article").length + " turns";
	}`, nil)
	if err != nil || moved != "41 turns" {
		t.Fatalf("scrolling up: %v %v", moved, err)
	}
	page.ExpectIn(messages, "say hello", "the first prompt")
}

func TestAPromptFromAnotherAgentSaysSo(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	spawnReplied(t, s)
	sender := spawn(t, s, "sender", "[shell muxsy agent send agent 'any news?'] pass it on")
	page := browser.Open(t, s, browser.Desktop, sessionRoute(t, s, "agent"))
	page.Click(playwright.AriaRoleButton, "Text")
	messages := page.Role(playwright.AriaRoleRegion, "Messages")
	page.ExpectIn(messages, "Agent "+sender, "who sent it")
	// The fake's answer repeats what it was sent, wrapping and all.
	prompt := messages.Locator("article").Last().Locator(":scope > div").First()
	if text, err := prompt.TextContent(); err != nil || !strings.HasPrefix(text, "any news?Agent "+sender) {
		t.Fatalf("what it wrote: %v\n%s", err, text)
	}
}

func TestAnAgentWhoseRecordCannotBeReadShowsItsLastReply(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	id := spawnReplied(t, s)
	if err := os.WriteFile(agentRecord(t, s, id), []byte("{\"a\":\"format from the future\"}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	page := browser.Open(t, s, browser.Desktop, sessionRoute(t, s, "agent"))
	page.Click(playwright.AriaRoleButton, "Text")
	page.ExpectVisible(page.Role(playwright.AriaRoleNote, ""), "why there is no conversation")
	page.ExpectIn(page.Role(playwright.AriaRoleRegion, "Last reply"), "ok: say hello", "the reply all the same")
}

func TestAConversationStaysThroughAReadThatFails(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	id := spawnReplied(t, s)
	page := browser.Open(t, s, browser.Desktop, sessionRoute(t, s, "agent"))
	page.Click(playwright.AriaRoleButton, "Text")
	messages := page.Role(playwright.AriaRoleRegion, "Messages")
	page.ExpectIn(messages, "ok: say hello", "the conversation")
	record := agentRecord(t, s, id)
	whole, err := os.ReadFile(record)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(record, []byte("{\"half\":\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := playwright.NewPlaywrightAssertions(30_000).Locator(messages.GetByText("Not up to date")).ToBeVisible(); err != nil {
		t.Fatal(err)
	}
	page.ExpectIn(messages, "ok: say hello", "what was read before")
	if err := os.WriteFile(record, whole, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := playwright.NewPlaywrightAssertions(15_000).Locator(messages.GetByText("Not up to date")).ToHaveCount(0); err != nil {
		t.Fatalf("a read that works again: %v", err)
	}
}

// agentRecord is the session file of the Claude running as id.
func agentRecord(t *testing.T, s *sandbox.Sandbox, id string) string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(s.Home, ".claude", "projects", "*", "*.jsonl"))
	if err != nil || len(files) != 1 {
		t.Fatalf("%s's session file: %q %v", id, files, err)
	}
	return files[0]
}
