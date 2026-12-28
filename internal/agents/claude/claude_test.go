package claude_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/agentstest"
	"github.com/napisani/muxsy/internal/agents/claude"
	"github.com/napisani/muxsy/internal/mux"
)

var program = claude.Program{}

func TestClaudeSequencesFromTheSpike(t *testing.T) {
	for name, test := range map[string]struct {
		events []string
		want   []string
	}{
		"approval allowed": {
			[]string{"SessionStart - - startup", "UserPromptSubmit p1", "PreToolUse p1 Bash", "PermissionRequest p1 Bash", "Notification p1 - permission_prompt", "PostToolUse p1 Bash", "Stop p1"},
			[]string{"settled", "working", "working", "awaiting_approval", "awaiting_approval", "working", "settled/ok"},
		},
		"a question uses the permission hooks": {
			[]string{"UserPromptSubmit p1", "PreToolUse p1 AskUserQuestion", "PermissionRequest p1 AskUserQuestion", "Notification p1 - permission_prompt", "PostToolUse p1 AskUserQuestion", "Stop p1"},
			[]string{"working", "working", "awaiting_input", "awaiting_input", "working", "settled/ok"},
		},
		"a prompt queued while busy keeps it working past the first Stop": {
			[]string{"UserPromptSubmit p1", "UserPromptSubmit p2", "Stop p1", "PreToolUse p2 Bash", "Stop p2"},
			[]string{"working", "working", "working", "working", "settled/ok"},
		},
		"a queued prompt reports the running turn's id, then a new one on Stop": {
			[]string{"UserPromptSubmit p1", "UserPromptSubmit p1", "Stop p1", "Stop p2"},
			[]string{"working", "working", "working", "settled/ok"},
		},
		"a background subagent outlives Stop": {
			[]string{"UserPromptSubmit p1", "PreToolUse p1 Agent", "SubagentStart p1 - - x1", "PostToolUse p1 Agent", "Stop p1", "SubagentStop p1 - - x1"},
			[]string{"working", "working", "working", "working", "working", "settled/ok"},
		},
		"a failed tool does not fail the turn": {
			[]string{"UserPromptSubmit p1", "PreToolUse p1 Bash", "PostToolUseFailure p1 Bash", "Stop p1"},
			[]string{"working", "working", "working", "settled/ok"},
		},
		"StopFailure is an error": {
			[]string{"UserPromptSubmit p1", "StopFailure p1"},
			[]string{"working", "settled/errored"},
		},
		"a compaction's session start is not a fresh session": {
			[]string{"UserPromptSubmit p1", "SessionStart - - compact", "SessionEnd"},
			[]string{"working", "working", "exited"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, states := agentstest.Replay(program, test.events...)
			agentstest.Expect(t, states, test.want...)
		})
	}
}

func TestClaudesInterruptIsSeenOnScreenOnlyWhenANewNoticeAppears(t *testing.T) {
	agent, _ := agentstest.Replay(program, "SessionStart - - startup", "UserPromptSubmit p1")
	agent.Interrupts = 1
	at := agentstest.At
	if program.ApplyScreen(agent, agents.Screen{Notices: 1, Busy: true}, at) {
		t.Fatal("an old notice ended the turn")
	}
	if !program.ApplyScreen(agent, agents.Screen{Notices: 2}, at) || agent.State != agents.Settled || agent.Outcome != agents.Aborted || agent.Source != agents.ScreenSource {
		t.Fatalf("agent=%+v", agent)
	}
	agent.Apply(program, agents.Event{Event: "UserPromptSubmit", Turn: "p2"}, at)
	if program.ApplyScreen(agent, agents.Screen{Notices: 2, Busy: true}, at) || agent.State != agents.Working {
		t.Fatalf("the same notice ended the next turn: %+v", agent)
	}
}

func TestANoticeScrolledAwayLowersTheCountANewOneMustPass(t *testing.T) {
	agent, _ := agentstest.Replay(program, "UserPromptSubmit p1")
	agent.Interrupts = 2
	at := agentstest.At
	if program.ApplyScreen(agent, agents.Screen{Notices: 1, Busy: true}, at) || agent.Interrupts != 1 {
		t.Fatalf("agent=%+v", agent)
	}
	if !program.ApplyScreen(agent, agents.Screen{Notices: 2, Busy: true}, at) || agent.Outcome != agents.Aborted {
		t.Fatalf("a new notice after one scrolled away: %+v", agent)
	}
}

