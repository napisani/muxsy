package picker_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/e2e/agents/fakes"
	agentsapi "github.com/napisani/muxsy/internal/agents"
)

func TestRRestartsAnIdleAgentOnTheSameConversationInTheSamePane(t *testing.T) {
	for _, fake := range fakes.All() {
		kind := fake.Program().Name
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			_, resumes := fakes.Program(fake).(agentsapi.Resumer)
			if _, quits := fakes.Program(fake).(agentsapi.Quitter); !resumes || !quits {
				t.Skip(kind + " cannot be restarted")
			}
			s, term, root := repoWorld(t)
			result := s.Muxsy("agent", "spawn", "--json", "--dir", root, "--worktree", "restart-demo", kind, "hello before restart")
			var started api.Spawned
			if result.Code != 0 || json.Unmarshal([]byte(result.Stdout), &started) != nil {
				t.Fatalf("spawn: %+v", result)
			}
			if waited := s.Muxsy("agent", "wait", "--timeout", "20s", started.Send); waited.Code != 0 {
				t.Fatalf("first turn: %+v", waited)
			}
			before := agentInSession(t, s, "restart-demo")
			if before.ID != started.Agent || before.Session == "" || before.PID <= 0 {
				t.Fatalf("no running conversation to resume: %+v", before)
			}
			checkPane := func(agent api.Agent) {
				t.Helper()
				got := s.Tmux("display-message", "-p", "-t", agent.Pane, "#{pane_pid}:#{pane_dead}")
				if got != fmt.Sprintf("%d:0", agent.PID) {
					t.Fatalf("pane %s: pid:dead = %s, want live agent %s (pid %d)", agent.Pane, got, agent.ID, agent.PID)
				}
			}
			checkPane(before)
			workspace := s.Tmux("display-message", "-p", "-t", before.Pane, "#{pane_current_path}")
			marker := filepath.Join(workspace, "uncommitted.txt")
			if workspace == root || os.WriteFile(marker, []byte("keep me"), 0o600) != nil {
				t.Fatalf("agent did not start in its own worktree: %s", workspace)
			}

			if other := s.Muxsy("agent", "spawn", "--name", "neighbor", kind, "stay here"); other.Code != 0 {
				t.Fatalf("spawn neighbor: %+v", other)
			}
			lastReply(t, s, "neighbor", "ok: stay here")
			neighbor := agentInSession(t, s, "neighbor")
			checkPane(neighbor)

			pick(term)
			term.Type("restart-demo")
			term.Press("Escape")
			draftVisible := func(want bool) {
				s.Eventually(3*time.Second, func() (bool, string) {
					screen := s.Tmux("capture-pane", "-p", "-t", before.Pane)
					return strings.Contains(screen, "keep this draft") == want, screen
				})
			}
			s.Tmux("send-keys", "-l", "-t", before.Pane, "keep this draft")
			draftVisible(true)
			term.Type("R")
			term.Expect("restart requires an empty composer")
			if got := s.Tmux("capture-pane", "-p", "-t", before.Pane); !strings.Contains(got, "keep this draft") {
				t.Fatalf("the draft was lost:\n%s", got)
			}
			s.Tmux("send-keys", "-t", before.Pane, "C-u")
			draftVisible(false)
			s.Tmux("set-buffer", "-b", "muxsy-test-guard", "probe")
			fullGuard := s.Tmux("list-buffers", "-F", "#{buffer_full}") == "probe"
			s.Tmux("delete-buffer", "-b", "muxsy-test-guard")
			term.Type("R")
			if !fullGuard {
				term.Expect("restart requires tmux's full-screen guard")
				if got := agentInSession(t, s, "restart-demo"); got.ID != before.ID || got.PID != before.PID {
					t.Fatalf("unsupported restart changed the run: %+v", got)
				}
				checkPane(before)
				t.Skip("verified safe refusal; this tmux lacks the full-screen guard needed to exercise resume")
			}
			term.Expect("Agent restarted and resumed")

			if err := syscall.Kill(before.PID, 0); err == nil {
				t.Fatalf("picker reported success but old process %d is still running", before.PID)
			} else if !errors.Is(err, syscall.ESRCH) {
				t.Fatalf("checking old process %d: %v", before.PID, err)
			}
			after := agentInSession(t, s, "restart-demo")
			if after.ID == before.ID || after.PID == before.PID || after.Pane != before.Pane || after.Session != before.Session || after.Kind != before.Kind {
				t.Fatalf("restart changed the wrong identity: before=%+v after=%+v", before, after)
			}
			checkPane(after)
			if got := s.Tmux("display-message", "-p", "-t", after.Pane, "#{pane_current_path}"); got != workspace {
				t.Fatalf("worktree changed: %s → %s", workspace, got)
			}
			if data, err := os.ReadFile(marker); err != nil || string(data) != "keep me" {
				t.Fatalf("worktree contents changed: %q, %v", data, err)
			}
			if old := s.Muxsy("agent", "send", before.ID, "must not follow the replacement"); old.Code == 0 {
				t.Fatalf("the old run ID still accepts a send: %+v", old)
			}
			if reply := s.Muxsy("agent", "read", "--last-reply", after.ID); reply.Code != 0 || strings.TrimSpace(reply.Stdout) != "ok: hello before restart" {
				t.Fatalf("the resumed run could not read its old reply: %+v", reply)
			}

			term.Type("r")
			term.Expect("Reply to " + kind + " in restart-demo:")
			// The fake runs the shell as its child, so the reply identifies the process that handled it.
			term.Type("after restart [shell echo $PPID]")
			term.Press("Enter")
			term.Expect("Sent to " + kind + " in restart-demo")
			lastReply(t, s, after.ID, fmt.Sprintf("ok: after restart (shell: %d)", after.PID))
			if got := agentInSession(t, s, "restart-demo"); got.ID != after.ID || got.Session != before.Session {
				t.Fatalf("follow-up changed the conversation: %+v", got)
			}
			if got := agentInSession(t, s, "neighbor"); got.ID != neighbor.ID || got.Session != neighbor.Session || got.PID != neighbor.PID {
				t.Fatalf("restart disturbed the other session: before=%+v after=%+v", neighbor, got)
			}
			checkPane(neighbor)
			t.Logf("pane %s resumed conversation %s: PID %d → %d; neighbor stayed at %d", after.Pane, after.Session, before.PID, after.PID, neighbor.PID)
		})
	}
}
