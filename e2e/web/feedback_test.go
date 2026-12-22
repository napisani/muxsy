package web_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mxschmitt/playwright-go"
	"github.com/napisani/muxsy/e2e/browser"
)

func TestFeedbackIsHiddenByDefault(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	page := browser.Open(t, s, browser.Desktop, "#/sessions")
	page.Expect("alpha")
	if err := playwright.NewPlaywrightAssertions(5000).Locator(page.Role(playwright.AriaRoleButton, "Give feedback")).ToHaveCount(0); err != nil {
		t.Fatal(err)
	}
}

func TestDevFeedbackOnCompactChangesErrors(t *testing.T) {
	t.Parallel()
	s := world(t, "dev_feedback = true\n")
	page := browser.Open(t, s, browser.Phone, "#/changes/missing")
	dialog := page.Role(playwright.AriaRoleDialog, "Give feedback")
	page.Expect("The session or pane is unavailable.")
	page.Click(playwright.AriaRoleButton, "Give feedback")
	page.ExpectIn(dialog, "changes · phone", "unavailable session report")
	page.Click(playwright.AriaRoleButton, "Cancel")

	key := strings.TrimPrefix(sessionRoute(t, s, "alpha"), "#/sessions/")
	page.Goto("#/changes/" + key + "/%250//invalid")
	page.Expect("Unknown comparison.")
	page.Click(playwright.AriaRoleButton, "Give feedback")
	page.ExpectIn(dialog, "changes · phone", "unknown comparison report")
}

func TestDevFeedbackStaysAboveANewSessionSheet(t *testing.T) {
	t.Parallel()
	s := world(t, "dev_feedback = true\n")
	page := browser.Open(t, s, browser.Desktop, sessionRoute(t, s, "alpha"))
	page.ExpectVisible(page.Role(playwright.AriaRoleButton, "Session actions"), "the session toolbar")
	page.Click(playwright.AriaRoleButton, "Give feedback")
	page.Fill("What happened?", "Desktop report")
	if err := page.Playwright().SetViewportSize(390, 844); err != nil {
		t.Fatal(err)
	}
	page.ExpectVisible(page.Role(playwright.AriaRoleDialog, "alpha"), "compact session sheet")
	dialog := page.Role(playwright.AriaRoleDialog, "Give feedback")
	page.ExpectIn(dialog, "sessions · desktop", "original diagnostics")
	page.Click(playwright.AriaRoleButton, "Save feedback")
	page.Expect("Saved to the muxsy feedback inbox.")
	page.ExpectVisible(page.Role(playwright.AriaRoleButton, "Session actions"), "the session toolbar after saving")
}

func TestDevFeedbackFromSessionSheetAndChanges(t *testing.T) {
	t.Parallel()
	s, root := repoWorld(t, "dev_feedback = true\n")
	s.Tmux("new-session", "-d", "-s", "changes", "-c", root)
	page := browser.Open(t, s, browser.Phone, sessionRoute(t, s, "changes"))
	page.ExpectVisible(page.Role(playwright.AriaRoleButton, "Session actions"), "the session toolbar")
	sheet := page.Role(playwright.AriaRoleDialog, "changes")
	tap(t, sheet.GetByRole(*playwright.AriaRoleButton, playwright.LocatorGetByRoleOptions{Name: "Give feedback"}))
	dialog := page.Role(playwright.AriaRoleDialog, "Give feedback")
	page.ExpectIn(dialog, "sessions · phone", "the session sheet")
	page.Click(playwright.AriaRoleButton, "Cancel")
	page.Click(playwright.AriaRoleButton, "Session actions")
	page.Press("Escape")
	page.Click(playwright.AriaRoleLink, "Changes")
	page.ExpectVisible(page.Role(playwright.AriaRoleRegion, "File diff"), "the compact diff")
	page.Click(playwright.AriaRoleLink, "Files")
	page.Click(playwright.AriaRoleButton, "Search")
	page.Fill("Search worktree", "private search")
	page.Click(playwright.AriaRoleButton, "Give feedback")
	page.ExpectIn(dialog, "files · phone", "the worktree browser")
	page.ExpectIn(dialog, `"search": "true"`, "open worktree search")
	if err := playwright.NewPlaywrightAssertions(5000).Locator(dialog).Not().ToContainText("private search"); err != nil {
		t.Fatal(err)
	}
	page.Click(playwright.AriaRoleButton, "Cancel")
	page.Click(playwright.AriaRoleLink, "Changes")
	page.Click(playwright.AriaRoleButton, "Files (1)")
	page.Click(playwright.AriaRoleButton, "Give feedback")
	page.ExpectIn(dialog, "changes · phone", "the compact file list")
	page.ExpectIn(dialog, `"files": "true"`, "open file list")
	page.Click(playwright.AriaRoleButton, "Cancel")
	if err := page.Playwright().SetViewportSize(1280, 800); err != nil {
		t.Fatal(err)
	}
	page.ExpectVisible(page.Role(playwright.AriaRoleButton, "Use unified"), "desktop review")
	page.Click(playwright.AriaRoleButton, "Files (1)")
	page.Click(playwright.AriaRoleButton, "Give feedback")
	page.ExpectIn(dialog, "changes · desktop", "desktop feedback")
	page.ExpectIn(dialog, `"files": "false"`, "hidden sidebar")
	page.ExpectIn(dialog, `"diff": "split"`, "the active diff mode")
}