func TestAClaudeTurnInterruptedBeforeAnyOutputIsSeenWhenItsScreenShowsItEnded(t *testing.T) {
	at := agentstest.At
	agent, _ := agentstest.Replay(program, "UserPromptSubmit p1")
	idle := agents.Screen{Ended: true}
	if program.ApplyScreen(agent, idle, at) || agent.State != agents.Working {
		t.Fatal("one idle look settled the turn")
	}
	if !program.ApplyScreen(agent, idle, at) || agent.State != agents.Settled || agent.Outcome != agents.Aborted {
		t.Fatalf("agent=%+v", agent)
	}
	busy, _ := agentstest.Replay(program, "UserPromptSubmit p1")
	program.ApplyScreen(busy, idle, at)
	program.ApplyScreen(busy, agents.Screen{Busy: true, Ended: true}, at)
	if program.ApplyScreen(busy, idle, at) || busy.State != agents.Working {
		t.Fatal("idle looks that were not in a row settled the turn")
	}
	background, _ := agentstest.Replay(program, "UserPromptSubmit p1", "SubagentStart p1 - - x1", "Stop p1")
	program.ApplyScreen(background, idle, at)
	if program.ApplyScreen(background, idle, at) || background.State != agents.Working {
		t.Fatal("an idle screen settled an agent whose subagent runs")
	}
	if program.ReadScreen("✻ Thinking… · esc to interrupt\n⎿  Interrupted · What should Claude do instead?") != (agents.Screen{Notices: 1, Busy: true}) {
		t.Fatal("ReadScreen")
	}
}

func TestClaudesComposerOnRealScreens(t *testing.T) {
	if got := program.Composer(agentstest.Captured(t, "idle")); got != (agents.Composer{Found: true}) {
		t.Errorf("idle: %+v", got)
	}
	draft := agentstest.Captured(t, "draft")
	if got := program.Composer(draft); got != (agents.Composer{Found: true, Draft: true}) {
		t.Errorf("draft: %+v", got)
	}
	// Moved to the draft's start, the cursor has nothing before it.
	draft.X = 2
	if got := program.Composer(draft); got != (agents.Composer{Found: true, Draft: true}) {
		t.Errorf("draft, cursor at its start: %+v", got)
	}
}

func TestClaudesDialogsHoldDelivery(t *testing.T) {
	trust := " Quick safety check: Is this a project you created or one you trust?\n ❯ No, exit\n   Yes, I trust this folder\n Enter to confirm · Esc to cancel\n"
	if got := program.Composer(mux.ParseView(trust, 1, 1)); got.Deliverable() || !got.Dialog {
		t.Errorf("dialog: %+v", got)
	}
	// A message quoting a dialog is drawn indented under its bullet.
	quoted := "⏺ It said:\n    Enter to confirm · Esc to cancel\n────\n❯ \n────\n"
	if got := program.Composer(mux.ParseView(quoted, 2, 3)); !got.Deliverable() {
		t.Errorf("quoted dialog: %+v", got)
	}
}

func TestClaudesLastReplyIsTheTextAfterItsLastToolCall(t *testing.T) {
	path := agentstest.Transcript(t,
		`{"type":"user","message":{"role":"user","content":"fix it"}}`,
		`{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"Looking."},{"type":"tool_use","name":"Bash"}]}}`,
		`{"type":"user","message":{"role":"user","content":[{"type":"tool_result","content":"ok"}]}}`,
		`{"type":"api-request-blob","message":{"role":"assistant","content":[{"type":"text","text":"echo"}]}}`,
		`{"type":"assistant","isSidechain":true,"message":{"role":"assistant","content":[{"type":"text","text":"subagent"}]}}`,
		`{"type":"assistant","message":{"role":"assistant","content":[{"type":"thinking","thinking":"hm"}]}}`,
		`{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"Fixed it."}]}}`,
		`{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"Tests pass."}]}}`,
		`not json`,
	)
	if reply, err := program.LastReply(path); err != nil || reply != "Fixed it.\n\nTests pass." {
		t.Fatalf("reply=%q err=%v", reply, err)
	}
}

