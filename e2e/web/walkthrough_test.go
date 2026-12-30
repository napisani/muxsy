package web_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mxschmitt/playwright-go"
	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/e2e/browser"
)

func TestWebReadsAnAgentsWalkthroughBesideTheCode(t *testing.T) {
	t.Parallel()
	s, root := repoWorld(t, "")
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("retry.go", "package app\n\nconst tries = 1\n")
	for _, args := range [][]string{{"add", "."}, {"-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-qm", "retry"}} {
		if output, err := s.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, output)
		}
	}
	write("retry.go", "package app\n\nconst tries = 3\n")
	write("notes.md", "Three tries.\n")
	agent, err := s.Client().Spawn(t.Context(), api.SpawnParams{Kind: "claude", Name: "author", Dir: root, Prompt: "make"})
	if err != nil {
		t.Fatal(err)
	}
	lastReply(t, s, "author", "ok: make")
	page := browser.Open(t, s, browser.Desktop, "#/inbox/"+agent.Agent)
	page.Click(playwright.AriaRoleButton, "More")
	page.Click(playwright.AriaRoleLink, "Guide")
	page.Expect("No walkthrough yet")
	page.Fill("What to cover (optional)", "the retry limit")
	page.Click(playwright.AriaRoleButton, "Ask for walkthrough")
	s.Eventually(20*time.Second, func() (bool, string) {
		reply := s.Muxsy("agent", "read", "--last-reply", "author")
		return strings.Contains(reply.Stdout, "Walk me through this: the retry limit"), "last reply: " + reply.Stdout + reply.Stderr
	})

	// An agent publishes with nothing but the widget it already has.
	publish := func(id, title, note string) api.WidgetRef {
		t.Helper()
		data := fmt.Sprintf(`{"kind":"walkthrough","title":%q,"summary":"Failed calls retry.","comparison":"worktree",
			"overview":{"kind":"flow","label":"How it connects","nodes":[{"id":"a","label":"Caller","at":[0,0],"step":1}],"edges":[]},
			"steps":[{"title":"A call tries three times","why":"Most failures pass.","notes":[%s]}]}`, title, note)
		ref, err := s.Client().OpenWidget(t.Context(), api.WidgetOpenParams{
			WidgetRef: api.WidgetRef{ID: id}, Run: agent.Agent, Title: title, HTML: "<p>Open More, then Guide.</p>", Data: json.RawMessage(data),
		})
		if err != nil {
			t.Fatal(err)
		}
		return ref
	}
	published := publish("", "Retries", `{"path":"retry.go","start":3,"text":"No quote."}`)
	page.Expect("Retries cannot be shown")
	page.Expect("quote")
	publish(published.ID, "Retries", `{"path":"retry.go","start":3,"quote":"const tries = 3","text":"Three keeps the wait short."}`)
	guide := page.Role(playwright.AriaRoleRegion, "Guide")
	page.ExpectIn(guide, "Three keeps the wait short.", "the note")
	page.ExpectIn(guide, "const tries = 3", "the code it is about")
	page.ExpectIn(guide, "notes.md", "the file it leaves out")
	page.Click(playwright.AriaRoleButton, "Mark reviewed")
	page.Expect("1 of 1 reviewed")

	page.Click(playwright.AriaRoleLink, "Annotated diff")
	page.Expect("1 of 1 reviewed")
	page.Click(playwright.AriaRoleButton, "Start")
	diff := page.Role(playwright.AriaRoleRegion, "File diff")
	refresh := func() {
		t.Helper()
		page.Click(playwright.AriaRoleButton, "Review options")
		page.Click(playwright.AriaRoleButton, "Refresh")
		page.Press("Escape")
	}
	page.ExpectIn(diff, "Three keeps the wait short.", "the note on its line")

	// The noted line moves, then changes: the note follows it, and then says so.
	write("retry.go", "package app\n\n// Tries is a limit.\nconst tries = 3\n")
	refresh()
	page.ExpectIn(diff, "Tries is a limit.", "the refreshed diff")
	page.ExpectGone("These lines are not in the diff.")
	write("retry.go", "package app\n\nconst tries = 4\n")
	refresh()
	page.ExpectIn(diff, "These lines are not in the diff.", "an edited line")

	publish(published.ID, "Retries again", `{"path":"retry.go","start":3,"quote":"const tries = 4","text":"Four now."}`)
	page.Expect("Retries again")
	page.Expect("0 of 1 reviewed")

	// A drawing that would leave something out says so, and the rest still reads.
	second := publish("", "Broken drawing", `{"path":"retry.go","start":3,"quote":"const tries = 4","text":"Still four."}`)
	data := json.RawMessage(`{"kind":"walkthrough","title":"Broken drawing","summary":"S","comparison":"worktree",
		"overview":{"kind":"flow","label":"F","nodes":[{"id":"a","label":"A","at":[0,0]}],"edges":[{"from":"a","to":"gone"}]},
		"steps":[{"title":"One","why":"W","notes":[{"path":"retry.go","start":3,"quote":"const tries = 4","text":"Still four."}]}]}`)
	if _, err := s.Client().OpenWidget(t.Context(), api.WidgetOpenParams{WidgetRef: api.WidgetRef{ID: second.ID}, Run: agent.Agent, Data: data}); err != nil {
		t.Fatal(err)
	}
	page.Goto("#/inbox/" + agent.Agent)
	page.Click(playwright.AriaRoleButton, "More")
	page.Click(playwright.AriaRoleLink, "Guide")
	page.Expect("a → gone needs two different known IDs.")
	page.ExpectIn(guide, "Still four.", "the note under a broken drawing")

	// The walkthrough chosen in one view is the one the other opens.
	page.Choose("Walkthrough", "Retries again")
	page.ExpectIn(guide, "Four now.", "the chosen walkthrough")
	page.Click(playwright.AriaRoleLink, "Annotated diff")
	page.ExpectVisible(page.Role(playwright.AriaRoleHeading, "Retries again"), "the same walkthrough in the other view")

	// A comparison too large to read at once loads a noted file when it is reached.
	if err := os.WriteFile(filepath.Join(root, "big.txt"), []byte(strings.Repeat("a long line of text\n", 70_000)), 0o600); err != nil {
		t.Fatal(err)
	}
	if output, err := s.Command("git", "-C", root, "add", "big.txt").CombinedOutput(); err != nil {
		t.Fatalf("git add: %v\n%s", err, output)
	}
	page.Click(playwright.AriaRoleLink, "Guide")
	page.Click(playwright.AriaRoleButton, "Refresh")
	page.ExpectIn(guide, "big.txt", "the large file")
	page.ExpectIn(guide, "const tries = 4", "a file the comparison left for later")
}

