package web_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mxschmitt/playwright-go"
	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
	"github.com/napisani/muxsy/e2e/browser"
	"github.com/napisani/muxsy/e2e/sandbox"
)

func gitHead(t *testing.T, s *sandbox.Sandbox, root string) string {
	t.Helper()
	out, err := s.Command("git", "-C", root, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(out))
}

func TestWebComparesPublishedAndLocalPRChanges(t *testing.T) {
	t.Parallel()
	s, root := repoWorld(t, "")
	git := func(args ...string) {
		t.Helper()
		if output, err := s.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, output)
		}
	}
	write := func(text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, "feature.txt"), []byte(text+"\n"+strings.Repeat("same\n", 25)+"published context\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	commit := func(text string) string {
		write(text)
		git("add", ".")
		git("-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-qm", text)
		return gitHead(t, s, root)
	}
	git("switch", "-qc", "stack-base")
	parent := commit("parent version")
	git("switch", "-qc", "feature")
	published := commit("pushed version")
	local := commit("unpublished version")
	write("dirty version")
	fake := func(head string) {
		t.Helper()
		gh := `#!/bin/sh
if [ "$1" != api ]; then echo '[]'; exit; fi
printf '%s\n' '[{"number":17,"state":"open","base":{"ref":"stack-base","sha":"` + parent + `","repo":{"full_name":"example/app"}},"head":{"ref":"feature","sha":"` + head + `","repo":{"full_name":"example/app"}}}]'
`
		if err := os.WriteFile(filepath.Join(s.Bin, "gh"), []byte(gh), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	fake(published)
	git("remote", "add", "origin", "https://github.com/example/app.git")
	spawned, err := s.Client().Spawn(t.Context(), api.SpawnParams{Kind: "claude", Name: "pull", Dir: root, Prompt: "review the change"})
	if err != nil {
		t.Fatal(err)
	}
	lastReply(t, s, "pull", "ok: review the change")
	page := browser.Open(t, s, browser.Desktop, "#/inbox/"+spawned.Agent)
	page.Click(playwright.AriaRoleLink, "Changes")
	patch := page.Role(playwright.AriaRoleRegion, "File diff")
	page.ExpectIn(patch, "unpublished version", "the local HEAD")
	page.Choose("Comparison", "Published")
	page.ExpectIn(patch, "parent version", "the stacked base")
	page.ExpectIn(patch, "pushed version", "the published head")
	page.ExpectGone("dirty version")
	page.ExpectGone("unpublished version")
	page.Expect("#17 → stack-base")
	page.Click(playwright.AriaRoleButton, "Annotate published head line 1")
	page.Fill("Annotation", "Review the pushed line.")
	page.Click(playwright.AriaRoleButton, "Add annotation")
	page.Fill("Message claude", "Before the next push")
	page.Choose("Comparison", "Everything")
	page.ExpectIn(patch, "dirty version", "the live checkout alongside a published note")
	page.Click(playwright.AriaRoleLink, "Go to source: feature.txt:1 · published head · pull request #17")
	page.ExpectIn(patch, "pushed version", "the annotated comparison")
	fake(local)
	page.Click(playwright.AriaRoleButton, "Show later lines")
	page.ExpectIn(patch, "published context", "additional unchanged lines after a push")
	page.ExpectIn(patch, "parent version", "the diff still includes the base")
	page.ExpectIn(patch, "pushed version", "the opening head after a newer push")
	page.Click(playwright.AriaRoleButton, "More review options")
	page.Click(playwright.AriaRoleButton, "Refresh")
	page.ExpectIn(patch, "unpublished version", "the newly published head")
	page.Click(playwright.AriaRoleLink, "Go to source: feature.txt:1 · published head · pull request #17")
	page.Expect("This annotation belongs to another comparison or a missing file.")
	fake(published)
	page.Choose("Comparison", "Everything")
	page.ExpectIn(patch, "dirty version", "the live file")
	page.ExpectIn(patch, "parent version", "the stacked base, not local HEAD")
	page.Click(playwright.AriaRoleButton, "Annotate worktree line 1")
	page.Fill("Annotation", "Only on this local revision.")
	page.Click(playwright.AriaRoleButton, "Add annotation")
	page.Click(playwright.AriaRoleButton, "Mark viewed")
	if gitHead(t, s, root) != local {
		t.Fatal("review switched the checkout")
	}
	git("-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "--allow-empty", "-qm", "same patch, new local tip")
	local = gitHead(t, s, root)
	page.Click(playwright.AriaRoleButton, "More review options")
	page.Click(playwright.AriaRoleButton, "Refresh")
	page.ExpectVisible(page.Role(playwright.AriaRoleButton, "Mark viewed"), "a new review for the new tip")
	const localNote = "feature.txt:1 · worktree · pull request #17 + local"
	page.Click(playwright.AriaRoleLink, "Go to source: "+localNote)
	page.Expect("This annotation belongs to another comparison or a missing file.")
	page.Click(playwright.AriaRoleButton, "Remove annotation on "+localNote)
	fake(strings.Repeat("1", len(parent)))
	page.Choose("Comparison", "Published")
	page.Expect("Fetch the missing revisions")
	page.Choose("Comparison", "Uncommitted")
	page.ExpectIn(patch, "dirty version", "return to the same checkout")
	page.Click(playwright.AriaRoleButton, "Send")
	lastReply(t, s, "pull", "ok: Before the next push")
	want := "Before the next push\n\nAnnotations\n\n1. \"feature.txt\":1 · published head · pull request #17\nComparison: " + parent + " → " + published + " · example/app#17 · base " + parent + " · head example/app@" + published + "\n\n> pushed version\n\nAnnotation: Review the pushed line."
	assertLastPrompt(t, s.Home, 2, want)
	if gitHead(t, s, root) != local {
		t.Fatal("review switched the checkout")
	}
}

func TestWebExpandsUnchangedLinesInline(t *testing.T) {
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
	if _, err := page.Playwright().Evaluate("() => document.activeElement.blur()"); err != nil {
		t.Fatal(err)
	}
	page.Press("Control+p")
	page.ExpectVisible(page.Role(playwright.AriaRoleDialog, "Changed file picker"), "file picker with page focus")
	page.Press("Escape")
	page.Click(playwright.AriaRoleButton, "Mark viewed")
	if err := playwright.NewPlaywrightAssertions(5000).Locator(page.Playwright().GetByLabel("File view")).ToHaveCount(0); err != nil {
		t.Fatal(err)
	}
	// Committing the rename must not move the open comparison's base.
	git("add", "a-new.txt")
	git("-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-qm", "commit during review")
	write("a-new.txt", strings.Replace(updated, "Needle at the end", "New edit at the end", 1))
	page.Click(playwright.AriaRoleButton, "Show earlier lines")
	page.Expect("The file no longer matches this comparison. Refresh before opening more context.")
	write("a-new.txt", updated)
	page.Click(playwright.AriaRoleButton, "Show earlier lines")
	page.ExpectVisible(page.Role(playwright.AriaRoleButton, "Show 38 unchanged lines"), "the remaining leading gap")
	need := playwright.NewPlaywrightAssertions(5000)
	if err := need.Locator(patch.Locator(`[data-side="after"][data-line="92"]`)).ToBeInViewport(); err != nil {
		t.Fatalf("expanding earlier lines scrolled the change out of view: %v", err)
	}
	page.Click(playwright.AriaRoleButton, "Show 38 unchanged lines")
	page.ExpectIn(patch, "Needle at the beginning", "expanded leading context")
	if err := need.Locator(patch.Locator(`[data-side="after"][data-line="39"]`)).ToBeInViewport(); err != nil {
		t.Fatalf("expanding the rest lost the reading position: %v", err)
	}
	page.ExpectGone("Needle at the end")
	page.ExpectIn(patch, "value before", "the original line")
	page.ExpectIn(patch, "value after", "the current line")
	page.ExpectVisible(page.Role(playwright.AriaRoleButton, "Viewed"), "the same Viewed mark after expansion")
	page.Click(playwright.AriaRoleButton, "Find in file and navigate hunks")
	page.Fill("Find in file", "needle")
	page.Expect("1 of 2 matches")
	page.Click(playwright.AriaRoleButton, "Next match")
	page.Expect("2 of 2 matches")
	page.Click(playwright.AriaRoleButton, "Previous match")
	page.Expect("1 of 2 matches")
	page.ExpectIn(patch, "Needle at the end", "search reveals matching folded lines")
	page.Click(playwright.AriaRoleButton, "Next unviewed")
	page.ExpectIn(patch, "different file", "the next unviewed file")
	page.Click(playwright.AriaRoleButton, "Find file…")
	page.Fill("Find changed file", "anew")
	page.Press("Enter")
	page.ExpectIn(patch, "value after", "the file selected by a fuzzy path match")
	page.Click(playwright.AriaRoleButton, "Find in file and navigate hunks")
	page.Click(playwright.AriaRoleButton, "Next hunk")
	page.Click(playwright.AriaRoleButton, "Next hunk")
	page.ExpectIn(patch, "different file", "hunk navigation crosses the file boundary")
	page.Click(playwright.AriaRoleButton, "Previous hunk")
	page.ExpectIn(patch, "value after", "hunk navigation returns to the prior file")
	page.Click(playwright.AriaRoleButton, "More review options")
	page.Click(playwright.AriaRoleButton, "High contrast")
	page.Press("Escape")
	page.Click(playwright.AriaRoleButton, "Continuous review")
	page.ExpectVisible(page.Role(playwright.AriaRoleArticle, "a-new.txt"), "the first section of the continuous review")
	page.ExpectVisible(page.Role(playwright.AriaRoleArticle, "z-last.md"), "the second section of the continuous review")
	page.Click(playwright.AriaRoleButton, "Collapse all")
	page.ExpectGone("value after")
	page.Click(playwright.AriaRoleButton, "Expand all")
	page.ExpectIn(page.Role(playwright.AriaRoleArticle, "a-new.txt"), "value after", "the expanded section")
	page.Click(playwright.AriaRoleButton, "More review options")
	page.Click(playwright.AriaRoleButton, "Refresh")
	page.ExpectGone("value after")
	if err := playwright.NewPlaywrightAssertions(5000).Locator(page.Playwright().GetByTitle("a-new.txt")).ToHaveCount(0); err != nil {
		t.Fatalf("committed file is still listed after refresh: %v", err)
	}
	if err := page.Playwright().GetByTitle("z-last.md").Click(); err != nil {
		t.Fatal(err)
	}
	page.ExpectIn(page.Role(playwright.AriaRoleArticle, "z-last.md"), "different file", "the remaining untracked file, still in the continuous review")
}

func TestWebReviewRequiresRefreshAfterDaemonRestart(t *testing.T) {
	t.Parallel()
	s, root := repoWorld(t, "")
	s.Tmux("new-session", "-d", "-s", "review", "-c", root)
	page := browser.Open(t, s, browser.Desktop, sessionRoute(t, s, "review"))
	page.Click(playwright.AriaRoleLink, "Changes")
	patch := page.Role(playwright.AriaRoleRegion, "File diff")
	page.ExpectIn(patch, "return {}", "the opened review")
	hello, err := apiclient.FetchHello(t.Context(), s.Paths().Socket())
	if err != nil {
		t.Fatal(err)
	}
	s.StopDaemon()
	page.Expect("Reconnecting to the daemon")
	config, err := os.ReadFile(s.Config)
	if err != nil {
		t.Fatal(err)
	}
	s.WriteConfig(strings.Replace(string(config), "127.0.0.1:0", hello.Listen, 1))
	s.Client()
	page.ExpectGone("Reconnecting to the daemon")
	page.ExpectIn(patch, "return {}", "the existing patch after reconnect")
	if err := page.Text("Filters").Click(); err != nil {
		t.Fatal(err)
	}
	page.Fill("Contains (regex, smart case)", "return")
	page.Expect("Refresh to open a new comparison")
	page.Click(playwright.AriaRoleButton, "More review options")
	page.Click(playwright.AriaRoleButton, "Refresh")
	page.ExpectIn(patch, "return {}", "the refreshed comparison")
	page.ExpectGone("Refresh to open a new comparison")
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

func TestContinuousReviewMarksTheFileBeingRead(t *testing.T) {
	t.Parallel()
	s, root := repoWorld(t, "")
	long := strings.Repeat("A row in a long patch\n", 200)
	for name, text := range map[string]string{"a-first.txt": long, "m-middle.txt": long, "z-short.txt": "One row\n"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s.Tmux("new-session", "-d", "-s", "reading", "-c", root)
	page := browser.Open(t, s, browser.Desktop, sessionRoute(t, s, "reading"))
	page.Click(playwright.AriaRoleLink, "Changes")
	page.Fill("File name or path", ".txt")
	page.Click(playwright.AriaRoleButton, "Continuous review")
	current := func(file string) {
		t.Helper()
		row := page.Locator(`button[title="` + file + `"]`)
		if err := playwright.NewPlaywrightAssertions(5000).Locator(row).ToHaveAttribute("aria-current", "true"); err != nil {
			t.Fatalf("%s is not marked in the file list: %v", file, err)
		}
	}
	scroll := func(script string) {
		t.Helper()
		if _, err := page.Locator("[data-diff-stream]").Evaluate(script, nil); err != nil {
			t.Fatal(err)
		}
	}
	page.ExpectIn(page.Role(playwright.AriaRoleArticle, "a-first.txt"), "A row in a long patch", "the first patch loaded")
	current("a-first.txt")
	middle := `stream => stream.querySelector('[data-file="m-middle.txt"]').scrollIntoView()`
	// A patch has no height to scroll to until it has loaded near the view.
	scroll(middle)
	page.ExpectIn(page.Role(playwright.AriaRoleArticle, "m-middle.txt"), "A row in a long patch", "the middle patch loaded")
	scroll(middle)
	current("m-middle.txt")
	// The last patch is too short to reach the top of the stream.
	scroll(`async stream => {
		for (let i = 0; i < 20; i++) {
			stream.scrollTop = stream.scrollHeight;
			await new Promise(done => setTimeout(done, 50));
		}
	}`)
	current("z-short.txt")
	scroll(`stream => { stream.scrollTop = 0; }`)
	current("a-first.txt")
	if err := page.Locator(`button[title="z-short.txt"]`).Click(); err != nil {
		t.Fatal(err)
	}
	current("z-short.txt")
	scroll(`stream => stream.querySelector('[data-file="m-middle.txt"]').scrollIntoView()`)
	current("m-middle.txt")
	page.Click(playwright.AriaRoleButton, "Continuous review")
	page.ExpectIn(page.Role(playwright.AriaRoleRegion, "File diff"), "A row in a long patch", "the patch being read")
	current("m-middle.txt")
}

func TestReviewOptionsFollowTheAvailablePaneWidth(t *testing.T) {
	t.Parallel()
	s, root := repoWorld(t, "")
	if err := os.WriteFile(filepath.Join(root, "guide.md"), []byte("Review the guide.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := s.Client().Spawn(t.Context(), api.SpawnParams{
		Kind: "pi", Name: "narrow", Dir: root, Prompt: "check the guide",
	})
	if err != nil {
		t.Fatal(err)
	}
	lastReply(t, s, "narrow", "ok: check the guide")
	page := browser.Open(t, s, browser.Size{Width: 1569, Height: 780, Phone: true}, sessionRoute(t, s, "narrow"))
	page.Click(playwright.AriaRoleLink, "Changes")
	page.Click(playwright.AriaRoleButton, "Session alongside")
	page.ExpectVisible(page.Role(playwright.AriaRoleComplementary, "Session alongside"), "the session")
	button := func(name string) playwright.Locator { return page.Role(playwright.AriaRoleButton, name) }
	more := button("More review options")
	need := playwright.NewPlaywrightAssertions(5000)
	continuous := button("Continuous review")
	tap(t, more)
	if err := need.Locator(continuous).ToHaveAttribute("aria-pressed", "false"); err != nil {
		t.Fatal(err)
	}
	tap(t, continuous)
	tap(t, button("Use split"))
	page.Press("Escape")
	guide := page.Role(playwright.AriaRoleArticle, "guide.md")
	page.ExpectIn(guide, "Before · HEAD", "a split diff beside the session")
	page.Click(playwright.AriaRoleButton, "Session alongside")
	if err := need.Locator(continuous).ToHaveAttribute("aria-pressed", "true"); err != nil {
		t.Fatal(err)
	}
	if err := page.Playwright().SetViewportSize(320, 568); err != nil {
		t.Fatal(err)
	}
	page.ExpectIn(guide, "Review the guide.", "continuous review after resizing")
	tap(t, button("Files (2)"))
	if err := need.Locator(guide).ToBeHidden(); err != nil {
		t.Fatal(err)
	}
	tap(t, button("Back to diff"))
	tap(t, more)
	tap(t, button("Use unified"))
	tap(t, button("Collapse all"))
	page.ExpectGone("Review the guide.")
	tap(t, button("Expand all"))
	page.ExpectIn(guide, "Review the guide.", "expanded on the phone")
	tap(t, button("Find file…"))
	page.Fill("Find changed file", "guide")
	page.Press("Enter")
	if err := need.Locator(guide).ToBeInViewport(); err != nil {
		t.Fatal(err)
	}
	tap(t, more)
	tap(t, continuous)
	page.Press("Escape")
	page.ExpectIn(page.Role(playwright.AriaRoleRegion, "File diff"), "Review the guide.", "the selected file in single-file review")
}

func TestWebChangesFilesToggleIsIndependentOfSession(t *testing.T) {
	t.Parallel()
	s, root := repoWorld(t, "")
	if err := os.WriteFile(filepath.Join(root, "guide.md"), []byte("Review this guide.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	spawned, err := s.Client().Spawn(t.Context(), api.SpawnParams{
		Kind: "claude", Name: "review", Dir: root, Prompt: "review the guide",
	})
	if err != nil {
		t.Fatal(err)
	}
	lastReply(t, s, "review", "ok: review the guide")
	spawnWaiting(t, s, "another-session", "write a file [ask]", api.AgentAwaitingApproval)
	page := browser.Open(t, s, browser.Desktop, "#/inbox/"+spawned.Agent)
	page.ExpectVisible(page.Link("another-session"), "a different agent at the top of the Inbox")
	s.Eventually(10*time.Second, func() (bool, string) {
		return status(t, s, "review") == api.AttentionIdle, "the selected agent is not idle yet"
	})
	page.Click(playwright.AriaRoleLink, "Changes")
	files := page.Role(playwright.AriaRoleComplementary, "Changed files")
	divider := page.Role(playwright.AriaRoleSeparator, "Changed files width")
	patch := page.Role(playwright.AriaRoleRegion, "File diff")
	need := playwright.NewPlaywrightAssertions(5000)
	page.ExpectVisible(files, "files by default")
	page.Click(playwright.AriaRoleButton, "Session alongside")
	page.ExpectVisible(page.Role(playwright.AriaRoleComplementary, "Session alongside"), "the session")
	page.ExpectVisible(files, "files beside the session")
	page.Click(playwright.AriaRoleButton, "Files (2)")
	if err := need.Locator(files).ToBeHidden(); err != nil {
		t.Fatal(err)
	}
	if err := need.Locator(divider).ToBeHidden(); err != nil {
		t.Fatal(err)
	}
	page.Click(playwright.AriaRoleButton, "Files (2)")
	page.Click(playwright.AriaRoleButton, "guide.md, Untracked, Docs, 1 added, 0 removed")
	page.ExpectIn(patch, "Review this guide.", "the selected diff")
	page.ExpectVisible(files, "files after selecting a row")
	page.ExpectVisible(divider, "the resizable split after selecting a row")
	page.Click(playwright.AriaRoleButton, "Files (2)")
	page.Click(playwright.AriaRoleButton, "Session alongside")
	if err := page.Playwright().SetViewportSize(799, 800); err != nil {
		t.Fatal(err)
	}
	page.Click(playwright.AriaRoleButton, "Files (2)")
	page.ExpectVisible(page.Role(playwright.AriaRoleButton, "Back to diff"), "the compact file list")
	if err := page.Playwright().SetViewportSize(1280, 800); err != nil {
		t.Fatal(err)
	}
	page.ExpectVisible(patch, "the diff after returning to desktop")
	if err := need.Locator(files).ToBeHidden(); err != nil {
		t.Fatal(err)
	}
	page.Click(playwright.AriaRoleButton, "Continuous review")
	if err := need.Locator(files).ToBeHidden(); err != nil {
		t.Fatal(err)
	}
	page.Click(playwright.AriaRoleButton, "Files (2)")
	page.ExpectVisible(files, "files in continuous review without the session")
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
	if err := page.Playwright().SetViewportSize(834, 1112); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		control playwright.Locator
		height  float64
	}{
		{page.Role(playwright.AriaRoleButton, "Mark viewed"), 28},
		{page.Playwright().GetByTitle("source.ts"), 26},
	} {
		if box := settledBoxes(t, test.control)[0]; box.Height != test.height {
			t.Fatalf("tablet: want %.0fpx, got %+v", test.height, box)
		}
	}
	if result, err := page.Role(playwright.AriaRoleButton, "Mark viewed").Evaluate(`button => {
		const footer = button.closest('footer');
		const diff = document.querySelector('[aria-label="File diff"]').getBoundingClientRect();
		const row = Array.from(footer.children, control => control.getBoundingClientRect()).filter(box => box.width);
		const center = (row[0].left + row.at(-1).right) / 2;
		const gap = Math.max(...row.slice(1).map((box, i) => box.left - row[i].right));
		const offset = center - (diff.left + diff.right) / 2;
		return gap <= 12 && Math.abs(offset) <= 2 && row[0].top >= diff.bottom ? null : { gap, offset };
	}`, nil); err != nil || result != nil {
		t.Fatalf("expected one compact group centered below the diff: %v (%v)", result, err)
	}
	for _, size := range []struct{ width, height, minDiff int }{
		{320, 568, 280}, {844, 390, 150}, {390, 844, 591},
	} {
		if err := page.Playwright().SetViewportSize(size.width, size.height); err != nil {
			t.Fatal(err)
		}
		if _, err := page.Playwright().WaitForFunction(`minHeight => {
			const diff = document.querySelector('[aria-label="File diff"]')?.getBoundingClientRect();
			return diff && diff.width > 0 && diff.height >= minHeight && diff.bottom <= innerHeight;
		}`, size.minDiff, playwright.PageWaitForFunctionOptions{Timeout: playwright.Float(5000)}); err != nil {
			box, _ := patch.BoundingBox()
			t.Fatalf("%d×%d: expected at least %dpx of visible diff, got %+v: %v", size.width, size.height, size.minDiff, box, err)
		}
	}
	if err := playwright.NewPlaywrightAssertions(5000).Locator(page.Playwright().GetByLabel("Find in file", playwright.PageGetByLabelOptions{Exact: playwright.Bool(true)})).ToHaveCount(0); err != nil {
		t.Fatal(err)
	}
	fonts, err := patch.Evaluate(`async diff => {
		const ui = '"Muxsy Inter"';
		const mono = '"Muxsy JetBrains Mono"';
		const faces = await Promise.all([
			...[400, 500, 600, 700].map(weight => document.fonts.load(weight + ' 14px ' + ui)),
			...[400, 700].map(weight => document.fonts.load(weight + ' 14px ' + mono)),
		]);
		const code = getComputedStyle(diff.querySelector('code'));
		return faces.every(face => face.length === 1) &&
			code.fontFamily.startsWith(mono) && code.fontSize === '14px' &&
			getComputedStyle(document.body).fontFamily.startsWith(ui);
	}`, nil)
	if err != nil || fonts != true {
		t.Fatalf("expected bundled Inter for the interface and 14px JetBrains Mono for code: %v (%v)", fonts, err)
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
	files := page.Role(playwright.AriaRoleComplementary, "Changed files")
	page.ExpectVisible(files, "the tablet's persistent tree")
	handle := page.Role(playwright.AriaRoleSeparator, "Changed files width")
	page.ExpectVisible(handle, "the file list divider")
	before, err := files.BoundingBox()
	if err != nil || before == nil {
		t.Fatalf("file list bounds: %v", err)
	}
	if err := handle.Press("ArrowRight"); err != nil {
		t.Fatal(err)
	}
	if after, err := files.BoundingBox(); err != nil || after == nil || after.Width <= before.Width {
		t.Fatalf("file list did not grow: before=%+v after=%+v err=%v", before, after, err)
	}
	if err := handle.Press("Enter"); err != nil {
		t.Fatal(err)
	}
	if reset, err := files.BoundingBox(); err != nil || reset == nil || reset.Width != before.Width {
		t.Fatalf("file list did not reset: before=%+v reset=%+v err=%v", before, reset, err)
	}
	dragGutter(t, page, handle, patch)
	if dragged, err := files.BoundingBox(); err != nil || dragged == nil || dragged.Width <= before.Width || dragged.Width > 410 {
		t.Fatalf("file list should grow up to half the workspace: before=%+v dragged=%+v err=%v", before, dragged, err)
	}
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
