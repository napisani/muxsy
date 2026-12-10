package picker_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/e2e/agents/fakes"
)

func TestRRestartsAnIdleAgentOnTheSameConversationInTheSamePane(t *testing.T) {
	for _, fake := range fakes.All() {
		kind := fake.Program().Name
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			s, term, root := repoWorld(t)
			result := s.Muxsy("agent", "spawn", "--json", "--dir", root, "--worktree", "restart-demo", kind, "hello before restart")
			var started api.Spawned
			if result.Code != 0 || json.Unmarshal([]byte(result.Stdout), &started) != nil {
				t.Fatalf("spawn: %+v", result)
			}
			if waited := s.Muxsy("agent", "wait", "--timeout", "20s", started.Send); waited.Code != 0 {
				t.Fatalf("first turn: %+v", waited)
			}
			client := s.Client()
			list, err := client.ListSessions(t.Context())
			if err != nil || len(list.Agents) != 1 {
				t.Fatalf("before restart: agents=%+v err=%v", list.Agents, err)
			}
			before := list.Agents[0]
			if before.Session == "" {
				t.Fatal("no conversation to resume")
			}
			workspace := s.Tmux("display-message", "-p", "-t", before.Pane, "#{pane_current_path}")
			marker := filepath.Join(workspace, "uncommitted.txt")
			if workspace == root || os.WriteFile(marker, []byte("keep me"), 0o600) != nil {
				t.Fatalf("agent did not start in its own worktree: %s", workspace)
			}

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
				list, err := client.ListSessions(t.Context())
				if err != nil || len(list.Agents) != 1 || list.Agents[0].ID != before.ID || list.Agents[0].PID != before.PID {
					t.Fatalf("unsupported restart changed the run: agents=%+v err=%v", list.Agents, err)
				}
				return
			}
			term.Expect("Agent restarted and resumed")

			list, err = client.ListSessions(t.Context())
			if err != nil || len(list.Agents) != 1 {
				t.Fatalf("after restart: agents=%+v err=%v", list.Agents, err)
			}
			after := list.Agents[0]
			if after.ID == before.ID || after.PID == before.PID || after.Pane != before.Pane || after.Session != before.Session || after.Kind != before.Kind {
				t.Fatalf("restart changed the wrong identity: before=%+v after=%+v", before, after)
			}
			if got := s.Tmux("display-message", "-p", "-t", after.Pane, "#{pane_current_path}"); got != workspace {
				t.Fatalf("worktree changed: %s → %s", workspace, got)
			}
			if data, err := os.ReadFile(marker); err != nil || string(data) != "keep me" {
				t.Fatalf("worktree contents changed: %q, %v", data, err)
			}
			if old := s.Muxsy("agent", "send", before.ID, "must not follow the replacement"); old.Code == 0 {
				t.Fatalf("the old run ID still accepts a send: %+v", old)
			}
			if reply := s.Muxsy("agent", "read", "--last-reply", after.ID); reply.Code != 0 || !strings.Contains(reply.Stdout, "hello before restart") {
				t.Fatalf("the resumed run could not read its old reply: %+v", reply)
			}
		})
	}
}
