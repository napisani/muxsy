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

func TestWebReviewsExpandedContextAndTheFullFile(t *testing.T) {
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
	original := "Needle at the beginning\n" + strings.Repeat("filler\n", 90) + "value before\n" + strings.Repeat("filler\n", 90) + "Needle at the end\n"
	write("old.txt", original)
	git("add", "old.txt")
	git("-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-qm", "context fixture")
	git("mv", "old.txt", "a-new.txt")
	updated := strings.Replace(original, "value before", "value after", 1)
	write("a-new.txt", updated)
	write("z-last.md", "different file\n")
	s.Tmux("new-session", "-d", "-s", "full-context", "-c", root)
	page := browser.Open(t, s, browser.Desktop, sessionRoute(t, s, "full-context"))
	page.Click(playwright.AriaRoleLink, "Changes")
	if err := page.Playwright().GetByTitle("a-new.txt").Click(); err != nil {
		t.Fatal(err)
	}
	patch := page.Role(playwright.AriaRoleRegion, "File diff")
	page.ExpectIn(patch, "value after", "the changed line")
	page.ExpectGone("Needle at the beginning")
	page.Click(playwright.AriaRoleButton, "Mark viewed")
	choose := func(mode string) {
		t.Helper()
		if _, err := page.Playwright().GetByLabel("File view").SelectOption(playwright.SelectOptionValues{Values: &[]string{mode}}); err != nil {
			t.Fatal(err)
		}
	}
	write("a-new.txt", strings.Replace(updated, "Needle at the end", "New edit at the end", 1))
	choose("context")
	page.Expect("The file no longer matches this comparison. Refresh before opening more context.")
	choose("diff")
	write("a-new.txt", updated)
	choose("context")
	page.ExpectVisible(page.Role(playwright.AriaRoleButton, "Show previous 50"), "the leading context expander")
	page.Click(playwright.AriaRoleButton, "Show previous 50")
	page.Fill("Find in file", "needle")
	page.Expect("1 of 2 matches")
	page.Click(playwright.AriaRoleButton, "Next match")
	page.Expect("2 of 2 matches")
	page.Click(playwright.AriaRoleButton, "Previous match")
	page.Expect("1 of 2 matches")
	choose("HEAD")
	page.ExpectIn(patch, "Needle at the beginning", "the beginning of HEAD")
	page.ExpectIn(patch, "value before", "the original line")
	page.ExpectGone("value after")
	choose("worktree")
	page.ExpectIn(patch, "value after", "the current line")
	page.ExpectIn(patch, "Needle at the end", "the end of the worktree file")
	page.ExpectVisible(page.Role(playwright.AriaRoleButton, "Viewed"), "the same Viewed mark in full file mode")
	page.Click(playwright.AriaRoleButton, "Next unviewed")
	page.ExpectIn(patch, "different file", "the next unviewed file")
	page.Click(playwright.AriaRoleButton, "Find file…")
	page.Fill("Find changed file", "anew")
	page.Press("Enter")
	page.ExpectIn(patch, "value after", "the file selected by a fuzzy path match")
	page.Click(playwright.AriaRoleButton, "Next hunk")
	page.Click(playwright.AriaRoleButton, "Next hunk")
	page.ExpectIn(patch, "different file", "hunk navigation crosses the file boundary")
	page.Click(playwright.AriaRoleButton, "Previous hunk")
	page.ExpectIn(patch, "value after", "hunk navigation returns to the prior file")
	page.Click(playwright.AriaRoleButton, "High contrast")
	page.Click(playwright.AriaRoleButton, "Continuous review")
	page.ExpectVisible(page.Role(playwright.AriaRoleArticle, "a-new.txt"), "the first section of the continuous review")
	page.ExpectVisible(page.Role(playwright.AriaRoleArticle, "z-last.md"), "the second section of the continuous review")
	page.Click(playwright.AriaRoleButton, "Collapse all")
	page.ExpectGone("value after")
	page.Click(playwright.AriaRoleButton, "Expand all")
	page.ExpectIn(page.Role(playwright.AriaRoleArticle, "a-new.txt"), "value after", "the expanded section")
}

