package orchestrate_test

import (
	"context"
	"errors"
	"testing"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/e2e/agents/fakes"
	"github.com/napisani/muxsy/e2e/sandbox"
)

func TestAgentActionsCanBeDisabledWithoutLosingTracking(t *testing.T) {
	s := sandbox.New(t)
	id, send := spawn(t, s, fakes.All()[0], "ask first [ask]")
	if got := wait(t, s, send); got != "needs_input" {
		t.Fatalf("expected a waiting agent, got %q", got)
	}
	s.StopDaemon()
	s.WriteConfig(`capabilities = { agents = { send = false, answer = false, launch = false } }`)
	ctx := context.Background()
	client := s.Client()
	if found := agent(t, s, id); found.ID != id || found.State == api.AgentExited {
		t.Fatalf("tracking lost the waiting agent: %+v", found)
	}
	_, err := client.Send(ctx, api.SendParams{Agent: id, Text: "hello"})
	assertDisabled(t, "send", err)
	screen, err := client.Read(ctx, api.ReadParams{Agent: id})
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.Input(ctx, api.InputParams{Agent: id, Text: "yes", ScreenHash: screen.ScreenHash})
	assertDisabled(t, "input", err)
	_, err = client.Spawn(ctx, api.SpawnParams{Kind: "claude", Name: "new", Dir: s.Home})
	assertDisabled(t, "spawn", err)
	_, err = client.Fork(ctx, api.ForkParams{Agent: id, Here: true})
	assertDisabled(t, "fork", err)
	_, err = client.WorktreeCreate(ctx, api.WorktreeCreateParams{
		Dir: s.Home, Agent: "claude",
		CreateWorktree: api.CreateWorktree{Start: api.Start{New: &api.StartNew{Line: "new"}}},
	})
	assertDisabled(t, "worktree create", err)
}

func TestLaunchWithoutMessagingRefusesFirstPromptButAllowsAnEmptyLaunch(t *testing.T) {
	s := sandbox.New(t)
	s.WriteConfig(`capabilities = { agents = { send = false } }`)
	ctx := context.Background()
	client := s.Client()
	_, err := client.Spawn(ctx, api.SpawnParams{Kind: "claude", Name: "with-prompt", Dir: s.Home, Prompt: "hello"})
	assertDisabled(t, "spawn with prompt", err)
	if started, err := client.Spawn(ctx, api.SpawnParams{Kind: "claude", Name: "no-prompt", Dir: s.Home}); err != nil || started.Agent == "" {
		t.Fatalf("spawn without prompt: %+v, %v", started, err)
	}
}

func assertDisabled(t *testing.T, action string, err error) {
	t.Helper()
	var rpc *api.Error
	if !errors.As(err, &rpc) || rpc.Code != api.CodeDisabled {
		t.Fatalf("%s: expected disabled, got %v", action, err)
	}
}
