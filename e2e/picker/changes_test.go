package picker_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/e2e/sandbox"
)

func agentInSession(t *testing.T, s *sandbox.Sandbox, name string) api.Agent {
	t.Helper()
	list, err := s.Client().ListSessions(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range list.All {
		if entry.Name != name {
			continue
		}
		for _, window := range entry.Windows {
			for _, pane := range window.Panes {
				for _, agent := range list.Agents {
					if agent.Pane == pane.ID && agent.State != api.AgentExited {
						return agent
					}
				}
			}
		}
	}
	return api.Agent{}
}

func TestPickerComparesPublishedAndLocalPRChanges(t *testing.T) {
	t.Parallel()
	s, term, root := repoWorld(t)
	git := func(args ...string) string {
		t.Helper()
		output, err := s.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, output)
		}
		return strings.TrimSpace(string(output))
	}
	commit := func(text string) string {
		git("-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-qm", text, "--allow-empty")
		return git("rev-parse", "HEAD")
	}
	git("switch", "-qc", "stack-base")
	parent := commit("stacked parent")
	git("switch", "-qc", "feature")
	head := commit("published")
	tip := commit("local")
	git("remote", "add", "origin", "https://github.com/example/app.git")
	gh := `#!/bin/sh
if [ "$1" != api ]; then echo '[]'; exit; fi
printf '%s\n' '[{"number":17,"state":"open","base":{"ref":"stack-base","sha":"` + parent + `","repo":{"full_name":"example/app"}},"head":{"ref":"feature","sha":"` + head + `","repo":{"full_name":"example/app"}}}]'
`
	if err := os.WriteFile(filepath.Join(s.Bin, "gh"), []byte(gh), 0o755); err != nil {
		t.Fatal(err)
	}
	viewer := filepath.Join(s.Root, "viewer")
	const script = `printf 'NO FETCH: %s\n' "$GIT_NO_LAZY_FETCH"
printf 'VIEW: %s\nBASE: %s\nAFTER: %s.\n' "$MUXSY_DIFF_COMPARISON" "$MUXSY_DIFF_BASE" "$MUXSY_DIFF_AFTER"
read -r done
`
	if err := os.WriteFile(viewer, []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}
	s.WriteConfig(fmt.Sprintf(`ui_config = { picker = { diff_comparisons = true, diff_command = { "/bin/sh", %q } } }`, viewer))
	s.Eventually(10*time.Second, func() (bool, string) {
		config, err := s.Client().UIConfig(t.Context(), "picker")
		return strings.Contains(string(config), "diff_comparisons"), fmt.Sprintf("picker config: %s (%v)", config, err)
	})
	if result := s.Muxsy("agent", "spawn", "--name", "pr-view", "--dir", root, "pi", "review"); result.Code != 0 {
		t.Fatal(result.Stderr)
	}
	lastReply(t, s, "pr-view", "ok: review")
	pick(term)
	term.Type("pr-view")
	term.ExpectGone("beta")
	term.Press("Escape")
	term.Type("C")
	term.Expect("Published PR")
	term.Expect("PR + local")
	term.Press("Escape")
	term.ExpectGone("Published PR")
	for _, test := range []struct{ keys, mode, before, after string }{
		{"", "worktree", tip, ""},
		{"j", "published", parent, head},
		{"jj", "pr-local", parent, ""},
	} {
		term.Type("C")
		term.Expect("Published PR")
		if test.keys != "" {
			term.Type(test.keys)
		}
		term.Press("Enter")
		term.Expect("VIEW: " + test.mode)
		term.Expect("NO FETCH: 1")
		term.Expect("BASE: " + test.before)
		term.Expect("AFTER: " + test.after + ".")
		term.Press("Enter")
		term.Expect(header)
	}
	term.Type("I")
	term.Expect("muxsy · Inbox")
	term.Type("C")
	term.Expect("Published PR")
	term.Press("Down")
	term.Press("Enter")
	term.Expect("AFTER: " + head + ".")
	term.Press("Enter")
	term.Expect("muxsy · Inbox")
}

func TestChangesOpensTheSelectedLocalPaneAndReturnsToThePicker(t *testing.T) {
	t.Parallel()
	s, term, root := repoWorld(t)
	viewer := filepath.Join(s.Root, "test viewer")
	const script = `printf 'CHECKOUT: %s\nBASE: %s\nKIND: %s\nCONVERSATION: %s\nARG: %s\n' "$(pwd -P)" "$MUXSY_DIFF_BASE" "$MUXSY_DIFF_AGENT_KIND" "$MUXSY_DIFF_CONVERSATION" "$1"
read -r done
`
	if err := os.WriteFile(viewer, []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}
	s.WriteConfig(fmt.Sprintf(`ui_config = { picker = { diff_command = { "/bin/sh", %q, "literal $HOME; argument" } } }`, viewer))
	s.Eventually(10*time.Second, func() (bool, string) {
		config, err := s.Client().UIConfig(t.Context(), "picker")
		return strings.Contains(string(config), "diff_command"), fmt.Sprintf("picker config: %s (%v)", config, err)
	})
	s.Tmux("new-session", "-d", "-s", "diff-shell", "-c", root)
	pick(term)
	term.Type("diff-shell")
	// The picker can open before the daemon has listed the new session.
	term.Expect("diff-shell · terminal")
	term.Press("Escape")
	term.Type("C")
	term.Expect("CHECKOUT: " + root)
	term.Expect("BASE: HEAD")
	term.Expect("ARG: literal $HOME; argument")
	term.Press("Enter")
	term.Expect(header)
	term.ExpectGone("beta")
	term.Type("q")
	closed(s, term)
	waitShown(s, "alpha")

	for _, row := range []struct{ name, prompt string }{{"diff-other", "which file [question]"}, {"diff-chosen", "show changes"}} {
		if result := s.Muxsy("agent", "spawn", "--name", row.name, "--dir", root, "pi", row.prompt); result.Code != 0 {
			t.Fatalf("spawn: %s", result.Stderr)
		}
	}
	lastReply(t, s, "diff-chosen", "ok: show changes")
	s.Eventually(10*time.Second, func() (bool, string) {
		agent := agentInSession(t, s, "diff-other")
		return agent.State == api.AgentAwaitingInput, fmt.Sprintf("other Pi is %v", agent.State)
	})
	s.Tmux("split-window", "-t", "diff-chosen", "-c", s.Home)
	chosen := agentInSession(t, s, "diff-chosen")
	if chosen.Session == "" || chosen.Session == agentInSession(t, s, "diff-other").Session {
		t.Fatal("expected distinct Pi conversations")
	}
	pick(term)
	term.Press("Escape")
	term.Type("I")
	term.Expect("NEEDS YOU (1)")
	term.Expect("UNREAD (1)")
	term.Type("j")
	for range 2 {
		term.Type("C")
		term.Expect("CHECKOUT: " + root)
		term.Expect("KIND: pi")
		term.Expect("CONVERSATION: " + chosen.Session)
		term.Press("Enter")
		term.Expect("muxsy · Inbox")
	}
	waitShown(s, "alpha")
	if agent := agentInSession(t, s, "diff-chosen"); agent.Attention == nil || agent.Attention.Status != api.AttentionUnread {
		t.Fatalf("opening Changes marked the agent seen: %+v", agent.Attention)
	}
}
