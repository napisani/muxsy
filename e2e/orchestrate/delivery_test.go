package orchestrate_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/e2e/agents/claude"
	"github.com/napisani/muxsy/e2e/agents/pi"
	"github.com/napisani/muxsy/e2e/sandbox"
)

func TestDisabledPaneHoldsPiSendUntilInputReturns(t *testing.T) {
	t.Parallel()
	for _, pane := range []struct {
		name, block, unblock, reason string
	}{
		{
			name:    "input disabled",
			block:   "select-pane -d",
			unblock: "select-pane -e",
			reason:  "input is disabled",
		},
		{
			name:    "copy mode",
			block:   "copy-mode",
			unblock: "copy-mode -q",
			reason:  "copy mode",
		},
	} {
		t.Run(pane.name, func(t *testing.T) {
			t.Parallel()
			holdsPiSend(t, strings.Fields(pane.block), strings.Fields(pane.unblock), pane.reason)
		})
	}
}

func holdsPiSend(t *testing.T, block, unblock []string, reason string) {
	s := sandbox.New(t)
	id, first := spawn(t, s, pi.Agent{}, "ready")
	if got := wait(t, s, first); got != "reached" {
		t.Fatalf("initial turn: %q", got)
	}
	pane := agent(t, s, id).Pane
	s.Tmux(append(block, "-t", pane)...)
	// tmux accepts both commands even when it discards the input.
	writes := filepath.Join(s.Root, "writes")
	for _, command := range []string{"paste-buffer", "send-keys"} {
		s.Tmux("set-hook", "-g", "after-"+command, fmt.Sprintf("run-shell 'echo %s >> %s'", command, writes))
	}
	client := s.Client()
	message := "review\n" + strings.Repeat("check the diff → report findings\n", 30) + "end"
	send, err := client.Send(t.Context(), api.SendParams{Agent: id, Text: message})
	if err != nil {
		t.Fatal(err)
	}
	s.Eventually(5*time.Second, func() (bool, string) {
		got, err := client.SendStatus(t.Context(), api.SendStatusParams{Send: send.ID})
		if err != nil {
			t.Fatal(err)
		}
		if data, err := os.ReadFile(writes); !os.IsNotExist(err) {
			t.Fatalf("writes while the pane takes none: %q (err=%v)", data, err)
		}
		return got.State == api.SendHeld && strings.Contains(got.Reason, reason), got.State + ": " + got.Reason
	})

	s.Tmux(append(unblock, "-t", pane)...)
	if got := wait(t, s, send.ID); got != "reached" {
		t.Fatalf("after the pane takes input again: %q", got)
	}
	if data, err := os.ReadFile(writes); err != nil || string(data) != "paste-buffer\nsend-keys\n" {
		t.Fatalf("want one paste and Enter, got %q (err=%v)", data, err)
	}
	files, err := filepath.Glob(filepath.Join(s.Home, ".pi", "agent", "sessions", "*", "*.jsonl"))
	if err != nil || len(files) != 1 {
		t.Fatalf("Pi transcripts: %v (err=%v)", files, err)
	}
	quoted, err := json.Marshal(message)
	if err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(files[0]); err != nil || bytes.Count(data, quoted) != 1 {
		t.Fatalf("expected the complete prompt once in Pi's transcript (err=%v)", err)
	}
}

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
	third, err := client.Send(ctx, api.SendParams{Agent: id, Text: "third"})
	if err != nil {
		t.Fatal(err)
	}
	if got := status(third.ID); got.State != api.SendQueued || !strings.Contains(got.Reason, second.ID) || !strings.Contains(got.Reason, first) {
		t.Errorf("third Send = %s (%s), want queued behind %s because of %s", got.State, got.Reason, second.ID, first)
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
	// The old report has landed and its turn ended, so the second Send is
	// typed. This fake records its prompt instead of reporting the start.
	s.Eventually(15*time.Second, func() (bool, string) {
		captured, _ := os.ReadFile(hook)
		got := status(second.ID)
		return bytes.Contains(captured, []byte("second")), "after the old turn ended: " + got.State + " " + got.Reason
	})
}
