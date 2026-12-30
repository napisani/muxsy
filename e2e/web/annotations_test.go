package web_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mxschmitt/playwright-go"
	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/e2e/browser"
)

func TestWebSendsTextAndDiffAnnotationsInOneMessage(t *testing.T) {
	t.Parallel()
	s, root := repoWorld(t, "")
	path := filepath.Join(root, "source.txt")
	write := func(contents string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	context := strings.Repeat("unchanged\n", 38) + "outside the diff\nend of the file\n"
	write("keep this\nold behavior\n" + context)
	commit := s.Command("git", "-C", root, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-qm", "source fixture")
	if output, err := s.Command("git", "-C", root, "add", "source.txt").CombinedOutput(); err != nil {
		t.Fatalf("add fixture: %v\n%s", err, output)
	}
	if output, err := commit.CombinedOutput(); err != nil {
		t.Fatalf("commit fixture: %v\n%s", err, output)
	}
	base := gitHead(t, s, root)
	write("keep this\nnew behavior\n" + context)
	prompt := "say **hello** again" + strings.Repeat(" and follow up", 160)
	spawned, err := s.Client().Spawn(t.Context(), api.SpawnParams{Kind: "claude", Name: "agent", Dir: root, Prompt: prompt})
	if err != nil {
		t.Fatal(err)
	}
	lastReply(t, s, "agent", "ok: "+prompt)
	page := browser.Open(t, s, browser.Phone, "#/inbox/"+spawned.Agent)
	need := playwright.NewPlaywrightAssertions(10_000)
	page.Expect("ok: say hello again")
	if _, err := page.Role(playwright.AriaRoleRegion, "Messages").Evaluate(`region => {
		region.scrollTop = 0;
		const words = region.querySelector('[data-passage] p').firstChild;
		const bold = region.querySelector('[data-passage] strong').firstChild;
		window.getSelection().setBaseAndExtent(words, 4, bold, 5);
	}`, nil); err != nil {
		t.Fatal(err)
	}
	tap(t, page.Role(playwright.AriaRoleButton, "Annotate"))
	editor := page.Role(playwright.AriaRoleDialog, "New annotation")
	if err := need.Locator(editor.Locator("blockquote")).ToHaveText("say hello"); err != nil {
		t.Fatal(err)
	}
	page.Fill("Annotation", "Explain this wording.")
	tap(t, page.Role(playwright.AriaRoleButton, "Add annotation"))
	page.Fill("Message claude", "Review these together.")
	tap(t, page.Role(playwright.AriaRoleButton, "Terminal"))
	if err := need.Locator(page.Role(playwright.AriaRoleComplementary, "Draft annotations")).ToHaveCount(0); err != nil {
		t.Fatal(err)
	}
	tap(t, page.Role(playwright.AriaRoleButton, "Text"))
	tap(t, page.Role(playwright.AriaRoleLink, "Changes"))
	tap(t, page.Role(playwright.AriaRoleButton, "Files (2)"))
	tap(t, page.Playwright().GetByTitle("source.txt"))
	patch := page.Role(playwright.AriaRoleRegion, "File diff")
	removed := patch.GetByText("old behavior", playwright.LocatorGetByTextOptions{Exact: playwright.Bool(true)})
	tap(t, removed)
	if err := need.Locator(editor).ToHaveCount(0); err != nil {
		t.Fatalf("tapping text while reading opened the annotation editor: %v", err)
	}
	tap(t, page.Role(playwright.AriaRoleButton, "Comment on HEAD line 2"))
	page.ExpectIn(editor, "old behavior", "the removed line")
	tap(t, page.Role(playwright.AriaRoleButton, "Select a line range"))
	tap(t, patch.GetByText("keep this", playwright.LocatorGetByTextOptions{Exact: playwright.Bool(true)}))
	page.ExpectIn(editor, "source.txt:1–2 · HEAD", "the selected HEAD range")
	page.Fill("Annotation", "Keep this context.")
	tap(t, page.Role(playwright.AriaRoleButton, "Add annotation"))
	tap(t, page.Role(playwright.AriaRoleButton, "2 unsent annotations"))
	page.Expect("Keep this context.")
	tap(t, page.Role(playwright.AriaRoleButton, "Edit annotation on Reply"))
	page.Fill("Annotation", "Explain the greeting.")
	tap(t, page.Role(playwright.AriaRoleButton, "Save annotation"))
	tap(t, page.Role(playwright.AriaRoleButton, "Previous file"))
	tap(t, page.Role(playwright.AriaRoleLink, "Go to source: source.txt:1–2 · HEAD"))
	if err := need.Locator(patch.Locator(`[data-side="before"][data-line="1"]`)).ToBeFocused(); err != nil {
		t.Fatal(err)
	}
	if err := page.Playwright().SetViewportSize(1280, 620); err != nil {
		t.Fatal(err)
	}
	page.ExpectIn(patch, "After · worktree", "the split diff on desktop")
	page.Click(playwright.AriaRoleButton, "Annotate")
	added := patch.GetByText("new behavior", playwright.LocatorGetByTextOptions{Exact: playwright.Bool(true)})
	selectDiffText(t, page, added)
	if err := need.Locator(editor).ToHaveCount(0); err != nil {
		t.Fatalf("dragging to select diff text opened an annotation: %v", err)
	}
	if err := added.Click(); err != nil {
		t.Fatal(err)
	}
	page.ExpectIn(editor, "source.txt:2 · worktree", "the clicked worktree row")
	if err := editor.GetByRole(*playwright.AriaRoleButton, playwright.LocatorGetByRoleOptions{Name: "Cancel", Exact: playwright.Bool(true)}).Click(); err != nil {
		t.Fatal(err)
	}
	page.Click(playwright.AriaRoleButton, "Show later lines")
	first := page.Role(playwright.AriaRoleButton, "Annotate worktree line 41")
	last := page.Role(playwright.AriaRoleButton, "Annotate worktree line 42")
	if _, err := first.Evaluate(`element => element.scrollIntoView({block: "center"})`, nil); err != nil {
		t.Fatal(err)
	}
	dragGutter(t, page, first, last)
	page.ExpectIn(editor, "source.txt:41–42 · worktree", "the dragged range outside the original hunk")
	page.ExpectIn(editor, "outside the diff", "the original text of the range")
	if err := editor.GetByRole(*playwright.AriaRoleButton, playwright.LocatorGetByRoleOptions{Name: "Cancel", Exact: playwright.Bool(true)}).Click(); err != nil {
		t.Fatal(err)
	}
	page.Click(playwright.AriaRoleLink, "Go to source: Reply")
	if err := need.Locator(page.Role(playwright.AriaRoleRegion, "Messages")).ToBeFocused(); err != nil {
		t.Fatal(err)
	}
	if _, err := page.Playwright().WaitForFunction(`() => {
		const region = document.querySelector('[aria-label="Messages"]');
		const range = CSS.highlights.get('muxsy-annotation')?.values().next().value;
		if (!range || !region || region.scrollHeight <= region.clientHeight) return false;
		const excerpt = range.getBoundingClientRect();
		const viewport = region.getBoundingClientRect();
		return excerpt.top >= viewport.top && excerpt.bottom <= viewport.bottom;
	}`, nil); err != nil {
		t.Fatalf("jump to the excerpt stays visible after the reply loads: %v", err)
	}
	if err := need.Locator(page.Role(playwright.AriaRoleTextbox, "Message claude")).ToHaveValue("Review these together."); err != nil {
		t.Fatal(err)
	}
	// Identical lines at a new base must not silently take over an old note.
	if output, err := s.Command("git", "-C", root, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "--allow-empty", "-qm", "move base").CombinedOutput(); err != nil {
		t.Fatalf("move base: %v\n%s", err, output)
	}
	page.Click(playwright.AriaRoleLink, "Go to source: source.txt:1–2 · HEAD")
	page.Expect("This annotation belongs to another comparison or a missing file.")
	page.Click(playwright.AriaRoleButton, "Send")
	lastReply(t, s, "agent", "ok: Review these together.")
	if err := need.Locator(page.Role(playwright.AriaRoleComplementary, "Draft annotations")).ToHaveCount(0); err != nil {
		t.Fatal(err)
	}
	want := "Review these together.\n\nAnnotations\n\n1. Reply\n\n> say hello\n\nAnnotation: Explain the greeting.\n\n" +
		"2. \"source.txt\":1–2 · HEAD\nComparison: " + base + " → live worktree\n\n> keep this\n> old behavior\n\nAnnotation: Keep this context."
	assertLastPrompt(t, s.Home, 2, want)
}

func dragGutter(t *testing.T, page *browser.Page, first, last playwright.Locator) {
	t.Helper()
	start, err := first.BoundingBox()
	if start == nil || err != nil {
		t.Fatalf("locate the first gutter: %v", err)
	}
	end, err := last.BoundingBox()
	if end == nil || err != nil {
		t.Fatalf("locate the last gutter: %v", err)
	}
	mouse := page.Playwright().Mouse()
	if err := mouse.Move(start.X+start.Width/2, start.Y+start.Height/2); err != nil {
		t.Fatal(err)
	}
	if err := mouse.Down(); err != nil {
		t.Fatal(err)
	}
	if err := mouse.Move(end.X+end.Width/2, end.Y+end.Height/2, playwright.MouseMoveOptions{Steps: playwright.Int(5)}); err != nil {
		t.Fatal(err)
	}
	if err := mouse.Up(); err != nil {
		t.Fatal(err)
	}
}

func selectDiffText(t *testing.T, page *browser.Page, line playwright.Locator) {
	t.Helper()
	box, err := line.BoundingBox()
	if err != nil || box == nil {
		t.Fatalf("locate the diff line: %v", err)
	}
	mouse := page.Playwright().Mouse()
	y := box.Y + box.Height/2
	if err := mouse.Move(box.X+1, y); err != nil {
		t.Fatal(err)
	}
	if err := mouse.Down(); err != nil {
		t.Fatal(err)
	}
	if err := mouse.Move(box.X+40, y, playwright.MouseMoveOptions{Steps: playwright.Int(5)}); err != nil {
		t.Fatal(err)
	}
	if err := mouse.Up(); err != nil {
		t.Fatal(err)
	}
	if _, err := page.Playwright().WaitForFunction(`() => Boolean(window.getSelection()?.toString())`, nil); err != nil {
		t.Fatalf("dragging did not select diff text: %v", err)
	}
}

func TestWebKeepsAnAnnotationWhenTheQueuedSendLosesItsAgent(t *testing.T) {
	t.Parallel()
	s, root := repoWorld(t, "")
	if err := os.WriteFile(filepath.Join(root, "notes.txt"), []byte("proposed change\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	client := s.Client()
	s.Tmux("new-session", "-d", "-s", "review", "-c", root, "/bin/sh", "-c", `"$1"; exec /bin/sh`, "review", filepath.Join(s.Bin, "pi"))
	var agent api.Agent
	s.Eventually(15*time.Second, func() (bool, string) {
		agent = agentOf(t, s, "review")
		return agent.ID != "" && agent.PID > 0, "waiting for Pi in the review pane"
	})
	busy, err := client.Send(t.Context(), api.SendParams{Agent: agent.ID, Text: "keep working [slow 40s]"})
	if err != nil || busy.State == api.SendDropped {
		t.Fatalf("start a busy turn: %v (%s)", err, busy.State)
	}
	s.Eventually(15*time.Second, func() (bool, string) {
		return agentOf(t, s, "review").State == api.AgentWorking, "waiting for the turn to start"
	})
	held, err := client.Send(t.Context(), api.SendParams{Agent: agent.ID, Text: "next task"})
	if err != nil {
		t.Fatal(err)
	}
	page := browser.Open(t, s, browser.Phone, sessionRoute(t, s, "review"))
	tap(t, page.Role(playwright.AriaRoleLink, "Changes"))
	tap(t, page.Role(playwright.AriaRoleButton, "Files (2)"))
	tap(t, page.Playwright().GetByTitle("notes.txt"))
	tap(t, page.Role(playwright.AriaRoleButton, "Annotate"))
	tap(t, page.Role(playwright.AriaRoleButton, "Annotate worktree line 1"))
	page.Fill("Annotation", "Please keep this note.")
	tap(t, page.Role(playwright.AriaRoleButton, "Add annotation"))
	tap(t, page.Role(playwright.AriaRoleButton, "Queue"))
	queued := page.Role(playwright.AriaRoleList, "Queued messages")
	page.ExpectIn(queued, held.Text+"Waiting: the agent is busy", "the message ahead of it")
	page.ExpectIn(queued, "Annotation: Please keep this note.", "the annotated message")

	if output, err := s.Command("kill", "-TERM", strconv.Itoa(agent.PID)).CombinedOutput(); err != nil {
		t.Fatalf("exit the test agent without closing its session: %v\n%s", err, output)
	}
	page.Expect("Not sent: the agent is gone")
	need := playwright.NewPlaywrightAssertions(10_000)
	want := "Annotations\n\n1. \"notes.txt\":1 · worktree\nComparison: " + gitHead(t, s, root) + " → live worktree\n\n> proposed change\n\nAnnotation: Please keep this note."
	undelivered := page.Role(playwright.AriaRoleList, "Undelivered to "+agent.ID)
	page.ExpectIn(undelivered, want, "the whole message")
	if err := need.Locator(page.Role(playwright.AriaRoleButton, "Send")).ToHaveCount(0); err != nil {
		t.Fatal(err)
	}
	tap(t, page.Role(playwright.AriaRoleLink, "Back to session"))
	page.ExpectVisible(page.Role(playwright.AriaRoleDialog, "review"), "the same session after its agent exits")
	tap(t, page.Role(playwright.AriaRoleLink, "Changes"))
	page.ExpectIn(undelivered, want, "the message after leaving and returning")
	for range 2 {
		tap(t, undelivered.GetByRole(*playwright.AriaRoleButton).First())
	}
	if err := need.Locator(undelivered).ToHaveCount(0); err != nil {
		t.Fatal(err)
	}
}

func TestWebAnswersLiterallyWhileAnAnnotationIsPending(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	id := spawnReplied(t, s)
	page := browser.Open(t, s, browser.Desktop, "#/inbox/"+id)
	addGreetingAnnotation(t, page)
	sent, err := s.Client().Send(t.Context(), api.SendParams{Agent: id, Text: "pick a file [question]"})
	if err != nil || sent.State == api.SendDropped {
		t.Fatalf("ask a question: %+v, %v", sent, err)
	}
	page.Expect("Waiting for your answer")
	page.Fill("Answer claude", "2")
	page.Click(playwright.AriaRoleButton, "Answer")
	lastReply(t, s, "agent", "ok: pick a file (chose other.txt)")
	page.ExpectIn(page.Role(playwright.AriaRoleComplementary, "Draft annotations"), "Explain the greeting.", "the unsent annotation")
	page.Fill("Message claude", "Review this.\nKeep the reference.")
	page.Click(playwright.AriaRoleButton, "Send")
	lastReply(t, s, "agent", "ok: Review this.")
	assertLastPrompt(t, s.Home, 3, "Review this.\nKeep the reference.\n\nAnnotations\n\n1. Reply\n\n> hello\n\nAnnotation: Explain the greeting.")
}

func TestWebSendsOnlyTheSelectedAgentsAnnotatedDraft(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	first := spawnReplied(t, s)
	second, err := s.Client().Spawn(t.Context(), api.SpawnParams{Kind: "pi", Name: "second", Prompt: "another conversation"})
	if err != nil {
		t.Fatal(err)
	}
	lastReply(t, s, "second", "ok: another conversation")
	page := browser.Open(t, s, browser.Desktop, "#/inbox/"+first)
	addGreetingAnnotation(t, page)
	page.Fill("Message claude", "For the first agent.")
	page.Goto("#/inbox/" + second.Agent)
	need := playwright.NewPlaywrightAssertions(10_000)
	if err := need.Locator(page.Role(playwright.AriaRoleTextbox, "Message pi")).ToHaveValue(""); err != nil {
		t.Fatal(err)
	}
	page.Fill("Message pi", "For the second agent.")
	page.Goto("#/inbox/" + first)
	page.Expect("Explain the greeting.")
	page.Click(playwright.AriaRoleButton, "Send")
	lastReply(t, s, "agent", "ok: For the first agent.")
	assertLastPrompt(t, s.Home, 2, "For the first agent.\n\nAnnotations\n\n1. Reply\n\n> hello\n\nAnnotation: Explain the greeting.")
	page.Goto("#/inbox/" + second.Agent)
	if err := need.Locator(page.Role(playwright.AriaRoleTextbox, "Message pi")).ToHaveValue("For the second agent."); err != nil {
		t.Fatal(err)
	}
	page.Click(playwright.AriaRoleButton, "Send")
	lastReply(t, s, "second", "ok: For the second agent.")
}

func TestWebKeepsAnUnsentDraftWhenPairingAgain(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	id := spawnReplied(t, s)
	page := browser.Open(t, s, browser.Desktop, "#/inbox/"+id)
	addGreetingAnnotation(t, page)
	page.Fill("Message claude", "Keep this draft.")
	if result := s.Muxsy("host", "revoke", "browser"); result.Code != 0 {
		t.Fatalf("revoke: %s", result.Stderr)
	}
	page.Expect("pairing was revoked")
	var code api.PairCode
	if err := s.Client().Call(t.Context(), api.MethodPairCreate, api.PairCreateParams{Label: "browser", Kind: api.PairBrowser}, &code); err != nil {
		t.Fatalf("new code: %v", err)
	}
	page.Fill("Pairing code", code.Code)
	page.Click(playwright.AriaRoleButton, "Pair this browser")
	page.ExpectIn(page.Role(playwright.AriaRoleComplementary, "Draft annotations"), "Explain the greeting.", "the preserved annotation")
	need := playwright.NewPlaywrightAssertions(float64((10 * time.Second).Milliseconds()))
	if err := need.Locator(page.Role(playwright.AriaRoleTextbox, "Message claude")).ToHaveValue("Keep this draft."); err != nil {
		t.Fatal(err)
	}
}

func addGreetingAnnotation(t *testing.T, page *browser.Page) {
	t.Helper()
	page.Expect("ok: say hello")
	if _, err := page.Role(playwright.AriaRoleRegion, "Messages").Evaluate(`region => {
		const words = region.querySelector('[data-passage] p').firstChild;
		window.getSelection().setBaseAndExtent(words, 8, words, 13);
	}`, nil); err != nil {
		t.Fatal(err)
	}
	page.Click(playwright.AriaRoleButton, "Annotate")
	page.Fill("Annotation", "Explain the greeting.")
	page.Click(playwright.AriaRoleButton, "Add annotation")
}

func assertLastPrompt(t *testing.T, home string, count int, want string) {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(home, ".claude", "projects", "*", "*.jsonl"))
	if err != nil || len(files) != 1 {
		t.Fatalf("expected one fake Claude transcript: %v (%v)", files, err)
	}
	transcript, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	var prompts []string
	for line := range strings.SplitSeq(strings.TrimSpace(string(transcript)), "\n") {
		if !strings.Contains(line, `"role":"user"`) {
			continue
		}
		var turn struct {
			Message struct{ Content string }
		}
		if err := json.Unmarshal([]byte(line), &turn); err != nil {
			t.Fatal(err)
		}
		prompts = append(prompts, turn.Message.Content)
	}
	if len(prompts) != count || prompts[count-1] != want {
		t.Fatalf("expected %d prompts ending with %q; got %q", count, want, prompts)
	}
}
