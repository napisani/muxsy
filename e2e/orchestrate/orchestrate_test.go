package orchestrate_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/e2e/agents"
	"github.com/napisani/muxsy/e2e/agents/fakes"
	"github.com/napisani/muxsy/e2e/sandbox"
	agentsapi "github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/claude"
	"github.com/napisani/muxsy/internal/agents/codex"
	"github.com/napisani/muxsy/internal/agents/devin"
	"github.com/napisani/muxsy/internal/agents/kinds"
	"github.com/napisani/muxsy/internal/agents/pi"
)

// muxsy runs a muxsy command that must succeed and returns its output.
func muxsy(t *testing.T, s *sandbox.Sandbox, args ...string) string {
	t.Helper()
	result := s.Muxsy(args...)
	if result.Code != 0 {
		t.Fatalf("muxsy %s: exit %d\n%s%s", strings.Join(args, " "), result.Code, result.Stdout, result.Stderr)
	}
	return strings.TrimSpace(result.Stdout)
}

// spawn starts fake in a session of its own with prompt as
// its first message, and returns the agent's id and the prompt's send.
func spawn(t *testing.T, s *sandbox.Sandbox, fake agents.Agent, prompt string) (agent, send string) {
	program := fake.Program().Name
	t.Helper()
	var started api.Spawned
	if err := json.Unmarshal([]byte(muxsy(t, s, "agent", "spawn", "--json", "--name", "w-"+program, program, prompt)), &started); err != nil {
		t.Fatal(err)
	}
	if started.Agent == "" || started.Send == "" {
		t.Fatalf("spawned=%+v", started)
	}
	return started.Agent, started.Send
}

// wait waits for a send's turn and returns the answer.
func wait(t *testing.T, s *sandbox.Sandbox, send string) string {
	t.Helper()
	result := s.Muxsy("agent", "wait", "--timeout", "30s", send)
	return strings.TrimSpace(result.Stdout)
}

// agent is the daemon's view of the agent with id.
func agent(t *testing.T, s *sandbox.Sandbox, id string) api.Agent {
	t.Helper()
	list, err := s.Client().ListSessions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, found := range list.Agents {
		if found.ID == id {
			return found
		}
	}
	return api.Agent{}
}

// settles waits until the agent is settled with outcome.
func settles(t *testing.T, s *sandbox.Sandbox, id string, outcome api.AgentOutcome) {
	t.Helper()
	s.Eventually(20*time.Second, func() (bool, string) {
		found := agent(t, s, id)
		return found.State == api.AgentSettled && found.Outcome == outcome, "agent " + id + " is " + string(found.State) + "/" + string(found.Outcome)
	})
}

// needsReports skips t for a program that reports nothing, which muxsy
// follows from its screen alone: lacking, as why says.
func needsReports(t *testing.T, fake agents.Agent, why string) {
	t.Helper()
	if _, silent := fakes.Program(fake).(agentsapi.ScreenOnly); silent {
		t.Skip(fake.Program().Name + " reports nothing, so " + why)
	}
}

// each runs test once per agent program muxsy knows, each in a sandbox of
// its own.
func each(t *testing.T, test func(t *testing.T, s *sandbox.Sandbox, fake agents.Agent)) {
	for _, fake := range fakes.All() {
		t.Run(fake.Program().Name, func(t *testing.T) {
			t.Parallel()
			test(t, sandbox.New(t), fake)
		})
	}
}

