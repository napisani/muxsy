package devin

import (
	"path/filepath"
	"testing"

	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/agentstest"
)

func TestTurnsOfTheRecordedTranscript(t *testing.T) {
	from := agents.HistorySource{Conversation: agents.Conversation{Transcript: filepath.Join("testdata", "transcript.json")}}
	got := agentstest.Turns(t, Program{}, from)
	agentstest.Expect(t, got,
		"Use your ask_user_question tool to ask me whether I prefer tea or coffee. Then reply with my answer. [ask_user_question] You prefer **tea**. ",
		"Run this shell command: printf hello > probe.txt [exec printf hello > probe.txt && cat probe.txt] Done — `probe.txt` now contains `hello` (no trailing newline, since `printf` doesn't add one). ",
	)
}
