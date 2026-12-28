package web_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/mxschmitt/playwright-go"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/e2e/browser"
)

// Inbox and Sessions open a session in one frame: the list, a handle, and the
// session under one header, whichever of its views shows.
func TestEveryViewOfASessionSharesOneFrame(t *testing.T) {
	t.Parallel()
	s, root := repoWorld(t, "")
	if err := os.WriteFile(filepath.Join(root, "notes.txt"), []byte("one\ntwo\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	spawned, err := s.Client().Spawn(t.Context(), api.SpawnParams{Kind: "claude", Name: "framed", Dir: root, Prompt: "hello"})
	if err != nil {
		t.Fatal(err)
	}
	lastReply(t, s, "framed", "ok: hello")
	need := playwright.NewPlaywrightAssertions(5000)
	page := browser.Open(t, s, browser.Desktop, "#/inbox/"+spawned.Agent)
	width := func(list playwright.Locator) float64 {
		t.Helper()
		page.ExpectVisible(list, "the list")
		box, err := list.BoundingBox()
		if err != nil || box == nil {
			t.Fatalf("the list has no box: %v", err)
		}
		return box.Width
	}
	resized := 0.0
	for _, origin := range []struct{ route, list, handle string }{
		{"#/inbox/" + spawned.Agent, "Inbox agents", "Inbox agents width"},
		{sessionRoute(t, s, "framed"), "Sessions list", "Sessions list width"},
	} {
		page.Goto(origin.route)
		page.Click(playwright.AriaRoleButton, "Text")
		list := page.Role(playwright.AriaRoleRegion, origin.list)
		if resized == 0 {
			before := width(list)
			handle := page.Role(playwright.AriaRoleSeparator, origin.handle)
			if err := handle.Focus(); err != nil {
				t.Fatal(err)
			}
			page.Press("ArrowRight", "ArrowRight")
			if err := need.Locator(handle).ToHaveAttribute("aria-valuenow", "339"); err != nil {
				t.Fatalf("from %.0f: %v", before, err)
			}
			resized = width(list)
		}
		alongside := page.Role(playwright.AriaRoleButton, "Session alongside")
		if err := need.Locator(alongside).ToHaveCount(0); err != nil {
			t.Fatalf("the chat needs no chat beside it: %v", err)
		}
		for _, view := range []struct {
			tab   string
			shows playwright.Locator
		}{
			{"Changes", page.Text("Find file…")},
			{"Files", page.Text("Select a file or search")},
			{"Widgets", page.Role(playwright.AriaRoleButton, "Add from library")},
		} {
			page.Click(playwright.AriaRoleLink, view.tab)
			page.ExpectVisible(view.shows, view.tab)
			page.ExpectVisible(page.Role(playwright.AriaRoleHeading, "framed"), "the same header over "+view.tab)
			page.ExpectVisible(alongside, "the toggle over "+view.tab)
			if err := need.Locator(page.Role(playwright.AriaRoleLink, view.tab)).ToHaveAttribute("aria-current", "page"); err != nil {
				t.Fatal(err)
			}
			if now := width(list); now != resized {
				t.Fatalf("the list beside %s is %.0fpx, not the %.0fpx chosen", view.tab, now, resized)
			}
		}
		page.Click(playwright.AriaRoleButton, "Hide the list")
		if err := need.Locator(list).ToBeHidden(); err != nil {
			t.Fatal(err)
		}
		page.Click(playwright.AriaRoleButton, "Text")
		page.Expect("ok: hello")
		if err := need.Locator(list).ToBeHidden(); err != nil {
			t.Fatalf("the list came back with the chat: %v", err)
		}
		page.Click(playwright.AriaRoleButton, "Show the list")
		page.ExpectVisible(list, "the list again")
	}
}

// Each session keeps the views it was left with, whatever another one shows.
func TestASessionReopensTheWayItWasLeft(t *testing.T) {
	t.Parallel()
	s, root := repoWorld(t, "")
	for _, name := range []string{"reviewed", "chatted"} {
		if _, err := s.Client().Spawn(t.Context(), api.SpawnParams{Kind: "claude", Name: name, Dir: root, Prompt: "hello " + name}); err != nil {
			t.Fatal(err)
		}
		lastReply(t, s, name, "ok: hello "+name)
	}
	need := playwright.NewPlaywrightAssertions(5000)
	page := browser.Open(t, s, browser.Size{Width: 1882, Height: 900}, sessionRoute(t, s, "reviewed"))
	pressed := func(name, want string) {
		t.Helper()
		if err := need.Locator(page.Role(playwright.AriaRoleButton, name)).ToHaveAttribute("aria-pressed", want); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	row := func(list, name string) {
		t.Helper()
		if err := page.Role(playwright.AriaRoleRegion, list).GetByRole(*playwright.AriaRoleLink, playwright.LocatorGetByRoleOptions{Name: name}).Click(); err != nil {
			t.Fatal(err)
		}
		page.ExpectVisible(page.Role(playwright.AriaRoleHeading, name), "the header of "+name)
	}
	aside := page.Role(playwright.AriaRoleComplementary, "Session alongside")
	page.Click(playwright.AriaRoleLink, "Changes")
	page.Click(playwright.AriaRoleButton, "Session alongside")
	page.ExpectIn(aside, "ok: hello reviewed", "the reply beside its changes")
	page.Click(playwright.AriaRoleButton, "Use unified")

	row("Sessions list", "chatted")
	pressed("Terminal", "true")
	page.Click(playwright.AriaRoleButton, "Text")
	page.Expect("ok: hello chatted")
	page.Click(playwright.AriaRoleLink, "Files")
	page.Click(playwright.AriaRoleButton, "Session alongside")
	if err := need.Locator(aside).ToBeHidden(); err != nil {
		t.Fatal(err)
	}
	page.Click(playwright.AriaRoleButton, "Text")

	row("Sessions list", "reviewed")
	page.ExpectIn(aside, "ok: hello reviewed", "the reply, still beside its changes")
	page.ExpectVisible(page.Role(playwright.AriaRoleButton, "Use split"), "the unified diff it was left with")
	page.Reload()
	page.ExpectIn(aside, "ok: hello reviewed", "the layout after a reload")

	row("Sessions list", "chatted")
	page.Expect("ok: hello chatted")
	pressed("Text", "true")

	page.Goto("#/inbox")
	row("Inbox agents", "reviewed")
	page.ExpectIn(aside, "ok: hello reviewed", "the same view from Inbox")
}
