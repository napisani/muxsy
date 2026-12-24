package devin_test

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/agentstest"
	"github.com/napisani/muxsy/internal/agents/claude"
	"github.com/napisani/muxsy/internal/agents/devin"
	"github.com/napisani/muxsy/internal/agents/kinds"
)

var program = devin.Program{}

func TestDevinSequencesFromTheRecording(t *testing.T) {
	for name, test := range map[string]struct {
		events []string
		want   []string
	}{
		"approval allowed": {
			[]string{"SessionStart - - startup", "UserPromptSubmit p1", "PreToolUse p1 exec", "PermissionRequest p1 exec", "PostToolUse p1 exec", "Stop p1"},
			[]string{"settled", "working", "working", "awaiting_approval", "working", "settled/ok"},
		},
		"a question": {
			[]string{"UserPromptSubmit p1", "PreToolUse p1 ask_user_question", "PostToolUse p1 ask_user_question", "Stop p1"},
			[]string{"working", "awaiting_input", "working", "settled/ok"},
		},
		"a message guiding a running turn ends with it": {
			[]string{"UserPromptSubmit p1", "UserPromptSubmit p2", "Stop p2"},
			[]string{"working", "working", "settled/ok"},
		},
		"resumed": {
			[]string{"SessionStart - - resume", "SessionEnd p1"},
			[]string{"settled", "exited"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, states := agentstest.Replay(program, test.events...)
			agentstest.Expect(t, states, test.want...)
		})
	}
}