func checkResources(t *testing.T, s *sandbox.Sandbox, run api.Agent, want agents.ResourceSamples) {
	t.Helper()
	f := run.Features
	if f == nil || f.Context != (want.Context != nil) || f.Usage != (want.Usage != nil) ||
		f.Duration != (want.DurationMS != nil) || f.Failure != (want.Failure != "") {
		t.Fatalf("advertised resource capabilities: %+v, want samples %+v", f, want)
	}
	if c := want.Context; c != nil {
		if got := run.Resources.Context; got == nil || got.Used != c.Used || got.Window != c.Window {
			t.Fatalf("context: %+v, want %+v", got, c)
		}
	}
	if want.DurationMS != nil || want.Usage != nil {
		q := run.Resources.Request
		if q == nil || (want.DurationMS != nil && (q.DurationMS == nil || *q.DurationMS != *want.DurationMS)) ||
			(want.Usage != nil && (q.Usage == nil || *q.Usage != *want.Usage)) {
			t.Fatalf("request: %+v, want samples %+v", q, want)
		}
	}
	if u := want.Usage; u != nil {
		if list := muxsy(t, s, "agent", "list"); !strings.Contains(list, fmt.Sprintf("%d in/%d out", u.Input, u.Output)) {
			t.Fatalf("list: %s", list)
		}
	}
}

func TestAnAgentIsSpawnedTakesMessagesAndAnswers(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, s *sandbox.Sandbox, fake agents.Agent) {
		id, first := spawn(t, s, fake, "hello there")
		if got := wait(t, s, first); got != "reached" {
			t.Fatalf("waiting on the first prompt: %q", got)
		}
		if reply := muxsy(t, s, "agent", "read", "--last-reply", id); reply != "ok: hello there" {
			t.Fatalf("last reply %q", reply)
		}
		settles(t, s, id, api.OutcomeOK)
		checkResources(t, s, agent(t, s, id), fake.Resources())
		second := strings.Fields(muxsy(t, s, "agent", "send", id, "and again [slow 1s]"))[0]
		if got := wait(t, s, second); got != "reached" {
			t.Fatalf("waiting on the second message: %q", got)
		}
		if reply := muxsy(t, s, "agent", "read", "--last-reply", id); reply != "ok: and again" {
			t.Fatalf("last reply %q", reply)
		}
	})
}

func TestLongStdinMessageArrivesInOneTurn(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, s *sandbox.Sandbox, fake agents.Agent) {
		id, first := spawn(t, s, fake, "ready")
		if got := wait(t, s, first); got != "reached" {
			t.Fatalf("initial turn: %q", got)
		}
		// The fake echoes the first line and the directive at the very end.
		// Both must be in one reply, even beyond the size of an argv string.
		message := "start\n" + strings.Repeat("Review this change → then report.\n", 5000) + "[shell printf end]"
		cmd := s.Command("muxsy", "agent", "send", id, "-")
		cmd.Stdin = strings.NewReader(message)
		output, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		send, _, _ := strings.Cut(string(output), " ")
		if got := wait(t, s, send); got != "reached" {
			t.Fatalf("long message: %q", got)
		}
		if got := muxsy(t, s, "agent", "read", "--last-reply", id); got != "ok: start (shell: end)" {
			t.Fatalf("expected both ends in one turn, got %.100q", got)
		}
	})
}

func TestAWaitOnAFinishedSendDoesNotSeeTheNextTurnsQuestion(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, s *sandbox.Sandbox, fake agents.Agent) {
		id, first := spawn(t, s, fake, "finish this")
		settles(t, s, id, api.OutcomeOK)
		second := strings.Fields(muxsy(t, s, "agent", "send", id, "write the file [ask]"))[0]
		if got := wait(t, s, second); got != "needs_input" {
			t.Fatalf("wait on second send = %q, want needs_input", got)
		}
		if got := wait(t, s, first); got != "reached" {
			t.Fatalf("wait on first send = %q, want reached", got)
		}
	})
}

