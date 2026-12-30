package agentstest

import (
	"fmt"
	"strings"
	"testing"

	"github.com/napisani/muxsy/internal/agents"
)

// Turns reads the conversation a page of one turn at a time, oldest last, and
// says of each turn "prompt [tool text; said] answer outcome".
func Turns(t *testing.T, historian agents.Historian, from agents.HistorySource) []string {
	t.Helper()
	var said []string
	for before := ""; ; {
		turns, err := historian.Turns(t.Context(), from, before, 1)
		if err != nil {
			t.Fatal(err)
		}
		for _, turn := range turns {
			if turn.ID == "" || turn.Began.IsZero() || turn.Ended.Before(turn.Began) {
				t.Errorf("a turn with no name or time: %+v", turn)
			}
			steps := make([]string, 0, len(turn.Steps))
			for _, step := range turn.Steps {
				steps = append(steps, strings.TrimSpace(step.Tool+" "+step.Text))
			}
			said = append(said, fmt.Sprintf("%s [%s] %s %s", turn.Prompt, strings.Join(steps, "; "), turn.Answer, turn.Outcome))
		}
		if len(turns) == 0 || turns[0].Cursor == "" {
			return said
		}
		before = turns[0].Cursor
	}
}

// FileTurns is Turns of a session file of lines.
func FileTurns(t *testing.T, historian agents.Historian, lines ...string) []string {
	t.Helper()
	return Turns(t, historian, agents.HistorySource{Conversation: agents.Conversation{Transcript: Transcript(t, lines...)}})
}
