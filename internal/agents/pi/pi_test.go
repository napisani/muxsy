package pi_test

import (
	_ "embed"
	"errors"
	"regexp"
	"slices"
	"testing"
	"time"

	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/agentstest"
	"github.com/napisani/muxsy/internal/agents/pi"
	"github.com/napisani/muxsy/internal/mux"
)

var program = pi.Program{}

func TestPiSequencesFromTheSpike(t *testing.T) {
	for name, test := range map[string]struct {
		events []string
		want   []string
	}{
		"a tool run": {
			[]string{"session_start", "agent_start r1", "tool_execution_start r1 bash", "agent_settled - - ok"},
			[]string{"settled", "working", "working", "settled/ok"},
		},
		"a dialog during a run": {
			[]string{"agent_start r1", "ui_prompt_start", "ui_prompt_end", "agent_settled - - aborted"},
			[]string{"working", "awaiting_input", "working", "settled/aborted"},
		},
		"a dialog outside a run": {
			[]string{"session_start", "ui_prompt_start", "ui_prompt_end", "session_shutdown"},
			[]string{"settled", "awaiting_input", "settled", "exited"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, states := agentstest.Replay(program, test.events...)
			agentstest.Expect(t, states, test.want...)
		})
	}
}

// A send held behind an unconfirmed one waits for a turn counted as begun and
// ended, which one lost agent_start must not prevent.
func TestPiCountsATurnWhoseStartReportWasLost(t *testing.T) {
	for name, events := range map[string][]string{
		"found by its tool call":           {"session_start", "tool_execution_start 1 bash", "agent_settled 1 - ok"},
		"found by its end":                 {"session_start", "agent_settled 1 - ok"},
		"the start arriving after the end": {"session_start", "agent_settled 1 - ok", "agent_start 1"},
		"an ordinary turn":                 {"session_start", "agent_start 1", "tool_execution_start 1 bash", "agent_settled 1 - ok"},
	} {
		t.Run(name, func(t *testing.T) {
			agent, states := agentstest.Replay(program, events...)
			if agent.Starts != 1 || agent.TurnsEnded != 1 || agent.State != agents.Settled {
				t.Fatalf("starts=%d ended=%d states=%v", agent.Starts, agent.TurnsEnded, states)
			}
		})
	}
}

func TestPiTurnNumbersRestartWithTheExtension(t *testing.T) {
	agent, states := agentstest.Replay(program,
		"session_start", "agent_start 1", "agent_settled 1 - ok", "session_start", "agent_start 1")
	if agent.Starts != 2 || agent.State != agents.Working {
		t.Fatalf("starts=%d states=%v", agent.Starts, states)
	}
}

func TestSettledPiWithAnUnrecognizedEditorStaysSettled(t *testing.T) {
	now := time.Now()
	a := agents.Agent{State: agents.Settled, Since: now, Outcome: agents.OK}
	if err := a.Mark(agents.MarkSettle, now, time.Time{}, now); err != nil {
		t.Fatal(err)
	}
	view := mux.ParseView("Custom editor\n> ", 2, 1)
	a.Look(program, view, now, now)
	later := now.Add(agents.BlockedAfter)
	a.Look(program, view, later, later)
	if a.Attention(later).Status != agents.StatusSettled || program.Composer(view).Deliverable() {
		t.Fatalf("unrecognized editor: %+v", a)
	}
	a.Apply(program, agents.Event{Event: "ui_prompt_start"}, later)
	if a.Attention(later).Status != agents.StatusNeedsYou {
		t.Fatal("settling hid a reported question")
	}
}

func TestPisComposerOnRealScreens(t *testing.T) {
	if got := program.Composer(agentstest.Captured(t, "idle")); got != (agents.Composer{Found: true}) {
		t.Errorf("idle: %+v", got)
	}
	draft := agentstest.Captured(t, "draft")
	if got := program.Composer(draft); got != (agents.Composer{Found: true, Draft: true}) {
		t.Errorf("draft: %+v", got)
	}
	draft.X = 0
	if got := program.Composer(draft); got != (agents.Composer{Found: true, Draft: true}) {
		t.Errorf("draft, cursor at its start: %+v", got)
	}
}

func TestPisLastReplyComesFromItsSessionFile(t *testing.T) {
	path := agentstest.Transcript(t,
		`{"type":"session","version":3,"id":"x"}`,
		`{"type":"message","message":{"role":"user","content":[{"type":"text","text":"hello"}]}}`,
		`{"type":"message","message":{"role":"assistant","content":[{"type":"thinking"},{"type":"text","text":"Checking."},{"type":"toolCall"}]}}`,
		`{"type":"message","message":{"role":"toolResult","content":[{"type":"text","text":"output"}]}}`,
		`{"type":"custom","customType":"x"}`,
		`{"type":"message","message":{"role":"assistant","content":[{"type":"thinking"},{"type":"text","text":"Hi!"}]}}`,
	)
	if reply, err := program.LastReply(path); err != nil || reply != "Hi!" {
		t.Fatalf("reply=%q err=%v", reply, err)
	}
}

// events are the Pi events Report reads; the extension must send exactly
// them.
var events = []string{"agent_settled", "agent_start", "resources", "selection", "session_shutdown", "session_start", "tool_execution_start", "ui_prompt_end", "ui_prompt_start"}

//go:embed muxsy-agent-state.ts
var extensionSource []byte

func TestTheExtensionSendsTheEventsReportReads(t *testing.T) {
	var sent []string
	for _, match := range regexp.MustCompile(`send\("([a-z_]+)"`).FindAllSubmatch(extensionSource, -1) {
		sent = append(sent, string(match[1]))
	}
	slices.Sort(sent)
	if !slices.Equal(slices.Compact(sent), events) {
		t.Fatalf("sends %v, want %v", sent, events)
	}
}

func TestPiResumesOnItsSessionFileElseItsID(t *testing.T) {
	file, ok := program.Resume([]string{"pi"}, agents.Conversation{ID: "abc", Transcript: "/s/abc.jsonl"})
	if !ok || !slices.Equal(file, []string{"pi", "--session", "/s/abc.jsonl"}) {
		t.Fatalf("file=%v ok=%v", file, ok)
	}
	id, ok := program.Resume([]string{"pi"}, agents.Conversation{ID: "abc"})
	if !ok || !slices.Equal(id, []string{"pi", "--session", "abc"}) {
		t.Fatalf("id=%v ok=%v", id, ok)
	}
	if _, ok := program.Resume([]string{"pi"}, agents.Conversation{}); ok {
		t.Fatal("resumed with nothing to resume")
	}
}

func TestPiForksItsSessionFileElseItsID(t *testing.T) {
	file, err := program.Fork([]string{"pi"}, agents.Conversation{ID: "abc", Transcript: "/s/abc.jsonl"}, "/elsewhere")
	if err != nil || !slices.Equal(file, []string{"pi", "--fork", "/s/abc.jsonl"}) {
		t.Fatalf("file=%v err=%v", file, err)
	}
	if id, err := program.Fork([]string{"pi"}, agents.Conversation{ID: "abc"}, "/elsewhere"); err != nil || !slices.Equal(id, []string{"pi", "--fork", "abc"}) {
		t.Fatalf("id=%v err=%v", id, err)
	}
	if _, err := program.Fork([]string{"pi"}, agents.Conversation{}, "/elsewhere"); !errors.Is(err, agents.ErrNoConversation) {
		t.Fatalf("nothing to fork: %v", err)
	}
}
