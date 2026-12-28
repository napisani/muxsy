package web_test

import (
	"testing"
	"time"

	playwright "github.com/mxschmitt/playwright-go"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/e2e/browser"
)

// A label set from the session's menu filters and groups the list, and the
// list says what it hides until the filter is taken back.
func TestSessionsAreLabelledFilteredAndGrouped(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	page := browser.Open(t, s, browser.Desktop, sessionRoute(t, s, "alpha"))
	page.Click(playwright.AriaRoleButton, "Session actions")
	page.Fill("New label", "area=web")
	page.Click(playwright.AriaRoleButton, "Add label")
	page.ExpectVisible(page.Role(playwright.AriaRoleButton, "Remove label area=web"), "the new label")
	page.Press("Escape")

	page.Click(playwright.AriaRoleButton, "Filter and group")
	page.Choose("Group by", "area")
	page.Press("Escape")
	page.ExpectVisible(page.Role(playwright.AriaRoleHeading, "web 1"), "the label's group")
	page.ExpectVisible(page.Role(playwright.AriaRoleHeading, "No area 2"), "the unlabelled group")

	page.Click(playwright.AriaRoleButton, "Filter and group")
	page.Click(playwright.AriaRoleCheckbox, "web 1")
	page.Press("Escape")
	page.Expect("Showing 1 of 3")
	hidden := page.Role(playwright.AriaRoleHeading, "No area 2")
	if err := playwright.NewPlaywrightAssertions(5000).Locator(hidden).ToHaveCount(0); err != nil {
		t.Fatal(err)
	}
	s.Eventually(5*time.Second, func() (bool, string) {
		settings, err := s.Client().UIGet(t.Context(), "web")
		return err == nil && settings["sessions_filter"] == `{"area":["web"]}` && settings["sessions_group"] == "area", "waiting for the filter to be saved"
	})

	page.Reload()
	page.Expect("Showing 1 of 3")
	page.Click(playwright.AriaRoleButton, "Remove filter area: web")
	page.ExpectVisible(page.Role(playwright.AriaRoleHeading, "No area 2"), "the sessions the filter hid")
	list, err := s.Client().ListSessions(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, session := range list.All {
		if session.Name == "alpha" && session.Labels["area"] != "web" {
			t.Fatalf("alpha's labels: %v", session.Labels)
		}
	}
	if list.Facets[0].Key != api.FacetCategory {
		t.Fatalf("the daemon's facets: %+v", list.Facets)
	}
}
