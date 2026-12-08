package web_test

import (
	"fmt"
	"os/exec"
	"testing"

	"github.com/napisani/muxsy/api/apiclient"
	"github.com/napisani/muxsy/e2e/browser"
	"github.com/napisani/muxsy/e2e/sandbox"
)

func TestExternalWebClientRecoversAfterDaemonRestart(t *testing.T) {
	s := sandbox.New(t)
	app := t.TempDir()
	build := exec.CommandContext(t.Context(), "make", "web-example", "WEB_EXAMPLE_OUT="+app)
	build.Dir = sandbox.ModuleRoot()
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build example board: %v\n%s", err, output)
	}
	config := func(listen, title string) string {
		return fmt.Sprintf(`
capabilities = { web = true }
listen = %q
web = { apps = { ["session-board"] = %q } }
ui_config = { ["session-board"] = { title = %q } }
`, listen, app, title)
	}
	s.WriteConfig(config("127.0.0.1:0", "First board title"))
	s.NewSession("alpha")
	page := browser.OpenApp(t, s, browser.Phone, "session-board")
	page.Expect("First board title")
	page.Expect("alpha")
	s.NewSession("event-before-restart")
	page.Expect("event-before-restart")

	hello, err := apiclient.FetchHello(t.Context(), s.Paths().Socket())
	if err != nil {
		t.Fatal(err)
	}
	s.StopDaemon()
	page.Expect("Disconnected; retrying")
	s.WriteConfig(config(hello.Listen, "Second board title"))
	s.Tmux("kill-session", "-t", "=event-before-restart")
	s.NewSession("present-at-restart")
	s.Client()
	page.Expect("Second board title")
	page.Expect("alpha")
	page.Expect("present-at-restart")
	page.ExpectGone("event-before-restart")
	s.NewSession("event-after-restart")
	page.Expect("event-after-restart")
}
