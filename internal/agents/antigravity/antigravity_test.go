package antigravity_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/agentstest"
	"github.com/napisani/muxsy/internal/agents/antigravity"
	"github.com/napisani/muxsy/internal/mux"
)

func TestLoginIsNotAComposer(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("testdata/login.txt")
	if err != nil {
		t.Fatal(err)
	}
	got := (antigravity.Program{}).Composer(mux.ParseView(string(data), 30, 13))
	if got.Deliverable() || !got.Dialog {
		t.Fatalf("sign-in screen: %+v", got)
	}
}

func TestRepeatedInvocationsCountAsOneTurn(t *testing.T) {
	t.Parallel()
	program := antigravity.Program{}
	var agent agents.Agent
	for _, payload := range []string{
		`{"hookEventName":"SessionStart","conversationId":"test"}`,
		`{"hookEventName":"PreInvocation","conversationId":"test","lastUserInput":"` + strings.Repeat("x", 80<<10) + `"}`,
		`{"hookEventName":"PreInvocation","conversationId":"test"}`,
		`{"hookEventName":"Stop","conversationId":"test","terminationReason":"USER_CANCELED"}`,
	} {
		event, ok := program.FromHook([]byte(payload))
		if !ok || event.Prompt != "" {
			t.Fatalf("wanted a hook without the (potentially huge) user text, got %s", event.Event)
		}
		agent.Apply(program, event, time.Now())
	}
	if agent.Starts != 1 || agent.TurnsEnded != 1 || agent.Outcome != agents.Aborted {
		t.Fatalf("starts=%d ended=%d outcome=%s", agent.Starts, agent.TurnsEnded, agent.Outcome)
	}
}

func TestConversationTextCannotHoldTheAntigravityComposer(t *testing.T) {
	t.Parallel()
	screen := "Use Continue? [y/n]\nesc to cancel a timer\n────────\n> \n────────\n? for shortcuts"
	if got := (antigravity.Program{}).Composer(mux.ParseView(screen, 2, 3)); !got.Deliverable() {
		t.Fatalf("conversation text held the idle composer: %+v", got)
	}
}

func TestReplyComesAfterTheLastToolCall(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	path := filepath.Join(home, ".gemini", "antigravity-cli", "brain", "probe", ".system_generated", "logs", "transcript.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	transcript := strings.Join([]string{
		`{"type":"USER_INPUT","content":"older prompt"}`,
		`{"type":"PLANNER_RESPONSE","content":"older answer"}`,
		`{"type":"USER_INPUT","content":"new prompt"}`,
		`{"type":"PLANNER_RESPONSE","content":"opening a file","tool_calls":[{"name":"view_file"}]}`,
		`{"type":"GENERIC","content":"tool output"}`,
		`{"type":"PLANNER_RESPONSE","content":"  final answer  "}`,
	}, "\n")
	if err := os.WriteFile(path, []byte(transcript), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := (antigravity.Program{}).LastReply(path)
	if err != nil || got != "final answer" {
		t.Fatalf("reply=%q err=%v", got, err)
	}
}

func TestTurnsOfATranscript(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	path := filepath.Join(home, ".gemini", "antigravity-cli", "brain", "probe", ".system_generated", "logs", "transcript.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	transcript := strings.Join([]string{
		`{"type":"USER_INPUT","content":"fix it","created_at":"2026-12-29T10:00:00Z"}`,
		`{"type":"PLANNER_RESPONSE","content":"Looking.","created_at":"2026-12-29T10:00:01Z","tool_calls":[{"name":"run_command","args":{"command":"ls"}}]}`,
		`{"type":"GENERIC","content":"tool output","created_at":"2026-12-29T10:00:02Z"}`,
		`{"type":"PLANNER_RESPONSE","content":"Fixed.","created_at":"2026-12-29T10:00:03Z"}`,
		`{"type":"USER_INPUT","content":"and that","created_at":"2026-12-29T10:01:00Z"}`,
		"",
	}, "\n")
	if err := os.WriteFile(path, []byte(transcript), 0o600); err != nil {
		t.Fatal(err)
	}
	from := agents.HistorySource{Conversation: agents.Conversation{Transcript: path}}
	agentstest.Expect(t, agentstest.Turns(t, antigravity.Program{}, from), "and that []  ", "fix it [Looking.; run_command ls] Fixed. ")
	// A hook cannot point muxsy at another file.
	from.Transcript = filepath.Join(home, "elsewhere.jsonl")
	if _, err := (antigravity.Program{}).Turns(t.Context(), from, "", 5); !errors.Is(err, agents.ErrNoTranscript) {
		t.Fatalf("a file of someone else's: %v", err)
	}
}
