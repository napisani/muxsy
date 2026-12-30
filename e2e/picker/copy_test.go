package picker_test

import (
	"testing"
	"time"
)

// The picker hands the reply to the terminal, as Neovim and tmux do, so it
// reaches the person's clipboard from any host. Here that terminal is tmux.
func TestTheLastReplyIsCopied(t *testing.T) {
	t.Parallel()
	s, term := world(t)
	s.Tmux("set-option", "-s", "set-clipboard", "on")
	if result := s.Muxsy("agent", "spawn", "--name", "agent", "claude", "say hello"); result.Code != 0 {
		t.Fatalf("spawn: %s", result.Stderr)
	}
	s.Eventually(20*time.Second, func() (bool, string) {
		reply := s.Muxsy("agent", "read", "--last-reply", "agent")
		return reply.Stdout == "ok: say hello\n", "last reply: " + reply.Stdout + reply.Stderr
	})
	pick(term)
	term.Type("agent")
	term.Press("Escape")
	term.Expect("NORMAL")
	term.Type("y")
	term.Expect("Copied the last reply")
	s.Eventually(5*time.Second, func() (bool, string) {
		buffer, err := s.Command("tmux", "show-buffer").CombinedOutput()
		return err == nil && string(buffer) == "ok: say hello", "clipboard: " + string(buffer)
	})
}