// events are the hooks Report reads; the adapter must install exactly them,
// or the agent's state silently stops.
var events = []string{"Notification", "PermissionRequest", "PostCompact", "PostModelSwitch", "PostToolUse", "PostToolUseFailure", "PreToolUse", "SessionEnd", "SessionStart", "Stop", "StopFailure", "SubagentStart", "SubagentStop", "UserPromptSubmit"}

func TestTheAdapterInstallsTheHooksReportReads(t *testing.T) {
	var file struct {
		Hooks map[string][]struct {
			Matcher string `json:"matcher"`
			Hooks   []struct {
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
		if len(groups) != 1 || len(groups[0].Hooks) != 1 || groups[0].Hooks[0].Command != "muxsy internal agent-event claude" {
			t.Fatalf("%s: %+v", event, groups)
		}
	}
	slices.Sort(installed)
	if !slices.Equal(installed, events) {
		t.Fatalf("installs %v, want %v", installed, events)
	}
	if file.Hooks["SessionStart"][0].Matcher != "startup|resume|clear" || file.Hooks["Notification"][0].Matcher != "permission_prompt|elicitation_dialog" {
		t.Fatalf("matchers: %+v", file.Hooks)
	}
}

func TestDirectFailureReportsKeepOnlyKnownCodes(t *testing.T) {
	for code, want := range map[string]string{"rate_limit": "rate_limit", "private diagnostic": ""} {
		var a agents.Agent
		a.Start("one")
		a.Apply(program, agents.Event{Event: "StopFailure", Turn: "one", Resources: agents.ResourceReport{Failure: code}}, agentstest.At)
		if a.Outcome != agents.Errored || a.Resources.Failure != want {
			t.Fatalf("outcome=%v failure=%q", a.Outcome, a.Resources.Failure)
		}
	}
}

func TestResourceHooksKeepOnlyFailureCodesAndCompaction(t *testing.T) {
	event, ok := program.FromHook([]byte(`{"hook_event_name":"StopFailure","error":"rate_limit","error_details":"secret"}`))
	if !ok || event.Resources.Failure != "rate_limit" || event.Reply != "" {
		t.Fatal(event)
	}
	event, _ = program.FromHook([]byte(`{"hook_event_name":"StopFailure","error":"custom private text"}`))
	if event.Resources.Failure != "" {
		t.Fatal(event)
	}
	event, _ = program.FromHook([]byte(`{"hook_event_name":"PostCompact","compact_summary":"secret"}`))
	if !event.ObservationOnly() || !event.Resources.Compacted || event.Reply != "" {
		t.Fatal(event)
	}
}

func TestClaudeReportsOnlyTheMainSelection(t *testing.T) {
	var agent agents.Agent
	for _, step := range []struct {
		input string
		want  agents.Tuning
	}{
		{`{"hook_event_name":"SessionStart","source":"startup","model":"opus[1m]"}`, agents.Tuning{Model: "opus[1m]"}},
		{`{"hook_event_name":"PreToolUse","effort":{"level":"medium"}}`, agents.Tuning{Model: "opus[1m]", Effort: "medium"}},
		{`{"hook_event_name":"PreToolUse","agent_id":"child","model":"other","effort":{"level":"high"}}`, agents.Tuning{Model: "opus[1m]", Effort: "medium"}},
		{`{"hook_event_name":"PostModelSwitch","to_model":"sonnet"}`, agents.Tuning{Model: "sonnet"}},
		{`{"hook_event_name":"Stop","model":{},"effort":"unexpected"}`, agents.Tuning{Model: "sonnet"}},
	} {
		event, ok := program.FromHook([]byte(step.input))
		if !ok {
			t.Fatal(step.input)
		}
		agent.Apply(program, event, agentstest.At)
		if agent.Selection != step.want {
			t.Fatalf("%s: got %+v, want %+v", step.input, agent.Selection, step.want)
		}
	}
	if agent.State != agents.Settled {
		t.Fatal("optional metadata lost the stop")
	}
}

func TestAHookNamesTheTurnByPromptID(t *testing.T) {
	event, ok := program.FromHook([]byte(`{"hook_event_name":"Notification","session_id":"s","prompt_id":"p1","turn_id":"t9","notification_type":"permission_prompt","transcript_path":"/t"}`))
	if !ok || event.Turn != "p1" || event.Detail != "permission_prompt" || event.Session != "s" || event.Transcript != "/t" {
		t.Fatalf("event=%+v ok=%v", event, ok)
	}
	stop, _ := program.FromHook([]byte(`{"hook_event_name":"Stop","prompt_id":"p1","last_assistant_message":"PONG"}`))
	sub, _ := program.FromHook([]byte(`{"hook_event_name":"SubagentStop","agent_id":"x","last_assistant_message":"sub"}`))
	if stop.Reply != "PONG" || sub.Reply != "" {
		t.Fatalf("stop=%+v subagent stop=%+v", stop, sub)
	}
	for _, stdin := range []string{"", "not json", `{"session_id":"s"}`} {
		if _, ok := program.FromHook([]byte(stdin)); ok {
			t.Errorf("%q read as a report", stdin)
		}
	}
}

func TestAnAgentMuxsyStartsGetsItsMCPServerForThatRunOnly(t *testing.T) {
	args := program.MCPArgs([]string{"/nix/bin/muxsy", "agent", "mcp"}, map[string]string{"MUXSY_RUNTIME_DIR": "/run/m"})
	if len(args) != 2 || args[0] != "--mcp-config" || args[1] != `{"mcpServers":{"muxsy":{"args":["agent","mcp"],"command":"/nix/bin/muxsy","env":{"MUXSY_RUNTIME_DIR":"/run/m"}}}}` {
		t.Fatalf("args=%q", args)
	}
}

// Claude Code 2.1.308's screens, recorded with vim mode on: a turn has ended
// once a done line follows its prompt, whatever the footer shows, and only the
// hint says busy.
func TestTheScreenSaysATurnEndedByItsDoneLine(t *testing.T) {
	for name, want := range map[string]agents.Screen{
		"idle":        {},           // nothing typed yet: no turn to tell of
		"working":     {},           // a spinner, and the insert footer in place of the hint
		"streaming":   {},           // the answer arriving, with no spinner at all
		"busy-normal": {Busy: true}, // vim's normal mode, which shows the hint
		"approval":    {},           // a dialog where the composer was
		"replied":     {Ended: true},
		"denied":      {Ended: true},                                                   // a denied write ends the turn with no hook
		"interrupted": {Ended: true, Composer: "Write a 400-word essay about canals."}, // the prompt put back
	} {
		if got := (claude.Program{}).ReadScreen(agentstest.Captured(t, name).Screen); got != want {
			t.Errorf("%s: %+v, want %+v", name, got, want)
		}
	}
}

func TestADeniedApprovalSettlesTheAgentFromItsScreen(t *testing.T) {
	program, at := claude.Program{}, time.Now()
	agent := &agents.Agent{State: agents.AwaitingApproval}
	denied := program.ReadScreen(agentstest.Captured(t, "denied").Screen)
	if program.ApplyScreen(agent, denied, at) || agent.State != agents.AwaitingApproval {
		t.Fatalf("one idle screen settled it: %+v", agent)
	}
	if !program.ApplyScreen(agent, denied, at) || agent.State != agents.Settled || agent.Outcome != agents.Aborted {
		t.Fatalf("after two idle screens: %+v", agent)
	}
}

// A turn interrupted before any output reports nothing and leaves no done
// line of its own: Claude puts its prompt back in the composer, whatever
// the conversation above still shows.
func TestATurnInterruptedBeforeAnyOutputSettlesByItsPromptPutBack(t *testing.T) {
	rule := strings.Repeat("─", 60)
	header := " ▐▛███▛█   Claude Code\n\n"
	const prompt = "write the essay about the canals of Venice, at some length"
	for name, test := range map[string]struct {
		screen  string
		settles bool
	}{
		"a first turn": {header + rule + "\n❯ " + prompt + "\n" + rule + "\n", true},
		// The previous turn's prompt has scrolled away; its done line has not.
		"after a long reply": {"the end of a long answer\n\n✻ Worked for 2m · done 12:03 PM\n\n" + rule + "\n❯ " + prompt + "\n" + rule + "\n", true},
		// A long prompt wraps: the composer's first row starts it.
		"a wrapped prompt": {header + rule + "\n❯ " + prompt[:45] + "\n  " + prompt[45:] + "\n" + rule + "\n", true},
		// A reply streaming past its prompt, with a draft typed meanwhile.
		"a draft during a long reply":    {"more of the answer\n\n" + rule + "\n❯ also check the bridges\n" + rule + "\n", false},
		"a draft that begins the prompt": {header + rule + "\n❯ write the essay\n" + rule + "\n", false},
		"an empty composer":              {header + "❯ " + prompt + "\n\n✳ Sprouting…\n" + rule + "\n❯ \n" + rule + "\n", false},
	} {
		t.Run(name, func(t *testing.T) {
			program, at := claude.Program{}, time.Now()
			agent := &agents.Agent{}
			submit, ok := program.FromHook([]byte(`{"hook_event_name":"UserPromptSubmit","prompt_id":"p1","prompt":"` + prompt + `\n\nwith a second paragraph"}`))
			if !ok {
				t.Fatal("the submit hook was not read")
			}
			program.Report(agent, submit)
			screen := program.ReadScreen(test.screen)
			for range 3 {
				program.ApplyScreen(agent, screen, at)
			}
			settled := agent.State == agents.Settled && agent.Outcome == agents.Aborted
			if settled != test.settles {
				t.Fatalf("settled=%v, want %v: %+v from %+v", settled, test.settles, agent, screen)
			}
			// A wait on the turn is answered once the screen ends it.
			if settled && !slices.Contains(agent.Ended, "p1") {
				t.Fatalf("turn p1 is not ended: %+v", agent)
			}
		})
	}
}

func TestClaudeResumesAConversationByItsSessionID(t *testing.T) {
	got, ok := program.Resume([]string{"claude", "--flag"}, agents.Conversation{ID: "7d1f"})
	if !ok || !slices.Equal(got, []string{"claude", "--flag", "--resume", "7d1f"}) {
		t.Fatalf("got=%v ok=%v", got, ok)
	}
	if _, ok := program.Resume([]string{"claude"}, agents.Conversation{Transcript: "/t.jsonl"}); ok {
		t.Fatal("resumed with no session id")
	}
}

// Claude Code finds a session only in the project of the directory it runs
// in, so a fork into another directory takes the session file there first.
func TestClaudeForksIntoAnotherDirectoryWithItsSessionFileCopiedThere(t *testing.T) {
	projects := t.TempDir()
	transcript := filepath.Join(projects, "-src-app", "7d1f.jsonl")
	if err := os.MkdirAll(filepath.Dir(transcript), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(transcript, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := program.Fork([]string{"claude"}, agents.Conversation{ID: "7d1f", Transcript: transcript}, "/src/app__worktrees/fix.it")
	if err != nil || !slices.Equal(got, []string{"claude", "--resume", "7d1f", "--fork-session"}) {
		t.Fatalf("got=%v err=%v", got, err)
	}
	project := filepath.Join(projects, "-src-app--worktrees-fix-it")
	if copied, err := os.ReadFile(filepath.Join(project, "7d1f.jsonl")); err != nil || string(copied) != "{}\n" {
		t.Fatalf("copied=%q err=%v", copied, err)
	}
	// A later fork into the same directory starts from the conversation as it
	// is now, not the copy an earlier fork left there.
	if err := os.WriteFile(transcript, []byte("{}\n{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := program.Fork([]string{"claude"}, agents.Conversation{ID: "7d1f", Transcript: transcript}, "/src/app__worktrees/fix.it"); err != nil {
		t.Fatal(err)
	}
	if copied, err := os.ReadFile(filepath.Join(project, "7d1f.jsonl")); err != nil || string(copied) != "{}\n{}\n" {
		t.Fatalf("the second copy=%q err=%v", copied, err)
	}
	if entries, _ := os.ReadDir(project); len(entries) != 1 {
		t.Fatalf("the project holds %v, want only the copy", entries)
	}
	if _, err := program.Fork([]string{"claude"}, agents.Conversation{ID: "7d1f", Transcript: transcript}, "/src/app"); err != nil {
		t.Fatalf("a fork in the source's own directory: %v", err)
	}
	if _, err := program.Fork([]string{"claude"}, agents.Conversation{ID: "7d1f", Transcript: "/dev/zero"}, "/src/app"); err == nil {
		t.Fatal("a device was copied as a session file")
	}
	if _, err := program.Fork([]string{"claude"}, agents.Conversation{Transcript: transcript}, "/src/app"); !errors.Is(err, agents.ErrNoConversation) {
		t.Fatalf("no session id: %v", err)
	}
}