// recordedHooks are the hooks a real Devin ran, read as muxsy reads them.
func recordedHooks(t *testing.T) []agents.Event {
	t.Helper()
	file, err := os.Open(filepath.Join("testdata", "hooks.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	var events []agents.Event
	lines := bufio.NewScanner(file)
	lines.Buffer(nil, 1<<20)
	for lines.Scan() {
		event, ok := program.FromHook(lines.Bytes())
		if !ok {
			t.Fatalf("cannot read %s", lines.Text())
		}
		events = append(events, event)
	}
	return events
}

func TestTheRecordedSessionEndsEachTurnWithItsAnswer(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", "/data")
	agent := &agents.Agent{}
	var states []string
	for _, event := range recordedHooks(t) {
		agent.Apply(program, event, agentstest.At)
		states = append(states, string(agent.State))
		if event.Event == "Stop" && agent.Reply == "" {
			t.Errorf("a Stop carried no answer: %+v", event)
		}
		if want := "/data/devin/cli/transcripts/polydactyl-earl.json"; event.Transcript != want {
			t.Errorf("%s names the session file %q, want %q", event.Event, event.Transcript, want)
		}
	}
	agentstest.Expect(t, states, "settled", "working", "working", "awaiting_approval", "working", "settled",
		"working", "awaiting_input", "working", "settled", "exited")
	if agent.Starts != 2 || agent.TurnsEnded != 2 {
		t.Errorf("starts=%d ended=%d", agent.Starts, agent.TurnsEnded)
	}
}

func TestAHookNamesTheTurnByPromptIDAndASessionFileOnlyForASafeID(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("HOME", "/home/me")
	event, ok := program.FromHook([]byte(`{"hook_event_name":"UserPromptSubmit","session_id":"keen-salary","prompt_id":"p9","source":"user"}`))
	if !ok || event.Turn != "p9" || event.Session != "keen-salary" || event.Transcript != "/home/me/.local/share/devin/cli/transcripts/keen-salary.json" {
		t.Fatalf("event=%+v ok=%v", event, ok)
	}
	for _, session := range []string{"../x", "a/b", ".."} {
		if event, _ := program.FromHook([]byte(`{"hook_event_name":"Stop","session_id":"` + session + `"}`)); event.Transcript != "" {
			t.Errorf("session %q names %q", session, event.Transcript)
		}
	}
	if _, ok := program.FromHook([]byte(`{}`)); ok {
		t.Error("a hook with no event read as a report")
	}
}

func TestDevinsComposerOnRealScreens(t *testing.T) {
	for name, want := range map[string]agents.Composer{
		// The placeholder is drawn grey, which muxsy tells from a draft.
		"idle":        {Found: true},
		"replied":     {Found: true},
		"denied":      {Found: true},
		"interrupted": {Found: true},
		"working":     {Found: true},
		"draft":       {Found: true, Draft: true},
		"approval":    {Dialog: true},
		"question":    {Dialog: true},
		"trust":       {Dialog: true},
	} {
		if got := program.Composer(agentstest.Captured(t, name)); got != want {
			t.Errorf("%s: %+v, want %+v", name, got, want)
		}
	}
}

func TestDevinsScreenShowsItBusyAndEachCancelNotice(t *testing.T) {
	for name, want := range map[string]agents.Screen{
		"working":     {Busy: true},
		"replied":     {},
		"denied":      {Notices: 1},
		"interrupted": {Notices: 2},
	} {
		if got := program.ReadScreen(agentstest.Captured(t, name).Screen); got != want {
			t.Errorf("%s: %+v, want %+v", name, got, want)
		}
	}
}

func TestADeniedOrInterruptedTurnSettlesAbortedOnANewNoticeOnly(t *testing.T) {
	agent, _ := agentstest.Replay(program, "UserPromptSubmit p1", "PreToolUse p1 exec", "PermissionRequest p1 exec")
	if program.ApplyScreen(agent, agents.Screen{}, agentstest.At) {
		t.Fatal("a screen with no notice settled the agent")
	}
	if !program.ApplyScreen(agent, agents.Screen{Notices: 1}, agentstest.At) || agent.State != agents.Settled || agent.Outcome != agents.Aborted || agent.Source != agents.ScreenSource {
		t.Fatalf("after a notice: %+v", agent)
	}
	agent.Apply(program, agents.Event{Event: "UserPromptSubmit", Turn: "p2"}, agentstest.At)
	if program.ApplyScreen(agent, agents.Screen{Notices: 1}, agentstest.At) {
		t.Fatal("the old notice settled the next turn")
	}
	// Notices scrolling away lower the count a new one must pass.
	program.ApplyScreen(agent, agents.Screen{}, agentstest.At)
	if !program.ApplyScreen(agent, agents.Screen{Notices: 1}, agentstest.At) || agent.State != agents.Settled {
		t.Fatalf("a new notice after the old scrolled away: %+v", agent)
	}
}

func TestDevinsLastReplyIsWhatItSaidAfterTheLastPrompt(t *testing.T) {
	if reply, err := program.LastReply(filepath.Join("testdata", "transcript.json")); err != nil || reply != "You prefer **tea**." {
		t.Fatalf("reply=%q err=%v", reply, err)
	}
	path := filepath.Join(t.TempDir(), "asked.json")
	if err := os.WriteFile(path, []byte(`{"steps":[{"source":"agent","message":"old"},{"source":"user","message":"new"},{"source":"agent","message":""}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if reply, err := program.LastReply(path); err != nil || reply != "" {
		t.Fatalf("a turn with no answer yet: reply=%q err=%v", reply, err)
	}
	if _, err := program.LastReply(filepath.Join(t.TempDir(), "missing")); !errors.Is(err, agents.ErrNoTranscript) {
		t.Fatalf("a missing file: %v", err)
	}
}

// events are the hooks Report reads; the adapter must install exactly them.
var events = []string{"PermissionRequest", "PostToolUse", "PreToolUse", "SessionEnd", "SessionStart", "Stop", "UserPromptSubmit"}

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
		if len(groups) != 1 || len(groups[0].Hooks) != 1 || groups[0].Hooks[0].Command != "muxsy internal agent-event devin" {
			t.Fatalf("%s: %+v", event, groups)
		}
	}
	slices.Sort(installed)
	if !slices.Equal(installed, events) {
		t.Fatalf("installs %v, want %v", installed, events)
	}
}

func TestDevinResumesAConversationByItsSessionID(t *testing.T) {
	if args, ok := program.Resume([]string{"devin", "--model", "x"}, agents.Conversation{ID: "keen-salary"}); !ok || strings.Join(args, " ") != "devin --model x -r keen-salary" {
		t.Fatalf("args=%q ok=%v", args, ok)
	}
	if _, ok := program.Resume([]string{"devin"}, agents.Conversation{}); ok {
		t.Error("resumed a conversation with no id")
	}
}

// A hook Claude Code's settings hold, which Devin runs too with its own
// payload, is Devin's: it must not report a Claude agent in Devin's pane.
func TestAClaudeHookDevinRunsIsDevins(t *testing.T) {
	devinEnv := func(name string) string {
		if name == "DEVIN_PROJECT_DIR" {
			return "/repo"
		}
		return ""
	}
	if kind, ok := agents.Importer(kinds.All(), claude.Kind, devinEnv); !ok || kind != devin.Kind {
		t.Errorf("Devin running Claude Code's hook reads as %q's", kind)
	}
	if kind, ok := agents.Importer(kinds.All(), devin.Kind, devinEnv); ok {
		t.Errorf("Devin's own hook reads as %s's", kind)
	}
	if kind, ok := agents.Importer(kinds.All(), claude.Kind, func(string) string { return "" }); ok {
		t.Errorf("Claude Code's own hook reads as %s's", kind)
	}
}

func TestDevinListsEveryModelVariantAndTakesNoEffort(t *testing.T) {
	run := &agentstest.Runner{Out: `{"families":[
		{"family_uid":"swe-2-1","variants":[{"model_uid":"swe-2-1-low"},{"model_uid":"swe-2-1-high"}]},
		{"family_uid":"adaptive","variants":[{"model_uid":"adaptive"}]}]}`}
	models, err := program.Models(context.Background(), run, []string{"/bin/devin", "--sandbox"})
	if err != nil || run.Ran[0] != "/bin/devin --sandbox models list --format json" {
		t.Fatalf("ran=%v err=%v", run.Ran, err)
	}
	var ids []string
	for _, model := range models {
		ids = append(ids, model.ID)
		if model.Efforts == nil || len(model.Efforts) != 0 {
			t.Errorf("%s takes efforts %v", model.ID, model.Efforts)
		}
	}
	if strings.Join(ids, " ") != "swe-2-1-low swe-2-1-high adaptive" {
		t.Fatalf("models=%v", ids)
	}
	if args, err := agents.TuneArgs(devin.Kind, program, agents.Tuning{Model: "swe-2-1-low"}, models); err != nil || strings.Join(args, " ") != "--model swe-2-1-low" {
		t.Fatalf("args=%q err=%v", args, err)
	}
	if _, err := agents.TuneArgs(devin.Kind, program, agents.Tuning{Model: "opus", Effort: "high"}, models); !errors.Is(err, agents.ErrCannotTune) {
		t.Fatalf("an effort: %v", err)
	}
}
