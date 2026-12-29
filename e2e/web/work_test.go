package web_test

import (
	"regexp"
	"testing"

	"github.com/mxschmitt/playwright-go"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/e2e/browser"
	"github.com/napisani/muxsy/e2e/sandbox"
)

// workChip is the open session's, which its name spells out.
func workChip(page *browser.Page) playwright.Locator {
	return page.Playwright().GetByRole(*playwright.AriaRoleButton, playwright.PageGetByRoleOptions{Name: regexp.MustCompile("^Work: ")}).First()
}

// The chip says where the work stands in its host's own words, and is read
// again when a turn ends.
func TestTheChipShowsTheReviewAndTheWorkOnlyHere(t *testing.T) {
	t.Parallel()
	for _, host := range sandbox.ReviewHosts() {
		t.Run(host.Host, func(t *testing.T) {
			t.Parallel()
			s, root := repoWorld(t, "")
			s.WorkUnderReview(root, host)
			if _, err := s.Client().Spawn(t.Context(), api.SpawnParams{Kind: "claude", Name: "fixer", Dir: root, Prompt: "say hello"}); err != nil {
				t.Fatal(err)
			}
			lastReply(t, s, "fixer", "ok: say hello")

			page := browser.Open(t, s, browser.Desktop, "#/sessions")
			page.ExpectVisible(page.Role(playwright.AriaRoleImg, "only there: 1 file edited, 1 commit not pushed"), "the row's mark once the turn ended")
			page.Click(playwright.AriaRoleButton, "Filter and group")
			page.Click(playwright.AriaRoleCheckbox, "Only on this machine 1")
			page.Press("Escape")
			page.Expect("Showing 1 of 4")

			page.Goto(sessionRoute(t, s, "fixer"))
			chip := workChip(page)
			page.ExpectIn(chip, host.Label, "the review in the chip")
			page.ExpectIn(chip, "↑1", "the commit in the chip")
			if err := chip.Click(); err != nil {
				t.Fatal(err)
			}
			panel := page.Role(playwright.AriaRoleGroup, "Review and work")
			for _, fact := range []string{"fix → main", "1 file edited", "1 commit not pushed", host.Label, "Retry a failed payment", "Failing: unit", "Changes requested"} {
				page.ExpectIn(panel, fact, "the panel")
			}
			link := page.Role(playwright.AriaRoleLink, "Open "+host.Noun)
			if href, err := link.GetAttribute("href"); err != nil || href != host.URL {
				t.Fatalf("the review's link: %q %v", href, err)
			}

			s.Commit(root, "another attempt")
			page.Click(playwright.AriaRoleButton, "Ask claude to fix")
			lastReply(t, s, "fixer", "ok: "+host.FixRequest())
			page.ExpectIn(chip, "↑2", "the commit made during the turn")
		})
	}
}
