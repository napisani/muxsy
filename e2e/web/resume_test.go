package web_test

import (
	"testing"
	"time"

	"github.com/mxschmitt/playwright-go"
	"github.com/napisani/muxsy/e2e/browser"
)

// An agent whose session is gone is listed as stopped and comes back from the
// Inbox on its own conversation, as a new run of the same agent.
func TestAStoppedAgentResumesFromTheInbox(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	spawn(t, s, "review", "look around")
	lastReply(t, s, "review", "ok: look around")
	var identity, first string
	s.Eventually(10*time.Second, func() (bool, string) {
		agent := agentOf(t, s, "review")
		identity, first = agent.Identity, agent.ID
		return identity != "", "review's agent has no identity yet"
	})
	s.Tmux("kill-session", "-t", "=review")

	page := browser.Open(t, s, browser.Desktop, "#/inbox")
	if err := page.Playwright().GetByText("Stopped agents", playwright.PageGetByTextOptions{Exact: playwright.Bool(true)}).Click(); err != nil {
		t.Fatal(err)
	}
	page.Click(playwright.AriaRoleButton, "Resume claude "+identity)
	page.ExpectVisible(page.Role(playwright.AriaRoleHeading, "review"), "the resumed session")
	s.Eventually(20*time.Second, func() (bool, string) {
		agent := agentOf(t, s, "review")
		return agent.Identity == identity && agent.ID != "" && agent.ID != first, "review's run: " + agent.ID + " " + agent.Identity
	})
	lastReply(t, s, "review", "ok: look around")
}
