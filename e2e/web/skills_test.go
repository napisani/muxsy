package web_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/mxschmitt/playwright-go"

	"github.com/napisani/muxsy/e2e/browser"
)

func TestMobilePromptCompletionWorksInNewReplyAndFork(t *testing.T) {
	t.Parallel()
	s := world(t, `default_agent = "claude"`)
	writeSkill(t, filepath.Join(s.Home, ".claude", "skills"), "audit-code")

	page := browser.Open(t, s, browser.Phone, "#/new")
	page.Fill("Name", "skill-demo")
	prompt := page.Playwright().GetByLabel("Prompt", playwright.PageGetByLabelOptions{Exact: playwright.Bool(true)})
	page.Fill("Prompt", "/aud")
	option := page.Role(playwright.AriaRoleOption, "audit-code")
	if err := option.Tap(); err != nil {
		t.Fatal(err)
	}
	assertPrompt(t, prompt, "/audit-code ")
	page.Fill("Prompt", "/audit-code first")
	page.Press("Enter")
	page.ExpectRoute(sessionRoute(t, s, "skill-demo"))
	lastReply(t, s, "skill-demo", "ok: /audit-code first")

	tap(t, page.Role(playwright.AriaRoleButton, "Session actions"))
	page.Click(playwright.AriaRoleButton, "Text")
	reply := page.Playwright().GetByLabel("Message claude")
	if err := reply.Fill("before /CoD after"); err != nil {
		t.Fatal(err)
	}
	// Move the caret back into the token without losing the following text.
	if err := reply.Press("End"); err != nil {
		t.Fatal(err)
	}
	for range len(" after") {
		if err := reply.Press("ArrowLeft"); err != nil {
			t.Fatal(err)
		}
	}
	page.ExpectVisible(option, "the skill at the caret")
	if result := s.Muxsy("session", "set", "skill-demo", "alert", "session updated"); result.Code != 0 {
		t.Fatalf("set session alert: %s", result.Stderr)
	}
	page.Expect("session updated")
	page.Press("Tab")
	assertPrompt(t, reply, "before /audit-code after")
	page.Fill("Message claude", "Check this with /code")
	page.ExpectVisible(option, "the skill at the end of the reply")
	if err := option.Tap(); err != nil {
		t.Fatal(err)
	}
	assertPrompt(t, reply, "Check this with /audit-code ")
	page.Press("Enter")
	lastReply(t, s, "skill-demo", "ok: Check this with /audit-code")

	tap(t, page.Role(playwright.AriaRoleButton, "Session actions"))
	if err := page.Link("Fork…").Tap(); err != nil {
		t.Fatal(err)
	}
	page.Fill("Prompt", "/aud")
	if err := option.Tap(); err != nil {
		t.Fatal(err)
	}
	assertPrompt(t, prompt, "/audit-code ")
}

func TestNewPromptSwitchesSkillCatalogsWithTheAgent(t *testing.T) {
	t.Parallel()
	s := world(t, `default_agent = "claude"`)
	writeSkill(t, filepath.Join(s.Home, ".claude", "skills"), "audit-claude")
	writeSkill(t, filepath.Join(s.Home, ".agents", "skills"), "audit-codex")
	page := browser.Open(t, s, browser.Desktop, "#/new")
	prompt := page.Playwright().GetByLabel("Prompt", playwright.PageGetByLabelOptions{Exact: playwright.Bool(true)})
	page.Fill("Prompt", "/aud")
	page.ExpectVisible(page.Role(playwright.AriaRoleOption, "audit-claude"), "Claude's skill")
	page.Press("Escape")
	page.ExpectGone("audit-claude")
	assertPrompt(t, prompt, "/aud")
	page.Press("Tab")
	focused, err := page.Playwright().GetByLabel("Agent").Evaluate(`element => document.activeElement === element`, nil)
	if err != nil || focused != true {
		t.Fatalf("Tab after dismissing skills did not focus the Agent field: %v", err)
	}
	page.Choose("Agent", "codex")
	if err := prompt.Press("End"); err != nil {
		t.Fatal(err)
	}
	page.ExpectVisible(page.Role(playwright.AriaRoleOption, "audit-codex"), "Codex's skill")
	page.ExpectGone("audit-claude")
	page.Press("Tab")
	assertPrompt(t, prompt, "$audit-codex ")
}

func writeSkill(t *testing.T, root, name string) {
	t.Helper()
	dir := filepath.Join(root, name)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	body := "---\nname: " + name + "\ndescription: Check a change.\n---\n"
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func assertPrompt(t *testing.T, input playwright.Locator, want string) {
	t.Helper()
	got, err := input.InputValue()
	if err != nil || got != want {
		t.Fatalf("prompt = %q, want %q (error: %v)", got, want, err)
	}
}