func TestAnApprovalTheAgentAsksForIsNeedsInputUntilAnswered(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, s *sandbox.Sandbox, fake agents.Agent) {
		id, send := spawn(t, s, fake, "write the file [ask]")
		s.Eventually(45*time.Second, func() (bool, string) {
			state := agent(t, s, id).State
			return state.Asking(), "the agent is " + string(state)
		})
		if got := wait(t, s, send); got != "needs_input" {
			t.Fatalf("waiting on a turn that asks: %q", got)
		}
		s.Tmux("send-keys", "-t", agent(t, s, id).Pane, "Enter")
		s.Eventually(15*time.Second, func() (bool, string) {
			state := agent(t, s, id).State
			return !state.Asking(), "the agent is " + string(state)
		})
		if got := wait(t, s, send); got != "reached" {
			t.Fatalf("after the approval: %q", got)
		}
		if reply := muxsy(t, s, "agent", "read", "--last-reply", id); reply != "ok: write the file" {
			t.Fatalf("last reply %q", reply)
		}
	})
}

// A denied approval ends the turn: Claude reports nothing, so muxsy reads
// it from the screen; Codex reports an interrupt, and Pi's extension a turn
// settled as aborted.
func TestADeniedApprovalSettlesTheAgentAsAborted(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, s *sandbox.Sandbox, fake agents.Agent) {
		id, send := spawn(t, s, fake, "write the file [ask]")
		if got := wait(t, s, send); got != "needs_input" {
			t.Fatalf("waiting on a turn that asks: %q", got)
		}
		s.Tmux("send-keys", "-t", agent(t, s, id).Pane, "Escape")
		settles(t, s, id, api.OutcomeAborted)
	})
}

func TestAnInterruptedTurnSettlesTheAgentAsAborted(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, s *sandbox.Sandbox, fake agents.Agent) {
		id, send := spawn(t, s, fake, "take your time [slow 30s]")
		s.Eventually(10*time.Second, func() (bool, string) {
			state := agent(t, s, id).State
			return state == api.AgentWorking, "the agent is " + string(state)
		})
		s.Tmux("send-keys", "-t", agent(t, s, id).Pane, "Escape")
		settles(t, s, id, api.OutcomeAborted)
		if got := wait(t, s, send); got != "reached" {
			t.Fatalf("waiting on the interrupted turn: %q", got)
		}
	})
}

func TestAFailedTurnSettlesTheAgentAsErrored(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, s *sandbox.Sandbox, fake agents.Agent) {
		if !fake.ReportsFailure() {
			t.Skip("the program reports a failed turn as one that ended; muxsy cannot tell them apart")
		}
		id, send := spawn(t, s, fake, "break [fail]")
		wait(t, s, send)
		settles(t, s, id, api.OutcomeErrored)
		if got, want := agent(t, s, id).Resources.Failure, fake.Resources().Failure; got != want {
			t.Fatalf("failure code %q, want %q", got, want)
		}
	})
}

// spawn hands an agent muxsy's MCP server for this run only, when the
// program takes one from its arguments: muxsy's own, for this daemon.
func TestASpawnedAgentIsGivenMuxsysMCPServer(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, s *sandbox.Sandbox, fake agents.Agent) {
		spawn(t, s, fake, "hello")
		var args []string
		s.Eventually(10*time.Second, func() (bool, string) {
			logs, _ := filepath.Glob(filepath.Join(s.Agents(), fake.Program().Name+".*.json"))
			if len(logs) != 1 {
				return false, "no argument log"
			}
			data, _ := os.ReadFile(logs[0])
			return json.Unmarshal(data, &args) == nil, string(data)
		})
		server, given := fake.MCPServer(args)
		_, takes := kinds.All()[agentsapi.Kind(fake.Program().Name)].(agentsapi.MCPServer)
		if given != takes {
			t.Fatalf("given an MCP server: %v, though the program takes one: %v; args=%q", given, takes, args)
		}
		if given && (len(server.Command) < 2 || !slices.Equal(server.Command[len(server.Command)-2:], []string{"agent", "mcp"}) || server.Env["MUXSY_RUNTIME_DIR"] != s.Runtime) {
			t.Fatalf("the MCP server is %+v, not muxsy's for %s", server, s.Runtime)
		}
	})
}

