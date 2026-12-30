package agents

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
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

func TestAnIncompleteTranscriptRecordCannotReplaceTheLastCompleteReply(t *testing.T) {
	first := `{"type":"message","message":{"role":"assistant","content":[{"type":"text","text":"first"}]}}`
	next := `{"type":"message","message":{"role":"assistant","content":[{"type":"toolCall"},{"type":"text","text":"second"}]}}`
	path := filepath.Join(t.TempDir(), "session.jsonl")
	for cut := 0; cut <= len(next); cut++ {
		if err := os.WriteFile(path, []byte(first+"\n"+next[:cut]), 0o600); err != nil {
			t.Fatal(err)
		}
		want := "first"
		if cut == len(next) {
			want = "second"
		}
		got, err := MessageReply(path, func(kind string) bool { return kind == "message" })
		if err != nil || got != want {
			t.Fatalf("after %d bytes: %q, %v; want %q", cut, got, err, want)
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

// An agent's report names the file, and could name anything.
func TestOnlyARegularFileIsReadAsARecord(t *testing.T) {
	dir := t.TempDir()
	pipe := filepath.Join(dir, "pipe")
	if err := unix.Mkfifo(pipe, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{pipe, dir} {
		if _, _, err := OpenRecord(path); err == nil || errors.Is(err, ErrNoTranscript) {
			t.Errorf("%s: %v", path, err)
		}
	}
	for _, path := range []string{"", filepath.Join(dir, "not written yet")} {
		if _, _, err := OpenRecord(path); !errors.Is(err, ErrNoTranscript) {
			t.Errorf("%q: %v", path, err)
		}
	}
}
