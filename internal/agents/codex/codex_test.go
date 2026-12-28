package codex_test

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/agentstest"
	"github.com/napisani/muxsy/internal/agents/codex"
	"github.com/napisani/muxsy/internal/mux"
)

var program = codex.Program{}

func TestCodexSequencesFromTheSpike(t *testing.T) {
	for name, test := range map[string]struct {
		events []string
		want   []string
	}{
		"approval allowed": {
			[]string{"SessionStart", "UserPromptSubmit t1", "PreToolUse t1 shell", "PermissionRequest t1 shell", "PostToolUse t1 shell", "Stop t1"},
			[]string{"settled", "working", "working", "awaiting_approval", "working", "settled/ok"},
		},
		"denied with Escape": {
			[]string{"UserPromptSubmit t1", "PreToolUse t1 shell", "PermissionRequest t1 shell", "Interrupt t1"},
			[]string{"working", "working", "awaiting_approval", "settled/aborted"},
		},
		"a question in plan mode": {
			[]string{"UserPromptSubmit t1", "PreToolUse t1 request_user_input", "PostToolUse t1 request_user_input", "Stop t1"},
			[]string{"working", "awaiting_input", "working", "settled/ok"},
		},
		"a subagent's turn closes before its parent's": {
			[]string{"UserPromptSubmit t1", "PreToolUse t1 spawn", "UserPromptSubmit t2", "SubagentStop t2", "PostToolUse t1 spawn", "Stop t1"},
			[]string{"working", "working", "working", "working", "working", "settled/ok"},
		},
		"busy input steers the same turn": {
			[]string{"UserPromptSubmit t1", "UserPromptSubmit t1", "Stop t1"},
			[]string{"working", "working", "settled/ok"},
		},
		"a turn whose Stop was lost ends with the next one": {
			[]string{"UserPromptSubmit t1", "UserPromptSubmit t2", "Stop t2"},
			[]string{"working", "working", "settled/ok"},
		},
		"notify is ignored": {
			[]string{"UserPromptSubmit t1", "agent-turn-complete t1"},
			[]string{"working", "working"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, states := agentstest.Replay(program, test.events...)
			agentstest.Expect(t, states, test.want...)
		})
	}
}

