package worktrees_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/e2e/sandbox"
)

func TestRetryWorktreeAgentDoesNotRepeatSetup(t *testing.T) {
	s := sandbox.New(t)
	config, repair := s.FailLaunch("pi")
	s.WriteConfig(config)
	root := newRepo(t, s, `return {
  profiles = { review = { env = { MODE = "review" } } },
  setup = { commands = { "echo once >> setup.log" } },
  prepare_layout = function(ev)
    if ev.agent.prompt and ev.reason == "create" then
      return { panes = { { setup = true, agent = true, env = { ROLE = "reader" } } } }
    end
  end,
}`)
	created := create(t, s, root, "retry", "--profile", "review", "--agent", "pi", "--prompt", "try once")
	ctx := t.Context()
	p := s.FailedLaunch("retry", api.LaunchFailure{Startup: true, Resend: true})
	if p.Run != created.Agent {
		t.Fatalf("recovery target: %+v", p)
	}
	repair()
	s.StopDaemon()
	s.WriteConfig(`agents = { pi = { command = { "sh", "-c", [[test "$MODE:$ROLE:$MUXSY_WORKTREE_NAME" = review:reader:retry || exit 23; exec pi "$@"]], "retry" } } }`)
	result, err := s.Client().RecoverPane(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	s.Eventually(15*time.Second, func() (bool, string) {
		last := s.Muxsy("agent", "read", "--last-reply", result.Run)
		return last.Stdout == "ok: try once\n", last.Stdout + last.Stderr
	})
	log, err := os.ReadFile(filepath.Join(root+"__worktrees", "retry", "setup.log"))
	if err != nil || string(log) != "once\n" {
		t.Fatalf("setup=%q err=%v", log, err)
	}
}
