// Package screenshots_test makes the README's screenshots from the real
// picker and web page running against fake agents. It does nothing unless
// MUXSY_SCREENSHOTS names the directory to write PNGs into:
//
//	MUXSY_SCREENSHOTS=/tmp/shots go test -count=1 ./screenshots/
//
// The picker's PNGs come with tui-test's window frame, which is cropped off
// to the 2000x1050 terminal before converting all of them for docs/images:
//
//	gm convert picker-inbox.png -crop 2000x1050+78+132 +repage picker-inbox.png
//	cwebp -q 88 picker-inbox.png -o ../../docs/images/picker-inbox.webp
//
// The federated and automations shots start a Docker container.
package screenshots_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mxschmitt/playwright-go"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/e2e/browser"
	"github.com/napisani/muxsy/e2e/remote"
	"github.com/napisani/muxsy/e2e/sandbox"
	"github.com/napisani/muxsy/e2e/tui"
)

// The terminal a picker screenshot shows, and how much it is enlarged.
const (
	termCols = 100
	termRows = 25
	termZoom = 2
)

// outDir is where the PNGs go; the test skips without it.
func outDir(t *testing.T) string {
	t.Helper()
	dir := os.Getenv("MUXSY_SCREENSHOTS")
	if dir == "" {
		t.Skip("set MUXSY_SCREENSHOTS to a directory to write screenshots")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

// pickerWorld is a sandbox with one session, main, shown in a terminal
// whose Ctrl+b f opens `muxsy tui args` in a popup filling the terminal.
func pickerWorld(t *testing.T, config, args string) (*sandbox.Sandbox, *tui.Terminal) {
	t.Helper()
	s := sandbox.New(t)
	s.WriteConfig(config)
	s.NewSession("main")
	s.Tmux("set-option", "-g", "status", "off")
	s.Tmux("bind-key", "f", "display-popup", "-b", "rounded", "-w", "100%", "-h", "100%", "-E", "muxsy tui "+args)
	return s, tui.AttachSize(t, s, "main", termCols, termRows)
}

func open(term *tui.Terminal, header string) {
	term.Press("Ctrl+b")
	term.Type("f")
	term.Expect(header)
}

func spawn(t *testing.T, s *sandbox.Sandbox, name, prompt string, state api.AgentState) {
	t.Helper()
	if result := s.Muxsy("agent", "spawn", "--name", name, "claude", prompt); result.Code != 0 {
		t.Fatalf("spawn %s: %s", name, result.Stderr)
	}
	s.Eventually(40*time.Second, func() (bool, string) {
		list, err := s.Client().ListSessions(context.Background())
		if err != nil {
			return false, err.Error()
		}
		for _, agent := range list.Agents {
			if agent.State == state {
				return true, ""
			}
		}
		return false, fmt.Sprintf("agents: %+v", list.Agents)
	})
}

func TestPickerInbox(t *testing.T) {
	dir := outDir(t)
	s, term := pickerWorld(t, "", "inbox")
	spawn(t, s, "review-checkout", "Which checkout scenario should I test? [question]", api.AgentAwaitingInput)
	open(term, "muxsy · Inbox")
	term.Expect("1 need you")
	term.Expect("Which file should I use?")
	term.Screenshot(filepath.Join(dir, "picker-inbox.png"), termZoom)
}

func TestWebInbox(t *testing.T) {
	dir := outDir(t)
	s := sandbox.New(t)
	s.WriteConfig(browser.Listen)
	s.NewSession("main")
	spawn(t, s, "review-checkout", "Which checkout scenario should I test? [question]", api.AgentAwaitingInput)
	if result := s.Muxsy("agent", "spawn", "--name", "search-index", "claude", "Check the search index."); result.Code != 0 {
		t.Fatal(result.Stderr)
	}
	for _, size := range []struct {
		name string
		size browser.Size
	}{
		{"web-inbox-desktop", browser.Size{Width: 1280, Height: 800, Scale: 2}},
		{"web-inbox-phone", browser.Size{Width: 390, Height: 844, Phone: true, Scale: 3}},
	} {
		page := browser.Open(t, s, size.size, "#/inbox")
		page.Expect("search-index")
		page.Expect("review-checkout")
		if !size.size.Phone {
			if err := page.Link("search-index").Click(); err != nil {
				t.Fatal(err)
			}
			page.Expect("ok: Check the search index.")
		}
		anonymize(t, page)
		if _, err := page.Playwright().Screenshot(playwright.PageScreenshotOptions{Path: playwright.String(filepath.Join(dir, size.name+".png"))}); err != nil {
			t.Fatal(err)
		}
	}
}

// anonymize replaces this machine's name in the page with "laptop".
func anonymize(t *testing.T, page *browser.Page) {
	t.Helper()
	host, err := os.Hostname()
	if err != nil {
		t.Fatal(err)
	}
	page.Eval(`(host) => {
		const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
		for (let node = walker.nextNode(); node; node = walker.nextNode()) {
			node.textContent = node.textContent.replaceAll(host, "laptop");
		}
	}`, strings.ToLower(strings.SplitN(host, ".", 2)[0]))
}

// repo is a trusted git checkout called app under ~/code, which init.lua's
// repos offers.
func repo(t *testing.T, s *sandbox.Sandbox) {
	t.Helper()
	home, err := filepath.EvalSymlinks(s.Home)
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(home, "code", "app")
	for _, args := range [][]string{
		{"init", "-q", "-b", "main", root},
		{"-C", root, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-q", "--allow-empty", "-m", "first"},
	} {
		if output, err := s.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, output)
		}
	}
	if err := os.WriteFile(filepath.Join(root, ".muxsy.lua"), []byte("return {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if result := s.Muxsy("repo", "trust", "--yes", root); result.Code != 0 {
		t.Fatalf("trust: %s", result.Stderr)
	}
	s.Eventually(10*time.Second, func() (bool, string) {
		listed := s.Muxsy("repo", "list")
		return strings.Contains(listed.Stdout, root), "repo list: " + listed.Stdout + listed.Stderr
	})
}

func TestPickerCreate(t *testing.T) {
	dir := outDir(t)
	s, term := pickerWorld(t, `repos = { roots = { "~/code" } }`, "create")
	repo(t, s)
	open(term, "New session")
	term.Press("Shift+Tab", "Shift+Tab")
	term.Expect(" app ")
	term.Type("a")
	term.Expect("Open as")
	term.Press("Tab", "Tab", "Right", "Tab")
	term.Expect("branch name")
	term.Type("review/checkout")
	term.Press("Tab")
	term.Type("Review the checkout changes. Do not edit files.")
	term.Expect("Creates a session running claude")
	term.Screenshot(filepath.Join(dir, "picker-create.png"), termZoom)
}

// The rules run on a host called buildbox, so that the picker shows its name
// and not this machine's.
func TestPickerAutomations(t *testing.T) {
	dir := outDir(t)
	s := sandbox.New(t)
	host := remote.Start(t, s, "buildbox", remote.Hostname("buildbox"))
	host.Run(`cat > ~/.config/muxsy/init.lua <<'LUA'
capabilities = { federation = { accept = true } }
automations = {
  ["review-implementation"] = {
    host = muxsy_host,
    event = { on = "agent.settled", session = "implementation", outcome = "ok" },
    target = { session = "review" },
    prompt = "Review the implementation changes.",
  },
}
LUA`)
	for _, name := range []string{"implementation", "review", "test-suite"} {
		host.Run("tmux new-session -d -s " + name + " -x 120 -y 40")
	}
	host.Run(`muxsy automation add --name status-check --every 30m --session test-suite "Report what remains."`)
	s.WriteConfig(`hosts = { buildbox = "buildbox" }`)
	s.NewSession("main")
	s.Tmux("set-option", "-g", "status", "off")
	s.Tmux("bind-key", "f", "display-popup", "-b", "rounded", "-w", "100%", "-h", "100%", "-E", "muxsy tui automations")
	term := tui.AttachSize(t, s, "main", termCols, termRows)
	waitForSessions(t, s, 3)
	open(term, "AUTOMATIONS")
	term.Expect("review-implementation")
	term.Expect("status-check")
	term.Screenshot(filepath.Join(dir, "picker-automations.png"), termZoom)
}

// waitForSessions waits until n of buildbox's sessions are live here.
func waitForSessions(t *testing.T, s *sandbox.Sandbox, n int) {
	t.Helper()
	s.Eventually(90*time.Second, func() (bool, string) {
		list, err := s.Client().ListSessions(context.Background())
		if err != nil {
			return false, err.Error()
		}
		live := 0
		for _, session := range list.All {
			if session.Host == "buildbox" && session.Freshness == api.Live {
				live++
			}
		}
		return live == n, fmt.Sprintf("sessions=%v hosts=%+v", list.All, list.HostStates)
	})
}

func TestPickerFederated(t *testing.T) {
	dir := outDir(t)
	s := sandbox.New(t)
	host := remote.Start(t, s, "buildbox")
	s.WriteConfig(`hosts = { buildbox = "buildbox" }`)
	host.Run("tmux new-session -d -s build-logs -x 120 -y 40 'printf \"Build preview\\nAll 42 tests passed\\n\"; exec sh'")
	host.Run("tmux new-session -d -s review -x 120 -y 40")
	host.Run("tmux new-session -d -s test-suite -x 120 -y 40")
	s.NewSession("implementation")
	s.NewSession("review")
	s.Tmux("set-option", "-g", "status", "off")
	s.Tmux("bind-key", "f", "display-popup", "-b", "rounded", "-w", "100%", "-h", "100%", "-E", "muxsy tui")
	term := tui.AttachSize(t, s, "implementation", termCols, termRows)
	waitForSessions(t, s, 3)
	open(term, "5 sessions")
	term.Type("build-logs")
	term.Expect("All 42 tests passed")
	for range len("build-logs") {
		term.Press("Backspace")
	}
	term.Expect("implementation")
	term.Press("Down", "Down")
	term.Expect("build-logs · terminal")
	term.Expect("All 42 tests passed")
	term.Screenshot(filepath.Join(dir, "picker-federated.png"), termZoom)
}