func TestTheAnnotatedDiffHasTheControlsOfChanges(t *testing.T) {
	t.Parallel()
	s, root := repoWorld(t, "")
	var notes []string
	for _, name := range []string{"alpha.go", "beta.go", "gamma.go", "omega.go"} {
		body := "package app\n" + strings.Repeat("\n// A line of "+name+" to scroll past.", 60) + "\nconst last = \"" + name + "\"\n"
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if name != "beta.go" {
			notes = append(notes, fmt.Sprintf(`{"title":"Step on %s","why":"Why.","notes":[{"path":%q,"start":62,"quote":%q,"text":"The note on %s."}]}`, name, name, fmt.Sprintf("const last = %q", name), name))
		}
	}
	agent, err := s.Client().Spawn(t.Context(), api.SpawnParams{Kind: "claude", Name: "author", Dir: root, Prompt: "make"})
	if err != nil {
		t.Fatal(err)
	}
	lastReply(t, s, "author", "ok: make")
	data := `{"kind":"walkthrough","title":"Constants","summary":"Four files.","comparison":"worktree","steps":[` + strings.Join(notes, ",") + `]}`
	if _, err := s.Client().OpenWidget(t.Context(), api.WidgetOpenParams{Run: agent.Agent, Title: "Constants", HTML: "<p>Open More, then Guide.</p>", Data: json.RawMessage(data)}); err != nil {
		t.Fatal(err)
	}
	page := browser.Open(t, s, browser.Size{Width: 1883, Height: 900}, "#/inbox/"+agent.Agent)
	need := playwright.NewPlaywrightAssertions(5000)
	button := func(name string) playwright.Locator { return page.Role(playwright.AriaRoleButton, name) }
	inView := func(text string) {
		t.Helper()
		if err := need.Locator(page.Text(text)).ToBeInViewport(); err != nil {
			t.Fatalf("%s: %v", text, err)
		}
	}
	page.Click(playwright.AriaRoleButton, "More")
	page.Click(playwright.AriaRoleLink, "Annotated diff")
	page.ExpectVisible(page.Role(playwright.AriaRoleHeading, "Constants"), "the overview")
	page.Click(playwright.AriaRoleButton, "Start")
	inView("The note on alpha.go.")
	page.ExpectGone("The note on gamma.go.")

	// One stream has the overview, every file and every note, and moves to the note asked for.
	page.Click(playwright.AriaRoleButton, "Continuous review")
	inView("The note on alpha.go.")
	beta := page.Role(playwright.AriaRoleArticle, "beta.go")
	page.ExpectVisible(beta, "a file with no note")
	page.Click(playwright.AriaRoleButton, "Next note")
	inView("The note on gamma.go.")
	page.Press("n")
	inView("The note on omega.go.")
	page.Click(playwright.AriaRoleButton, "Collapse all")
	page.ExpectGone("The note on omega.go.")
	page.Press("p")
	inView("The note on gamma.go.")
	page.ExpectGone("The note on omega.go.")
	page.Click(playwright.AriaRoleButton, "Expand all")

	// One file at a time opens on the file scrolled to, not on the note.
	if _, err := beta.Evaluate(`file => file.scrollIntoView({ block: "start" })`, nil); err != nil {
		t.Fatal(err)
	}
	if err := need.Locator(page.Locator(`button[title="beta.go"]`)).ToHaveAttribute("aria-current", "true"); err != nil {
		t.Fatal(err)
	}
	page.Click(playwright.AriaRoleButton, "Continuous review")
	inView("// A line of beta.go to scroll past.")
	page.Click(playwright.AriaRoleButton, "Back to the walkthrough")
	inView("The note on gamma.go.")
	page.Click(playwright.AriaRoleButton, "Continuous review")
	if err := page.Role(playwright.AriaRoleNavigation, "Steps").GetByText("Overview").Click(); err != nil {
		t.Fatal(err)
	}
	inView("Four files.")

	// A file of the reader's own choice leaves the walkthrough, which waits.
	page.Click(playwright.AriaRoleButton, "Find file…")
	page.Fill("Find changed file", "beta")
	page.Press("Enter")
	inView("// A line of beta.go to scroll past.")
	page.Click(playwright.AriaRoleButton, "Back to the overview")
	inView("Four files.")

	// Marks and modes are the ones Changes has.
	if err := beta.GetByRole(*playwright.AriaRoleButton, playwright.LocatorGetByRoleOptions{Name: "Mark viewed"}).Click(); err != nil {
		t.Fatal(err)
	}
	page.Click(playwright.AriaRoleLink, "Changes")
	if err := need.Locator(button("Continuous review")).ToHaveAttribute("aria-pressed", "true"); err != nil {
		t.Fatal(err)
	}
	page.ExpectVisible(beta.GetByRole(*playwright.AriaRoleButton, playwright.LocatorGetByRoleOptions{Name: "Viewed", Exact: playwright.Bool(true)}), "the file marked in the other view")
}