func TestContinuousReviewScrollsFromOnePatchIntoTheNext(t *testing.T) {
	t.Parallel()
	s, root := repoWorld(t, "")
	for _, file := range []struct{ name, text string }{
		{name: "a-long.txt", text: "First file begins\n" + strings.Repeat("A row in the first patch\n", 200)},
		{name: "z-next.txt", text: "Second file begins\n"},
	} {
		if err := os.WriteFile(filepath.Join(root, file.name), []byte(file.text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s.Tmux("new-session", "-d", "-s", "continuous", "-c", root)
	page := browser.Open(t, s, browser.Desktop, sessionRoute(t, s, "continuous"))
	if err := page.Playwright().SetViewportSize(1882, 1871); err != nil {
		t.Fatal(err)
	}
	page.Click(playwright.AriaRoleLink, "Changes")
	page.Fill("File name or path", ".txt")
	page.Click(playwright.AriaRoleButton, "Continuous review")
	first := page.Role(playwright.AriaRoleArticle, "a-long.txt")
	page.ExpectIn(first, "First file begins", "the first patch in the stream")
	patch := first.GetByRole(*playwright.AriaRoleRegion, playwright.LocatorGetByRoleOptions{Name: "File diff"})
	box, err := patch.BoundingBox()
	if err != nil || box == nil {
		t.Fatalf("locate the first patch: %v", err)
	}
	mouse := page.Playwright().Mouse()
	if err := mouse.Move(box.X+box.Width/2, box.Y+80); err != nil {
		t.Fatal(err)
	}
	if err := mouse.Wheel(0, 5000); err != nil {
		t.Fatal(err)
	}
	if _, err := page.Playwright().WaitForFunction(`() => {
		const stream = document.querySelector('[data-diff-stream]');
		const next = stream?.querySelector('[data-file="z-next.txt"] code');
		if (!next || stream.scrollTop === 0) return false;
		const viewport = stream.getBoundingClientRect();
		const row = next.getBoundingClientRect();
		return row.top >= viewport.top && row.bottom <= viewport.bottom;
	}`, nil, playwright.PageWaitForFunctionOptions{Timeout: playwright.Float(5000)}); err != nil {
		t.Fatalf("wheeling over the first diff did not bring the next file into view: %v", err)
	}
}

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
	page.ExpectVisible(page.Role(playwright.AriaRoleButton, "guide.md, Untracked, Docs, 1 added, 0 removed"), "the file row with accessible status and kind")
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
	fonts, err := patch.Evaluate(`async diff => {
		const family = '"Muxsy DejaVu Sans Mono"';
		const regular = await document.fonts.load('400 14px ' + family);
		const bold = await document.fonts.load('700 14px ' + family);
		return regular.length === 1 && bold.length === 1 &&
			getComputedStyle(diff.querySelector('code')).fontFamily.startsWith(family) &&
			!getComputedStyle(document.body).fontFamily.includes(family);
	}`, nil)
	if err != nil || fonts != true {
		t.Fatalf("the diff should use bundled DejaVu Sans Mono without changing the interface font: %v (%v)", fonts, err)
	}
	if _, err := page.Playwright().WaitForFunction(`() => {
		const diff = document.querySelector('[aria-label="File diff"]');
		return ['added', 'deleted', 'same'].every(kind => {
			const row = diff?.querySelector('[data-kind="' + kind + '"] code');
			const colors = Array.from(row?.querySelectorAll('span') ?? [], token => getComputedStyle(token).color);
			return new Set(colors).size > 1;
		});
	}`, nil, playwright.PageWaitForFunctionOptions{Timeout: playwright.Float(5000)}); err != nil {
		t.Fatalf("TypeScript is not highlighted in the diff: %v", err)
	}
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
	expect := playwright.NewPlaywrightAssertions(10_000)
	docs := page.Role(playwright.AriaRoleButton, "Docs 1")
	page.ExpectVisible(docs.GetByText("✓"), "the selected filter checkmark")
	tap(t, docs)
	if err := expect.Locator(docs).ToHaveAttribute("aria-pressed", "false"); err != nil {
		t.Fatal(err)
	}
	if err := expect.Locator(docs.GetByText("✓")).ToHaveCount(0); err != nil {
		t.Fatal(err)
	}
	if err := expect.Locator(page.Playwright().GetByTitle("guide.md")).ToHaveCount(0); err != nil {
		t.Fatal(err)
	}
	tap(t, docs)
	page.ExpectVisible(docs.GetByText("✓"), "the re-enabled filter checkmark")
	page.Fill("Contains (regex, smart case)", "[")
	page.ExpectIn(page.Role(playwright.AriaRoleComplementary, "Changed files"), "No matching files.", "no unfiltered results after an invalid regex")
	tap(t, page.Role(playwright.AriaRoleButton, "Back to diff"))
	page.Expect("Content search failed: invalid content search regular expression")
	tap(t, page.Role(playwright.AriaRoleButton, "Files (0)"))
	page.Fill("Contains (regex, smart case)", "document")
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
	page.Click(playwright.AriaRoleButton, "Mark viewed")
	page.ExpectVisible(page.Role(playwright.AriaRoleButton, "guide.md, Untracked, Docs, Viewed, 1 added, 0 removed"), "the viewed file row")
	page.Click(playwright.AriaRoleButton, "Use unified")
	page.ExpectGone("Before · HEAD")

	var refused api.SessionChanges
	other := session(t, s, "alpha")
	selected := session(t, s, "changes")
	err = s.Client().Call(t.Context(), api.MethodSessionChanges, api.SessionChangesParams{Session: selected.ShortID, Pane: other.Windows[0].Panes[0].ID}, &refused)
	var invalid *api.Error
	if !errors.As(err, &invalid) || invalid.Code != api.CodeInvalidParams {
		t.Fatalf("another session's pane was not rejected: %v", err)
	}
}
