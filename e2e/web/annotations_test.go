package web_test

import (
	"encoding/json"
	"os"
	"path/filepath"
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
	write("keep this\nold behavior\n")
	commit := s.Command("git", "-C", root, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-qm", "source fixture")
	if output, err := s.Command("git", "-C", root, "add", "source.txt").CombinedOutput(); err != nil {
		t.Fatalf("add fixture: %v\n%s", err, output)
	}
	if output, err := commit.CombinedOutput(); err != nil {
		t.Fatalf("commit fixture: %v\n%s", err, output)
	}
	write("keep this\nnew behavior\n")
	prompt := "say **hello** again" + strings.Repeat(" and follow up", 160)
	spawned, err := s.Client().Spawn(t.Context(), api.SpawnParams{Kind: "claude", Name: "agent", Dir: root, Prompt: prompt})
	if err != nil {
		t.Fatal(err)
	}
	lastReply(t, s, "agent", "ok: "+prompt)
	page := browser.Open(t, s, browser.Phone, "#/inbox/"+spawned.Agent)
	need := playwright.NewPlaywrightAssertions(10_000)
	page.Expect("ok: say hello again")
	if _, err := page.Role(playwright.AriaRoleRegion, "Reply text").Evaluate(`region => {
		region.scrollTop = 0;
		const words = region.querySelector('p').firstChild;
		const bold = region.querySelector('strong').firstChild;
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
	tap(t, page.Role(playwright.AriaRoleButton, "Annotate HEAD line 2"))
	page.ExpectIn(editor, "old behavior", "the removed line")
	tap(t, page.Role(playwright.AriaRoleButton, "Select a line range"))
	tap(t, page.Role(playwright.AriaRoleButton, "End range at HEAD line 1"))
	page.ExpectIn(editor, "source.txt:1–2 · HEAD", "the selected HEAD range")
	page.Fill("Annotation", "Keep this context.")
	tap(t, page.Role(playwright.AriaRoleButton, "Add annotation"))
	tap(t, page.Role(playwright.AriaRoleButton, "2 unsent annotations"))
	page.Expect("Keep this context.")
	tap(t, page.Role(playwright.AriaRoleButton, "Edit annotation on Last reply"))
	page.Fill("Annotation", "Explain the greeting.")
	tap(t, page.Role(playwright.AriaRoleButton, "Save annotation"))
	tap(t, page.Role(playwright.AriaRoleButton, "Previous file"))
	tap(t, page.Role(playwright.AriaRoleLink, "Go to source: source.txt:1–2 · HEAD"))
	if err := need.Locator(page.Role(playwright.AriaRoleButton, "Annotate HEAD line 1")).ToBeFocused(); err != nil {
		t.Fatal(err)
	}
	if err := page.Playwright().SetViewportSize(1280, 620); err != nil {
		t.Fatal(err)
	}
	page.Click(playwright.AriaRoleLink, "Go to source: Last reply")
	if err := need.Locator(page.Role(playwright.AriaRoleRegion, "Reply text")).ToBeFocused(); err != nil {
		t.Fatal(err)
	}
	if _, err := page.Playwright().WaitForFunction(`() => {
		const region = document.querySelector('[aria-label="Reply text"]');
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
	page.Click(playwright.AriaRoleButton, "Send")
	lastReply(t, s, "agent", "ok: Review these together.")
	if err := need.Locator(page.Role(playwright.AriaRoleComplementary, "Draft annotations")).ToHaveCount(0); err != nil {
		t.Fatal(err)
	}
	want := "Review these together.\n\nAnnotations\n\n1. Last reply\n\n> say hello\n\nAnnotation: Explain the greeting.\n\n" +
		"2. \"source.txt\":1–2 · HEAD\n\n> keep this\n> old behavior\n\nAnnotation: Keep this context."
	assertLastPrompt(t, s.Home, 2, want)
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
	assertLastPrompt(t, s.Home, 3, "Review this.\nKeep the reference.\n\nAnnotations\n\n1. Last reply\n\n> hello\n\nAnnotation: Explain the greeting.")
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
	if _, err := page.Role(playwright.AriaRoleRegion, "Reply text").Evaluate(`region => {
		const words = region.querySelector('p').firstChild;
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
