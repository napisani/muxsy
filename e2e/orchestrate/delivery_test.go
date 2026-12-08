package orchestrate_test

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/e2e/agents/claude"
	"github.com/napisani/muxsy/e2e/sandbox"
)

func TestALateStartReportCannotConfirmTheNextSend(t *testing.T) {
	s := sandbox.New(t)
	hook := filepath.Join(s.Root, "start.json")
	report := filepath.Join(s.Root, "report")
	finish := filepath.Join(s.Root, "finish")
	t.Cleanup(func() {
		_ = os.WriteFile(report, nil, 0o600)
		_ = os.WriteFile(finish, nil, 0o600)
	})

	fake := claude.Agent{}
	prompt, err := fake.DelayedStartPrompt(s.Home, hook, report, finish)
	if err != nil {
		t.Fatal(err)
	}
	id, first := spawn(t, s, fake, prompt)
	ctx := t.Context()
	client := s.Client()
	status := func(send string) api.Send {
		t.Helper()
		result, err := client.SendStatus(ctx, api.SendStatusParams{Send: send})
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	s.Eventually(20*time.Second, func() (bool, string) {
		state := status(first).State
		return state == api.SendIndeterminate, "first Send: " + state
	})
	firstHook, err := os.ReadFile(hook)
	if err != nil || len(firstHook) == 0 {
		t.Fatalf("no captured report from the first turn: %v", err)
	}

	// If the second Enter reaches tmux, release the delayed report after it.
	s.Tmux("set-hook", "-g", "after-send-keys", fmt.Sprintf("run-shell 'touch %s'", report))
	second, err := client.Send(ctx, api.SendParams{Agent: id, Text: "second"})
	if err != nil {
		t.Fatal(err)
	}
	var observed api.Send
	s.Eventually(15*time.Second, func() (bool, string) {
		observed = status(second.ID)
		return observed.State == api.SendHeld || observed.State == api.SendSubmitted || observed.State == api.SendIndeterminate,
			"second Send: " + observed.State
	})
	if observed.State != api.SendHeld || !strings.Contains(observed.Reason, first) {
		t.Errorf("second Send = %s (%s), want held because of %s", observed.State, observed.Reason, first)
	} else if _, err := os.Stat(report); !os.IsNotExist(err) {
		t.Errorf("the held Send still pressed Enter (release marker: %v)", err)
	}
	if err := os.WriteFile(report, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	s.Eventually(5*time.Second, func() (bool, string) {
		state := agent(t, s, id).State
		return state == api.AgentWorking, "report from the first turn did not land: " + string(state)
	})
	if captured, err := os.ReadFile(hook); err != nil || !bytes.Equal(captured, firstHook) {
		t.Fatalf("the captured report changed: the fake must not have started a second turn (err=%v)", err)
	}
	if err := os.WriteFile(finish, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	settles(t, s, id, api.OutcomeOK)
	if got := status(second.ID); got.State != api.SendHeld || !strings.Contains(got.Reason, first) {
		t.Fatalf("after the old turn ended, second Send = %s (%s)", got.State, got.Reason)
	}
	s.StopDaemon()
	client = s.Client()
	s.Eventually(5*time.Second, func() (bool, string) {
		got := status(second.ID)
		return got.State == api.SendHeld && strings.Contains(got.Reason, first), "after restart: " + got.State + " " + got.Reason
	})
}
