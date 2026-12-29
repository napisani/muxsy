package sandbox

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/napisani/muxsy/api"
)

// Input runs `muxsy agent input` for keys on the screen hashed screen, and
// returns the screen it left and that screen's hash. An agent can redraw
// between a test's read and its keys, which muxsy then refuses to type: the
// test looks again, as a person is told to.
func (s *Sandbox) Input(id, screen string, keys ...string) (after, hash string) {
	s.t.Helper()
	for attempt := 1; ; attempt++ {
		result := s.Muxsy(append([]string{"agent", "input", "--screen", screen, id}, keys...)...)
		if result.Code == 0 {
			for line := range strings.Lines(result.Stderr) {
				if found, ok := strings.CutPrefix(strings.TrimSpace(line), "screen "); ok {
					return result.Stdout, found
				}
			}
			s.t.Fatalf("agent input printed no hash:\n%s", result.Stderr)
		}
		if attempt == 5 || !strings.Contains(result.Stderr, "screen changed") {
			s.t.Fatalf("agent input %s: exit %d\n%s%s", strings.Join(keys, " "), result.Code, result.Stdout, result.Stderr)
		}
		var read api.ReadResult
		if err := json.Unmarshal([]byte(s.Muxsy("agent", "read", "--json", id).Stdout), &read); err != nil {
			s.t.Fatal(err)
		}
		screen = read.ScreenHash
	}
}

// WaitAnswered is what a wait on send says once the agent has taken the
// answer just typed: until it reports that, it still needs one.
func (s *Sandbox) WaitAnswered(send string) string {
	s.t.Helper()
	var got string
	s.Eventually(30*time.Second, func() (bool, string) {
		got = strings.TrimSpace(s.Muxsy("agent", "wait", "--timeout", "30s", send).Stdout)
		return got != "needs_input", "the agent still asks"
	})
	return got
}
