//go:build muxsy_unbundled

package web_test

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/mxschmitt/playwright-go"
	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/e2e/browser"
)

func TestWebInstallsIndependentReaders(t *testing.T) {
	t.Parallel()
	src := t.TempDir()
	s, root := repoWorld(t, fmt.Sprintf("web = { default_web_ui = true, plugin_source = %q }\n", src))
	for name, body := range map[string]string{"first.txt": "first body\n", "second.txt": "second body\n", "third.txt": "third body\n"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	agent, err := s.Client().Spawn(t.Context(), api.SpawnParams{Kind: "claude", Name: "review", Dir: root, Prompt: "Review"})
	if err != nil {
		t.Fatal(err)
	}
	lastReply(t, s, "review", "ok: Review")
	route := "#/inbox/" + agent.Agent
	page := browser.Open(t, s, browser.Desktop, route)
	page.Fill("Message claude", "Keep this draft.")
	absent := func(title string) {
		t.Helper()
		if err := playwright.NewPlaywrightAssertions(1000).Locator(page.Role(playwright.AriaRoleLink, title)).ToHaveCount(0); err != nil {
			t.Fatalf("%s already installed: %v", title, err)
		}
	}
	absent("Files")
	absent("Changes")
	installPlugin(t, src, "plugins/files", "muxsy.files")
	page.Click(playwright.AriaRoleLink, "Files")
	absent("Changes")
	page.Click(playwright.AriaRoleButton, "first.txt, Implementation")
	page.Expect("first body")
	expectPageSDK(t, page)
	page.Click(playwright.AriaRoleButton, "Annotate worktree line 1")
	page.Fill("Annotation", "Keep this too.")
	page.Click(playwright.AriaRoleButton, "Add annotation")
	installPlugin(t, src, "plugins/changes", "muxsy.changes")
	page.Click(playwright.AriaRoleLink, "Changes")
	page.ExpectVisible(page.Role(playwright.AriaRoleRegion, "File diff"), "installed comparison reader")
	installPlugin(t, src, "examples/review-tools", "example.review-tools")
	page.Click(playwright.AriaRoleButton, "Show original tree")
	page.Expect("Show paths")
	page.Click(playwright.AriaRoleLink, "Files")
	page.Click(playwright.AriaRoleButton, "second.txt, Implementation")
	page.Click(playwright.AriaRoleButton, "Annotate worktree line 1")
	page.Fill("Annotation", "Check.")
	page.Click(playwright.AriaRoleButton, "Ask for tests")
	page.Click(playwright.AriaRoleButton, "Add annotation")
	page.Expect("What tests cover second.txt?")
	page.Goto(route)
	page.Click(playwright.AriaRoleButton, "More")
	page.Click(playwright.AriaRoleLink, "Compare files")
	page.Choose("First file", "first.txt")
	page.Choose("Second file", "second.txt")
	readers := page.Playwright().GetByRole(*playwright.AriaRoleRegion, playwright.PageGetByRoleOptions{Name: "File contents"})
	page.ExpectIn(readers.Nth(0), "first body", "first embedded file")
	page.ExpectIn(readers.Nth(1), "second body", "second embedded file")
	page.Choose("First file", "third.txt")
	page.ExpectIn(readers.Nth(0), "third body", "independent navigation")
	page.ExpectIn(readers.Nth(1), "second body", "other reader stayed in place")
	page.Expect("Keep this too.")
	if err := playwright.NewPlaywrightAssertions(5000).Locator(page.Role(playwright.AriaRoleTextbox, "Message claude")).ToHaveValue("Keep this draft."); err != nil {
		t.Fatal(err)
	}
}
