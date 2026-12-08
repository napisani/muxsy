package agents

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTranscript(t *testing.T, lines ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "session.jsonl")
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestALastReplyNeedsAKnownSessionFile(t *testing.T) {
	for _, path := range []string{"", filepath.Join(t.TempDir(), "missing")} {
		if err := ReadTranscript(path, func([]byte) {}); !errors.Is(err, ErrNoTranscript) {
			t.Errorf("%q: err=%v", path, err)
		}
	}
}

func TestMessageReplyIsTheTextAfterTheLastToolCallOrPrompt(t *testing.T) {
	isMessage := func(lineType string) bool { return lineType == "message" }
	path := writeTranscript(t,
		`{"type":"message","message":{"role":"assistant","content":[{"type":"text","text":"Before."}]}}`,
		`{"type":"message","message":{"role":"user","content":"a prompt"}}`,
		`{"type":"message","message":{"role":"assistant","content":[{"type":"text","text":"Looking."},{"type":"tool_use"}]}}`,
		`{"type":"other","message":{"role":"assistant","content":[{"type":"text","text":"skipped"}]}}`,
		`{"type":"message","isSidechain":true,"message":{"role":"assistant","content":[{"type":"text","text":"subagent"}]}}`,
		`{"type":"message","message":{"role":"assistant","content":[{"type":"text","text":" Done. "}]}}`,
	)
	if reply, err := MessageReply(path, isMessage); err != nil || reply != "Done." {
		t.Fatalf("reply=%q err=%v", reply, err)
	}
}
