package web_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mxschmitt/playwright-go"
	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/e2e/browser"
)

func TestWebChangesReviewThePanesWorktree(t *testing.T) {
	t.Parallel()
	s, root := repoWorld(t, "")
	write := func(name, contents string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	git := func(args ...string) {
		t.Helper()
		if output, err := s.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, output)
		}
	}
	write("source.ts", "const stable = 1;\nconst value = 'old';\n")
	write("large.txt", "original\n")
	git("add", "source.ts", "large.txt")
	git("-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-qm", "source fixture")
	write("large.txt", strings.Repeat("generated fixture row\n", 60_000))
	write("source.ts", "const stable = 1;\nconst value = 'new';\n")
	git("add", "source.ts")
	write("source.ts", "const stable = 1;\nconst value = 'new';\nconst followup = 'unstaged';\n")
	write("guide.md", "Document the new value.\n")
	s.Tmux("new-session", "-d", "-s", "changes", "-c", root)
	page := browser.Open(t, s, browser.Phone, sessionRoute(t, s, "changes"))
	tap(t, page.Role(playwright.AriaRoleLink, "Changes"))
	page.ExpectVisible(page.Role(playwright.AriaRoleHeading, "Changes"), "the Changes view")
	tap(t, page.Role(playwright.AriaRoleButton, "Files (4)"))
	if err := page.Playwright().GetByTitle("large.txt").Tap(); err != nil {
		t.Fatal(err)
	}
	page.Expect("This file exceeds the diff preview limit.")
	tap(t, page.Role(playwright.AriaRoleButton, "Files (4)"))
	page.Fill("File name or path", "source.ts")
	if err := page.Playwright().GetByTitle("source.ts").Tap(); err != nil {
		t.Fatal(err)
	}
	patch := page.Role(playwright.AriaRoleRegion, "File diff")
	page.ExpectIn(patch, "const value = 'old';", "the HEAD row")
	page.ExpectIn(patch, "const value = 'new';", "the staged row")
	page.ExpectIn(patch, "const followup = 'unstaged';", "the unstaged row")
	tap(t, page.Role(playwright.AriaRoleButton, "Mark viewed"))
	page.Reload()
	page.ExpectVisible(page.Role(playwright.AriaRoleButton, "Files (4)"), "the reloaded changed files")
	tap(t, page.Role(playwright.AriaRoleButton, "Files (4)"))
	if err := page.Playwright().GetByTitle("source.ts").Tap(); err != nil {
		t.Fatal(err)
	}
	page.ExpectVisible(page.Role(playwright.AriaRoleButton, "Viewed"), "the saved Viewed mark when the patch loads")
	tap(t, page.Role(playwright.AriaRoleButton, "Files (4)"))
	if err := page.Text("Filters").Click(); err != nil {
		t.Fatal(err)
	}
	page.Fill("Contains (regex, smart case)", "[")
	page.ExpectIn(page.Role(playwright.AriaRoleComplementary, "Changed files"), "No matching files.", "no unfiltered results after an invalid regex")
	tap(t, page.Role(playwright.AriaRoleButton, "Back to diff"))
	page.Expect("Content search failed: invalid content search regular expression")
	tap(t, page.Role(playwright.AriaRoleButton, "Files (0)"))
	page.Fill("Contains (regex, smart case)", "document")
	expect := playwright.NewPlaywrightAssertions(10_000)
	if err := expect.Locator(page.Playwright().GetByTitle("source.ts")).ToHaveCount(0); err != nil {
		t.Fatal(err)
	}
	if err := page.Playwright().GetByTitle("guide.md").Tap(); err != nil {
		t.Fatal(err)
	}
	page.ExpectIn(patch, "Document the new value.", "the untracked file")
	if err := page.Playwright().SetViewportSize(820, 900); err != nil {
		t.Fatal(err)
	}
	page.ExpectVisible(page.Role(playwright.AriaRoleComplementary, "Changed files"), "the tablet's persistent tree")
	page.ExpectIn(patch, "Document the new value.", "the same file after resizing")
	if err := page.Playwright().SetViewportSize(1280, 800); err != nil {
		t.Fatal(err)
	}
	page.ExpectIn(patch, "Before · HEAD", "the desktop split diff")
	page.Click(playwright.AriaRoleButton, "Use unified")
	page.ExpectGone("Before · HEAD")

	var refused api.SessionChanges
	other := session(t, s, "alpha")
	selected := session(t, s, "changes")
	err := s.Client().Call(t.Context(), api.MethodSessionChanges, api.SessionChangesParams{Session: selected.ShortID, Pane: other.Windows[0].Panes[0].ID}, &refused)
	var invalid *api.Error
	if !errors.As(err, &invalid) || invalid.Code != api.CodeInvalidParams {
		t.Fatalf("another session's pane was not rejected: %v", err)
	}
}