func TestTheGuideGivesCodeTheWidthOfItsPane(t *testing.T) {
	t.Parallel()
	s, root := repoWorld(t, "")
	if err := os.WriteFile(filepath.Join(root, "wide.go"), []byte("package app\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	agent, err := s.Client().Spawn(t.Context(), api.SpawnParams{Kind: "claude", Name: "author", Dir: root, Prompt: "make"})
	if err != nil {
		t.Fatal(err)
	}
	lastReply(t, s, "author", "ok: make")
	data := `{"kind":"walkthrough","title":"Wide","summary":"S","comparison":"worktree","steps":[{"title":"One","why":"W","notes":[{"path":"wide.go","start":1,"quote":"package app","text":"N"}]}]}`
	if _, err := s.Client().OpenWidget(t.Context(), api.WidgetOpenParams{Run: agent.Agent, Title: "Wide", HTML: "<p>Open More, then Guide.</p>", Data: json.RawMessage(data)}); err != nil {
		t.Fatal(err)
	}
	page := browser.Open(t, s, browser.Size{Width: 2560, Height: 900}, "#/inbox/"+agent.Agent)
	page.Click(playwright.AriaRoleButton, "More")
	page.Click(playwright.AriaRoleLink, "Guide")
	width := func(locator playwright.Locator, what string) float64 {
		t.Helper()
		page.ExpectVisible(locator, what)
		box, err := locator.BoundingBox()
		if err != nil || box == nil {
			t.Fatalf("%s has no box: %v", what, err)
		}
		return box.Width
	}
	code, pane := width(page.Role(playwright.AriaRoleArticle, "wide.go"), "the code"), width(page.Role(playwright.AriaRoleRegion, "Guide"), "the pane")
	if pane-code > 60 {
		t.Fatalf("the code has %.0fpx of a pane of %.0fpx", code, pane)
	}
}
