package web_test

import (
	"testing"
	"time"

	"github.com/mxschmitt/playwright-go"
	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/e2e/browser"
)

func TestStoppedHereStartsCollapsed(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	if _, err := s.Client().Spawn(t.Context(), api.SpawnParams{Kind: "claude", In: "beta", Prompt: "hello"}); err != nil {
		t.Fatal(err)
	}
	lastReply(t, s, "beta", "ok: hello")
	agent := agentOf(t, s, "beta")
	s.Tmux("kill-pane", "-t", agent.Pane)
	page := browser.Open(t, s, browser.Desktop, sessionRoute(t, s, "beta"))
	summary := page.Playwright().GetByText("Stopped here (1)")
	page.ExpectVisible(summary, "the number of stopped agents")
	resume := page.Role(playwright.AriaRoleButton, "Resume claude "+agent.Identity)
	if err := playwright.NewPlaywrightAssertions(2000).Locator(resume).ToBeHidden(); err != nil {
		t.Fatal(err)
	}
	if err := summary.Click(); err != nil {
		t.Fatal(err)
	}
	page.ExpectVisible(resume, "the stopped agent")
}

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
	page.Fill("Model for "+identity, "reviewer@v1")
	page.Fill("Effort for "+identity, "high")
	page.Click(playwright.AriaRoleButton, "Resume claude "+identity)
	s.ExpectTuning("claude", "reviewer@v1", "high")
	page.ExpectVisible(page.Role(playwright.AriaRoleHeading, "review"), "the resumed session")
	s.Eventually(20*time.Second, func() (bool, string) {
		agent := agentOf(t, s, "review")
		return agent.Identity == identity && agent.ID != "" && agent.ID != first, "review's run: " + agent.ID + " " + agent.Identity
	})
	lastReply(t, s, "review", "ok: look around")
}

// The agent panel and the stopped list show an agent's labels, so a person
// sees which job it belongs to (ADR 0038).
func TestTheAgentPanelAndStoppedListShowAnAgentsLabels(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	if result := s.Muxsy("agent", "spawn", "--name", "review", "--label", "job=explore-7", "claude", "look around"); result.Code != 0 {
		t.Fatalf("spawn: %s", result.Stderr)
	}
	lastReply(t, s, "review", "ok: look around")
	var identity, id string
	s.Eventually(10*time.Second, func() (bool, string) {
		agent := agentOf(t, s, "review")
		identity, id = agent.Identity, agent.ID
		return identity != "", "review's agent has no identity yet"
	})
	page := browser.Open(t, s, browser.Desktop, "#/inbox/"+id)
	page.Expect("job=explore-7")

	s.Tmux("kill-session", "-t", "=review")
	stopped := browser.Open(t, s, browser.Desktop, "#/inbox")
	if err := stopped.Playwright().GetByText("Stopped agents", playwright.PageGetByTextOptions{Exact: playwright.Bool(true)}).Click(); err != nil {
		t.Fatal(err)
	}
	stopped.ExpectVisible(stopped.Role(playwright.AriaRoleButton, "Resume claude "+identity), "the stopped agent")
	stopped.Expect("job=explore-7")
}