func TestCodexsComposerOnRealScreens(t *testing.T) {
	// The idle capture keeps the escapes that draw its placeholder faint.
	if got := program.Composer(agentstest.Captured(t, "idle")); got != (agents.Composer{Found: true}) {
		t.Errorf("idle: %+v", got)
	}
	draft := agentstest.Captured(t, "draft")
	if got := program.Composer(draft); got != (agents.Composer{Found: true, Draft: true}) {
		t.Errorf("draft: %+v", got)
	}
	draft.X = 2
	if got := program.Composer(draft); got != (agents.Composer{Found: true, Draft: true}) {
		t.Errorf("draft, cursor at its start: %+v", got)
	}
	for name, screen := range map[string]string{
		"trust":       "  Trust this folder?\n› 1. Trust and continue\n  2. Back\n  enter continue · esc back\n",
		"hook review": "  UserPromptSubmit      2           1           1           When the user submit\n↓\n  t trust all · enter review · esc close\n› \n",
	} {
		if got := program.Composer(mux.ParseView(screen, 2, 3)); got.Deliverable() || !got.Dialog {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestCodexsLastReplyIsItsLastTurnsAnswer(t *testing.T) {
	path := agentstest.Transcript(t,
		`{"type":"session_meta","payload":{"id":"x"}}`,
		`{"type":"event_msg","payload":{"type":"task_complete","last_agent_message":"First."}}`,
		`{"type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"partial"}]}}`,
		`{"type":"event_msg","payload":{"type":"task_complete","last_agent_message":"CODEXPONG\n"}}`,
		`{"type":"event_msg","payload":{"type":"token_count"}}`,
	)
	if reply, err := program.LastReply(path); err != nil || reply != "CODEXPONG" {
		t.Fatalf("reply=%q err=%v", reply, err)
	}
	if _, err := program.LastReply(filepath.Join(t.TempDir(), "missing")); !errors.Is(err, agents.ErrNoTranscript) {
		t.Fatalf("a missing file: %v", err)
	}
}

// events are the hooks Report reads; the adapter must install exactly them.
var events = []string{"Interrupt", "PermissionRequest", "PostToolUse", "PreToolUse", "SessionEnd", "SessionStart", "Stop", "SubagentStop", "UserPromptSubmit"}

func TestTheAdapterInstallsTheHooksReportReads(t *testing.T) {
	var file struct {
		Hooks map[string][]struct {
			Hooks []struct {
				Command string `json:"command"`
			} `json:"hooks"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal(program.Adapter(), &file); err != nil {
		t.Fatal(err)
	}
	var installed []string
	for event, groups := range file.Hooks {
		installed = append(installed, event)
		if len(groups) != 1 || len(groups[0].Hooks) != 1 || groups[0].Hooks[0].Command != "muxsy internal agent-event codex" {
			t.Fatalf("%s: %+v", event, groups)
		}
	}
	slices.Sort(installed)
	if !slices.Equal(installed, events) {
		t.Fatalf("installs %v, want %v", installed, events)
	}
}

func TestCodexReportsTheModelEvenWhenStateDoesNotChange(t *testing.T) {
	agent := agents.Agent{State: agents.Working, Since: agentstest.At, Source: agents.ScreenSource}
	event, ok := program.FromHook([]byte(`{"hook_event_name":"PreToolUse","model":"gpt-test"}`))
	if !ok || !agent.Apply(program, event, agentstest.At) || agent.Selection.Model != "gpt-test" || agent.Source != agents.ScreenSource {
		t.Fatalf("agent=%+v", agent)
	}
}

func TestAHookNamesTheTurnByTurnID(t *testing.T) {
	event, ok := program.FromHook([]byte(`{"hook_event_name":"SessionStart","prompt_id":"p1","turn_id":"t9","source":"startup"}`))
	if !ok || event.Turn != "t9" || event.Detail != "startup" {
		t.Fatalf("event=%+v ok=%v", event, ok)
	}
	stop, _ := program.FromHook([]byte(`{"hook_event_name":"Stop","turn_id":"t9","last_assistant_message":"CODEXPONG"}`))
	sub, _ := program.FromHook([]byte(`{"hook_event_name":"SubagentStop","turn_id":"t8","last_assistant_message":"sub"}`))
	if stop.Reply != "CODEXPONG" || sub.Reply != "" {
		t.Fatalf("stop=%+v subagent stop=%+v", stop, sub)
	}
	if _, ok := program.FromHook([]byte(`{}`)); ok {
		t.Error("a hook with no event read as a report")
	}
}

func TestAnAgentMuxsyStartsGetsItsMCPServerForThatRunOnly(t *testing.T) {
	args := program.MCPArgs([]string{"/nix/bin/muxsy", "agent", "mcp"}, map[string]string{"MUXSY_RUNTIME_DIR": "/run/m"})
	want := []string{"-c", `mcp_servers.muxsy.command="/nix/bin/muxsy"`, "-c", `mcp_servers.muxsy.args=["agent","mcp"]`, "-c", `mcp_servers.muxsy.env.MUXSY_RUNTIME_DIR="/run/m"`}
	if !slices.Equal(args, want) {
		t.Fatalf("args=%q", args)
	}
}

func TestCodexResumesWithItsResumeSubcommand(t *testing.T) {
	got, ok := program.Resume([]string{"codex"}, agents.Conversation{ID: "0192"})
	if !ok || !slices.Equal(got, []string{"codex", "resume", "0192"}) {
		t.Fatalf("got=%v ok=%v", got, ok)
	}
	if _, ok := program.Resume([]string{"codex"}, agents.Conversation{}); ok {
		t.Fatal("resumed with no session id")
	}
}

func TestCodexForksWithItsForkSubcommand(t *testing.T) {
	got, err := program.Fork([]string{"codex"}, agents.Conversation{ID: "0192"}, "/elsewhere")
	if err != nil || !slices.Equal(got, []string{"codex", "fork", "0192"}) {
		t.Fatalf("got=%v err=%v", got, err)
	}
	if _, err := program.Fork([]string{"codex"}, agents.Conversation{}, "/elsewhere"); !errors.Is(err, agents.ErrNoConversation) {
		t.Fatalf("no session id: %v", err)
	}
}