func TestDevFeedbackSavesTheLayoutAndSelectionBeforeTheDialogOpens(t *testing.T) {
	t.Parallel()
	s := world(t, "dev_feedback = true\n")
	id := spawn(t, s, "review", "private agent output")
	lastReply(t, s, "review", "ok: private agent output")
	page := browser.Open(t, s, browser.Phone, "#/inbox/"+id)
	page.Expect("private agent output")
	page.Fill("Message claude", "private unsent draft")
	tap(t, page.Role(playwright.AriaRoleButton, "Give feedback"))
	dialog := page.Role(playwright.AriaRoleDialog, "Give feedback")
	page.ExpectIn(dialog, "inbox · phone · 390 × 844", "the compact layout")
	page.Fill("What happened?", "The toggle is too close to Back")
	button := page.Role(playwright.AriaRoleButton, "Terminal")
	tap(t, page.Role(playwright.AriaRoleButton, "Pick an element"))
	box, err := button.BoundingBox()
	if err != nil || box == nil {
		t.Fatalf("terminal button: %v", err)
	}
	if err := page.Playwright().Touchscreen().Tap(int(box.X+box.Width/2), int(box.Y+box.Height/2)); err != nil {
		t.Fatal(err)
	}
	page.ExpectIn(dialog, "Terminal", "the selected control")
	if err := page.Playwright().SetViewportSize(1280, 800); err != nil {
		t.Fatal(err)
	}
	inbox := filepath.Join(s.State, "feedback")
	if err := os.WriteFile(inbox, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := page.Playwright().Evaluate(`() => {
		const send = WebSocket.prototype.send;
		window.feedbackIDs = [];
		WebSocket.prototype.send = function(data) {
			if (typeof data === "string") {
				const request = JSON.parse(data);
				if (request.method === "ui.feedback") window.feedbackIDs.push(request.params.id);
			}
			return send.call(this, data);
		};
	}`); err != nil {
		t.Fatal(err)
	}
	page.Click(playwright.AriaRoleButton, "Save feedback")
	page.ExpectIn(dialog, "Save not confirmed", "an actionable write failure")
	if err := os.Rename(inbox, inbox+".blocked"); err != nil {
		t.Fatal(err)
	}
	if err := dialog.GetByRole(*playwright.AriaRoleTextbox).Fill("The toggle is too close to Back  "); err != nil {
		t.Fatal(err)
	}
	page.Click(playwright.AriaRoleButton, "Save feedback")
	page.Expect("Saved to the muxsy feedback inbox.")
	if same, err := page.Playwright().Evaluate("() => window.feedbackIDs.length === 2 && window.feedbackIDs[0] === window.feedbackIDs[1]"); err != nil || same != true {
		t.Fatalf("retry changed the ID of an identical report: %v, %v", same, err)
	}
	page.Expect("private agent output")
	paths, err := filepath.Glob(filepath.Join(inbox, "*.md"))
	if err != nil || len(paths) != 1 {
		t.Fatalf("feedback notes: %v %v", paths, err)
	}
	data, err := os.ReadFile(paths[0])
	if err != nil {
		t.Fatal(err)
	}
	note := string(data)
	row := session(t, s, "review")
	for _, want := range []string{
		"inbox · phone (390 × 844)", "The toggle is too close to Back", "Terminal", `"connection": "live"`,
		`"mode": "text"`, `"agent": "` + id + `"`, `"session": "` + row.ID + `"`, `"pane": "` + row.Windows[0].Panes[0].ID + `"`,
	} {
		if !strings.Contains(note, want) {
			t.Errorf("missing %q in %s", want, note)
		}
	}
	if strings.Contains(note, "private agent output") || strings.Contains(note, "private unsent draft") {
		t.Fatal("captured output or a draft")
	}
	for _, size := range []struct {
		width, height int
		layout        string
	}{
		{1199, 800, "tablet"}, {1200, 800, "desktop"}, {800, 512, "tablet"},
		{799, 800, "phone"}, {844, 390, "phone"}, {320, 568, "phone"},
	} {
		if err := page.Playwright().SetViewportSize(size.width, size.height); err != nil {
			t.Fatal(err)
		}
		page.Click(playwright.AriaRoleButton, "Give feedback")
		page.ExpectIn(dialog, "inbox · "+size.layout, "the active layout")
		page.Click(playwright.AriaRoleButton, "Cancel")
	}
}
