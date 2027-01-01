package web_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mxschmitt/playwright-go"
	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/e2e/browser"
)

func TestWebFileKindsAcrossTreePickerAndSearch(t *testing.T) {
	t.Parallel()
	s, root := repoWorld(t, "")
	for _, name := range []string{"app/main.go", "app/main_test.go", "manual/setup.md", "env/setup.yml"} {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("find all kinds\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	s.Tmux("new-session", "-d", "-s", "kinds", "-c", root)
	page := browser.Open(t, s, browser.Desktop, sessionRoute(t, s, "kinds"))
	page.Click(playwright.AriaRoleLink, "Files")
	if err := page.Text("Filters").Click(); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"Tests 1", "Config 1", "Docs 1", "Implementation 2"} {
		page.ExpectVisible(page.Role(playwright.AriaRoleButton, kind), kind+" total")
	}
	page.Click(playwright.AriaRoleButton, "app")
	page.ExpectVisible(page.Role(playwright.AriaRoleButton, "app/main.go, Implementation"), "the implementation")
	if err := page.Role(playwright.AriaRoleButton, "Tests 1").Dblclick(); err != nil {
		t.Fatal(err)
	}
	page.ExpectVisible(page.Role(playwright.AriaRoleButton, "app/main_test.go, Tests"), "the test in the expanded directory")
	page.ExpectGone("main.go")
	page.ExpectGone("manual")
	page.Fill("Find file", "setup")
	page.Expect("No matching files.")
	page.Click(playwright.AriaRoleButton, "Find file…")
	page.ExpectVisible(page.Role(playwright.AriaRoleButton, "app/main_test.go"), "matching test in the picker")
	page.ExpectGone("manual/setup.md")
	page.Click(playwright.AriaRoleButton, "Close")
	page.Click(playwright.AriaRoleButton, "Search")
	page.Fill("Search worktree", "all kinds")
	page.Expect("1 matching line in 1 file.")
	page.Expect("app/main_test.go")
	page.Click(playwright.AriaRoleButton, "Tests 1")
	page.Expect("0 matching lines in 0 files.")
	page.Click(playwright.AriaRoleButton, "Reset filters")
	page.Expect("4 matching lines in 4 files.")
}

func TestWebFilesPagesAndWindowsWideDirectories(t *testing.T) {
	t.Parallel()
	s, root := repoWorld(t, "")
	dir := filepath.Join(root, "wide")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for i := range 1030 {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("unit%04d.go", i)), []byte(fmt.Sprintf("package unit%d\n", i)), 0600); err != nil {
			t.Fatal(err)
		}
	}
	s.Tmux("new-session", "-d", "-s", "wide", "-c", root)
	page := browser.Open(t, s, browser.Desktop, sessionRoute(t, s, "wide"))
	page.Click(playwright.AriaRoleLink, "Files")
	page.Click(playwright.AriaRoleButton, "wide")
	first := page.Role(playwright.AriaRoleButton, "wide/unit0000.go, Implementation")
	page.ExpectVisible(first, "first file in directory")
	rows := page.Playwright().Locator("aside li[aria-posinset]")
	if count, err := rows.Count(); err != nil || count < 1 || count > 100 {
		t.Fatalf("mounted %d rows: %v", count, err)
	}
	if err := first.Press("End"); err != nil {
		t.Fatal(err)
	}
	page.Click(playwright.AriaRoleButton, "Load more…")
	page.Click(playwright.AriaRoleButton, "wide/unit1029.go, Implementation")
	page.ExpectIn(page.Role(playwright.AriaRoleRegion, "File contents"), "package unit1029", "the last file")
	last := page.Role(playwright.AriaRoleButton, "wide/unit1029.go, Implementation")
	if err := last.Press("Home"); err != nil {
		t.Fatal(err)
	}
	page.Click(playwright.AriaRoleButton, "wide")
	page.Click(playwright.AriaRoleButton, "Find file…")
	page.Fill("Find worktree file", "ut1028")
	page.Click(playwright.AriaRoleButton, "wide/unit1028.go")
	page.ExpectIn(page.Role(playwright.AriaRoleRegion, "File contents"), "package unit1028", "a fuzzy match outside the first page")
}