// --model and --effort start the agent with its own flags for them, and it
// still answers.
func TestASpawnedAgentStartsOnTheModelAndEffortAsked(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, s *sandbox.Sandbox, fake agents.Agent) {
		program := fake.Program().Name
		parser := kinds.All()[agentsapi.Kind(program)]
		if _, tunes := parser.(agentsapi.Tuner); !tunes {
			t.Skip(program + " starts on its own model")
		}
		tuning, flags := agentsapi.Tuning{Model: "e2e-model"}, []string{"--model", "e2e-model"}
		// A program whose models each name their own effort takes none.
		if agentsapi.Takes(parser, nil, tuning.Model, "high") {
			tuning.Effort, flags = "high", append(flags, "--effort", "high")
		}
		var started api.Spawned
		if err := json.Unmarshal([]byte(muxsy(t, s, append(append([]string{"agent", "spawn", "--json"}, flags...), program, "hello")...)), &started); err != nil {
			t.Fatal(err)
		}
		if got := wait(t, s, started.Send); got != "reached" {
			t.Fatalf("waiting on the prompt: %q", got)
		}
		s.ExpectTuning(program, tuning.Model, string(tuning.Effort))
		// The fakes report their own selection, never the requested e2e-model.
		var runs []api.Agent
		if err := json.Unmarshal([]byte(muxsy(t, s, "agent", "list", "--json")), &runs); err != nil {
			t.Fatal(err)
		}
		if len(runs) != 1 || runs[0].Model == tuning.Model {
			t.Fatalf("agent list inferred a model from launch flags: %+v", runs)
		}
	})
	if result := sandbox.New(t).Muxsy("agent", "spawn", "--effort", "turbo", "claude", "hi"); result.Code == 0 {
		t.Fatalf("claude started at an effort it does not take: %s", result.Stdout)
	}
}

// After a restart the daemon no longer holds an agent's reply in memory,
// so it reads it from the agent's session file.
func TestTheLastReplyOutlivesTheDaemon(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, s *sandbox.Sandbox, fake agents.Agent) {
		needsReports(t, fake, "it names no session file to read a reply from")
		id, send := spawn(t, s, fake, "remember me")
		if got := wait(t, s, send); got != "reached" {
			t.Fatalf("wait: %q", got)
		}
		s.StopDaemon()
		if reply := muxsy(t, s, "agent", "read", "--last-reply", id); reply != "ok: remember me" {
			t.Fatalf("last reply after a restart %q", reply)
		}
	})
}

// Each agent that lists its models does so through its program, which the
// daemon keeps; a kind that lists with no expected listing here fails, so a
// new agent's fake must answer its listing too.
func TestEachAgentListsItsModels(t *testing.T) {
	t.Parallel()
	s := sandbox.New(t)
	want := map[agentsapi.Kind]string{
		codex.Kind:  "gpt-e2e\tlow,high,ultra",
		pi.Kind:     "anthropic/claude-e2e\toff,minimal,low,medium,high,xhigh,max\nopenrouter/vendor/small\toff,minimal,low,medium,high,xhigh,max",
		claude.Kind: strings.Join(claude.Aliases, "\tlow,medium,high,xhigh,max\n") + "\tlow,medium,high,xhigh,max",
		devin.Kind:  "swe-e2e-low\nswe-e2e-high",
	}
	for kind, program := range kinds.All() {
		if _, lists := program.(agentsapi.ModelLister); !lists {
			continue
		}
		expected, ok := want[kind]
		if !ok {
			t.Errorf("%s lists its models, but this test expects nothing of its fake", kind)
			continue
		}
		if got := muxsy(t, s, "agent", "models", string(kind)); got != expected {
			t.Errorf("%s's models:\n%q\nwant\n%q", kind, got, expected)
		}
	}
	// A listed model's efforts judge a spawn's, once the daemon keeps them.
	if result := s.Muxsy("agent", "spawn", "--model", "gpt-e2e", "--effort", "max", "codex", "hi"); result.Code == 0 {
		t.Fatalf("codex started gpt-e2e at an effort it does not list: %s", result.Stdout)
	}
}
