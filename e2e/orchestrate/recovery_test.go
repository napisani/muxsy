package orchestrate_test

import (
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/e2e/sandbox"
)

func TestRecoveryRefusesAPromptThatReachedTheAgent(t *testing.T) {
	t.Parallel()
	s := sandbox.New(t)
	ctx := t.Context()
	client := s.Client()
	started, err := client.Spawn(ctx, api.SpawnParams{Kind: "pi", Name: "crash", Dir: s.Home, Prompt: "already sent"})
	if err != nil {
		t.Fatal(err)
	}
	if waited := s.Muxsy("agent", "wait", "--timeout", "20s", started.Send); waited.Code != 0 {
		t.Fatalf("first turn: %+v", waited)
	}
	s.Tmux("run-shell", "-t", started.Pane, "kill -TERM #{pane_pid}")
	p := s.FailedLaunch("crash", api.LaunchFailure{})
	p.Resend = true
	if _, err := client.RecoverPane(ctx, p); err == nil {
		t.Fatal("accepted a delivered prompt")
	}
	p.Resend = false
	if result, err := client.RecoverPane(ctx, p); err != nil || result.Send != "" || result.Run == "" {
		t.Fatalf("retry without sending: %+v %v", result, err)
	}
}

func TestRecoverFailedLaunch(t *testing.T) {
	for _, action := range []string{"retry", "shell", "dismiss"} {
		t.Run(action, func(t *testing.T) {
			t.Parallel()
			s := sandbox.New(t)
			config, repair := s.FailLaunch("pi")
			s.WriteConfig(config)
			ctx := t.Context()
			client := s.Client()
			started, err := client.Spawn(ctx, api.SpawnParams{Kind: "pi", Name: "failed", Dir: s.Home, Prompt: "try once"})
			if err != nil {
				t.Fatal(err)
			}
			p := s.FailedLaunch("failed", api.LaunchFailure{Startup: true, Resend: true})
			if p.Pane != started.Pane || p.Run != started.Agent {
				t.Fatalf("recovery target: %+v", p)
			}
			p.Action, p.Resend, p.Last = action, action == "retry", action == "dismiss"
			if action == "dismiss" {
				stale := p
				stale.Last = false
				if _, err := client.RecoverPane(ctx, stale); err == nil {
					t.Fatal("dismissed a session without confirming its last pane")
				}
			}
			if action == "retry" {
				s.StopDaemon()
				client = s.Client()
			}
			repair()
			result, err := client.RecoverPane(ctx, p)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := client.RecoverPane(ctx, p); err == nil {
				t.Fatal("accepted a stale action")
			}
			switch action {
			case "retry":
				if result.Run == started.Agent || result.Send == "" || result.Send == started.Send {
					t.Fatalf("retry: %+v", result)
				}
				s.Eventually(15*time.Second, func() (bool, string) {
					last := s.Muxsy("agent", "read", "--last-reply", result.Run)
					return last.Stdout == "ok: try once\n", last.Stdout + last.Stderr
				})
			case "shell":
				if got := s.Tmux("display-message", "-pt", p.Pane, "#{pane_dead}:#{remain-on-exit}"); got != "0:off" {
					t.Fatalf("shell: %s", got)
				}
			case "dismiss":
				if s.Command("tmux", "has-session", "-t", "=failed").Run() == nil {
					t.Fatal("session survived dismissal")
				}
			}
		})
	}
}