func TestPhoneBrowsesAndSearchesBeyondFirstFilePage(t *testing.T) {
	t.Parallel()
	s, root := repoWorld(t, "")
	contents := strings.Repeat("original line\n", 2010) + "last token\n"
	if err := os.WriteFile(filepath.Join(root, "guide #1.md"), []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
	s.Tmux("new-session", "-d", "-s", "files", "-c", root)
	page := browser.Open(t, s, browser.Phone, sessionRoute(t, s, "files"))
	tap(t, page.Role(playwright.AriaRoleLink, "Files"))
	page.Fill("Find file", "gd1")
	tap(t, page.Role(playwright.AriaRoleButton, "guide #1.md, Docs"))
	source := page.Role(playwright.AriaRoleRegion, "File contents")
	page.ExpectIn(source, "original line", "the first page")
	tap(t, page.Role(playwright.AriaRoleButton, "Find"))
	page.Fill("Find in file", "last token")
	page.ExpectIn(source, "last token", "an in-file match beyond the first page")
	page.Fill("Line number", "30")
	tap(t, page.Role(playwright.AriaRoleButton, "Go to line"))
	page.ExpectVisible(source.Locator(`[data-line="30"][data-anchor="true"]`), "the requested line")
	tap(t, page.Role(playwright.AriaRoleButton, "Browse"))
	tap(t, page.Role(playwright.AriaRoleButton, "Search"))
	tap(t, page.Role(playwright.AriaRoleButton, "Regex"))
	page.Fill("Search worktree", "[")
	page.Expect("invalid search regular expression")
	page.Fill("Search worktree", "^last t.*n$")
	tap(t, page.Role(playwright.AriaRoleButton, "2011 last token"))
	page.ExpectVisible(source.Locator(`[data-line="2011"][data-anchor="true"]`), "the result in the last page")
	tap(t, page.Role(playwright.AriaRoleButton, "Browse"))
	page.ExpectVisible(page.Role(playwright.AriaRoleButton, "2011 last token"), "the preserved search")
}

func TestWebExploresLiveFilesAndSendsOneDraft(t *testing.T) {
	t.Parallel()
	s, root := repoWorld(t, "")
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(root, "src"), 0700); err != nil {
		t.Fatal(err)
	}
	write("src/stable.txt", "context\nreusable helper\n")
	write(".gitignore", "ignored.txt\n")
	for _, args := range [][]string{{"add", "."}, {"-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-qm", "unchanged source"}} {
		if out, err := s.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	base := gitHead(t, s, root)
	write("ignored.txt", "reusable helper\n")
	write("new.txt", "new helper\n")
	spawned, err := s.Client().Spawn(t.Context(), api.SpawnParams{Kind: "claude", Name: "reviewer", Dir: root, Prompt: "review this"})
	if err != nil {
		t.Fatal(err)
	}
	lastReply(t, s, "reviewer", "ok: review this")
	page := browser.Open(t, s, browser.Desktop, "#/inbox/"+spawned.Agent)
	page.Click(playwright.AriaRoleLink, "Files")
	page.Click(playwright.AriaRoleButton, "src")
	page.Click(playwright.AriaRoleButton, "src/stable.txt, Implementation")
	source := page.Role(playwright.AriaRoleRegion, "File contents")
	page.ExpectIn(source, "reusable helper", "unchanged source")
	page.Click(playwright.AriaRoleButton, "Search")
	page.Fill("Search worktree", "HELPER")
	page.Expect("2 matching lines in 2 files.")
	page.Fill("Include", "src/**")
	page.Expect("1 matching line in 1 file.")
	page.Click(playwright.AriaRoleButton, "2 reusable helper")
	page.ExpectVisible(source.Locator(`[data-line="2"][data-anchor="true"]`), "the search result")
	page.Click(playwright.AriaRoleButton, "Annotate worktree line 2")
	page.Click(playwright.AriaRoleButton, "Select a line range")
	page.Click(playwright.AriaRoleButton, "End range at worktree line 1")
	page.Fill("Annotation", "Reuse this.")
	page.Click(playwright.AriaRoleButton, "Add annotation")
	page.Click(playwright.AriaRoleLink, "Changes")
	page.ExpectIn(page.Role(playwright.AriaRoleRegion, "File diff"), "new helper", "the untracked file")
	page.Click(playwright.AriaRoleButton, "Annotate worktree line 1")
	page.Fill("Annotation", "Avoid duplication.")
	page.Click(playwright.AriaRoleButton, "Add annotation")
	page.Click(playwright.AriaRoleLink, "Open in Files")
	page.ExpectIn(source, "new helper", "the live file from Changes")
	page.Click(playwright.AriaRoleLink, "Open in Changes")
	page.ExpectIn(page.Role(playwright.AriaRoleRegion, "File diff"), "new helper", "back to the patch")
	page.Click(playwright.AriaRoleLink, "Files")
	page.ExpectIn(source, "new helper", "the selected file after returning")
	page.Expect("1 matching line in 1 file.")
	write("src/stable.txt", "other\nlines\n")
	page.Click(playwright.AriaRoleLink, "Go to source: src/stable.txt:1–2 · live worktree")
	page.Expect("This file changed. The original excerpt is in your draft.")
	page.Click(playwright.AriaRoleButton, "Find")
	page.Fill("Line number", "2")
	page.Click(playwright.AriaRoleButton, "Go to line")
	page.ExpectVisible(source.Locator(`[data-line="2"][data-anchor="true"]`), "manual navigation after a draft link")
	page.Fill("Message claude", "Review together.")
	page.Click(playwright.AriaRoleButton, "Send")
	lastReply(t, s, "reviewer", "ok: Review together.")
	want := "Review together.\n\nAnnotations\n\n1. \"src/stable.txt\":1–2 · live worktree\n\n> context\n> reusable helper\n\nAnnotation: Reuse this.\n\n" +
		"2. \"new.txt\":1 · worktree\nComparison: " + base + " → live worktree\n\n> new helper\n\nAnnotation: Avoid duplication."
	assertLastPrompt(t, s.Home, 2, want)
}

func TestWebFilesShowsTheSessionAlongsideAndKeepsTheChoiceInChanges(t *testing.T) {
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
	page := browser.Open(t, s, browser.Desktop, "#/inbox/"+spawned.Agent)
	page.Click(playwright.AriaRoleLink, "Files")
	need := playwright.NewPlaywrightAssertions(5000)
	aside := page.Role(playwright.AriaRoleComplementary, "Chat")
	if err := need.Locator(aside).ToBeHidden(); err != nil {
		t.Fatal(err)
	}
	page.Click(playwright.AriaRoleButton, "Text")
	page.ExpectIn(aside, "ok: review the guide", "the conversation beside the file tree")

	// It is the chat itself: one message box, the turns before, and what the agent does now.
	box := page.Playwright().GetByLabel("Message claude")
	if err := need.Locator(box).ToHaveCount(1); err != nil {
		t.Fatal(err)
	}
	if err := aside.GetByLabel("Message claude").Fill("[slow 3s] and the index?"); err != nil {
		t.Fatal(err)
	}
	page.Press("Enter")
	page.ExpectIn(aside, "Working", "that the agent works")
	page.ExpectIn(aside, "ok: review the guide", "the turn before, while it works")
	page.ExpectIn(aside, "ok: and the index?", "the next answer")
	page.Click(playwright.AriaRoleLink, "Changes")
	page.ExpectVisible(page.Role(playwright.AriaRoleRegion, "File diff"), "Changes")
	page.ExpectVisible(aside, "the choice carried over to Changes")

	// A widget goes under its turn, but not beside the view that shows it.
	if _, err := s.Client().OpenWidget(t.Context(), api.WidgetOpenParams{Run: spawned.Agent, Title: "Choices", HTML: "<p>Blue</p>"}); err != nil {
		t.Fatal(err)
	}
	inline := aside.GetByRole(*playwright.AriaRoleRegion, playwright.LocatorGetByRoleOptions{Name: "Choices"})
	page.ExpectVisible(inline, "the widget in the conversation")
	page.Goto("#/inbox/" + spawned.Agent)
	page.Click(playwright.AriaRoleLink, "Widgets")
	page.ExpectVisible(page.Role(playwright.AriaRoleButton, "Add from library"), "widget library action")
	page.ExpectIn(aside, "ok: review the guide", "the choice holds beside every view")
	if err := need.Locator(inline).ToHaveCount(0); err != nil {
		t.Fatal(err)
	}

	// It follows the session's choice of Text or Terminal, and the message box stays in reach.
	page.Click(playwright.AriaRoleButton, "Terminal")
	page.ExpectVisible(aside.Locator(".xterm"), "the terminal beside the widgets")
	page.ExpectVisible(page.Role(playwright.AriaRoleButton, "Add from library"), "the widgets, still open")
	if err := need.Locator(box).ToHaveCount(1); err != nil {
		t.Fatal(err)
	}
	page.Click(playwright.AriaRoleButton, "Terminal")
	if err := need.Locator(aside).ToBeHidden(); err != nil {
		t.Fatal(err)
	}
}
