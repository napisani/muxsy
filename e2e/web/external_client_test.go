package web_test

import (
	"fmt"
	"os/exec"
	"testing"

	"github.com/napisani/muxsy/api/apiclient"
	"github.com/napisani/muxsy/e2e/browser"
	"github.com/napisani/muxsy/e2e/remote"
	"github.com/napisani/muxsy/e2e/sandbox"
)

func buildSessionBoard(t *testing.T) string {
	t.Helper()
	app := t.TempDir()
	build := exec.CommandContext(t.Context(), "make", "web-example", "WEB_EXAMPLE_OUT="+app)
	build.Dir = sandbox.ModuleRoot()
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build example board: %v\n%s", err, output)
	}
	return app
}

func TestExternalWebClientKeepsTheOtherHostsSameID(t *testing.T) {
	s := sandbox.New(t)
	host := remote.Start(t, s, "remote")
	host.Run("tmux -L default new-session -d -s db")
	s.WriteConfig(fmt.Sprintf(`
capabilities = { web = true }
listen = "127.0.0.1:0"
hosts = { remote = "remote" }
web = { apps = { ["session-board"] = %q } }
`, buildSessionBoard(t)))
	s.NewSession("alpha")
	page := browser.OpenApp(t, s, browser.Phone, "session-board")
	page.Expect("alpha")
	page.Expect("remote/db")
	list, err := s.Client().ListSessions(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	ids := make(map[string]string)
	for _, row := range list.All {
		ids[row.Name] = row.ShortID
	}
	if ids["alpha"] == "" || ids["alpha"] != ids["db"] {
		t.Fatalf("expected colliding IDs on separate hosts: %+v", list.All)
	}
	host.Run("tmux -L default kill-session -t =db")
	page.ExpectGone("remote/db")
	page.Expect("alpha")
}

func TestExternalWebClientRecoversAfterDaemonRestart(t *testing.T) {
	s := sandbox.New(t)
	app := buildSessionBoard(t)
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
