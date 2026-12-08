package picker_test

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/napisani/muxsy/e2e/sandbox"
	"github.com/napisani/muxsy/e2e/tui"
)

func TestExternalTUIRecoversAfterDaemonRestart(t *testing.T) {
	s := sandbox.New(t)
	binary := filepath.Join(t.TempDir(), "example-picker")
	build := exec.CommandContext(t.Context(), "go", "build", "-o", binary, "./examples/tui")
	build.Dir = sandbox.ModuleRoot()
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build example picker: %v\n%s", err, output)
	}

	s.WriteConfig(`ui_config = { ["example-tui"] = { title = "First picker title" } }`)
	s.NewSession("alpha")
	s.NewSession("beta")
	s.Tmux("send-keys", "-t", "=beta:", "printf 'preview-%s\\n' ready", "Enter")
	s.Client()
	term := tui.Attach(t, s, "alpha")
	term.Type("'" + strings.ReplaceAll(binary, "'", "'\\''") + "'")
	term.Press("Enter")
	term.Expect("First picker title")
	term.Expect("beta")

	s.NewSession("event-before-restart")
	term.Expect("event-before-restart")
	s.StopDaemon()
	term.Expect("Disconnected; retrying")
	s.WriteConfig(`ui_config = { ["example-tui"] = { title = "Second picker title" } }`)
	s.Tmux("kill-session", "-t", "=event-before-restart")
	s.NewSession("present-at-restart")
	s.Client()
	term.Expect("Second picker title")
	term.Expect("present-at-restart")
	term.ExpectGone("event-before-restart")
	s.NewSession("event-after-restart")
	term.Expect("event-after-restart")

	term.Press("Down", "p")
	term.Expect("preview-ready")
	term.Press("Enter")
	s.Eventually(5*time.Second, func() (bool, string) {
		name := s.Tmux("list-clients", "-F", "#{client_session}")
		return name == "beta", "the client shows " + name + "\n" + term.Screen()
	})
}
