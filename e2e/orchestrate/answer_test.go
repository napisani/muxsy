package orchestrate_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/e2e/agents"
	"github.com/napisani/muxsy/e2e/sandbox"
)

// screenHash is the hash `muxsy agent read` gives of the agent's screen.
func screenHash(t *testing.T, s *sandbox.Sandbox, id string) string {
	t.Helper()
	var read api.ReadResult
	if err := json.Unmarshal([]byte(muxsy(t, s, "agent", "read", "--json", id)), &read); err != nil || read.ScreenHash == "" {
		t.Fatalf("read=%+v err=%v", read, err)
	}
	return read.ScreenHash
}

// input runs `muxsy agent input` on the screen hashed screen, which must
// succeed, and returns the screen it left and that screen's hash.
func input(t *testing.T, s *sandbox.Sandbox, id, screen string, keys ...string) (after, hash string) {
	t.Helper()
	result := s.Muxsy(append([]string{"agent", "input", "--screen", screen, id}, keys...)...)
	if result.Code != 0 {
		t.Fatalf("agent input %s: exit %d\n%s%s", strings.Join(keys, " "), result.Code, result.Stdout, result.Stderr)
	}
	for line := range strings.Lines(result.Stderr) {
		if found, ok := strings.CutPrefix(strings.TrimSpace(line), "screen "); ok {
			return result.Stdout, found
		}
	}
	t.Fatalf("agent input printed no hash:\n%s", result.Stderr)
	return "", ""
}

// A person answers an agent's question from the command line, key by key,
// each on the screen the one before it left; a key for a screen they never
// saw, or for an agent that waits on nothing, is refused and typed nowhere.
func TestAQuestionIsAnsweredFromTheCommandLine(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, s *sandbox.Sandbox, fake agents.Agent) {
		needsReports(t, fake, "it asks no question muxsy hears of, nor reports its answer")
		id, send := spawn(t, s, fake, "pick a file [question]")
		if got := wait(t, s, send); got != "needs_input" {
			t.Fatalf("waiting on a turn that asks: %q", got)
		}
		// An agent can report its question before the dialog is drawn.
		s.Eventually(10*time.Second, func() (bool, string) {
			screen := muxsy(t, s, "agent", "read", id)
			return strings.Contains(screen, "other.txt"), screen
		})
		seen := screenHash(t, s, id)
		moved, hash := input(t, s, id, seen, "Down")
		if !strings.Contains(moved, "2. other.txt") || hash == seen {
			t.Fatalf("after Down, hash %s:\n%s", hash, moved)
		}
		// Text is typed as it is, so a newline in it would press Enter.
		if multiline := s.Muxsy("agent", "input", "--screen", hash, "--text", "x\ny", id); multiline.Code != 1 || !strings.Contains(multiline.Stderr, "no newline") {
			t.Fatalf("text with a newline: exit %d\n%s", multiline.Code, multiline.Stderr)
		}
		stale := s.Muxsy("agent", "input", "--screen", seen, id, "Enter")
		if stale.Code != 1 || !strings.Contains(stale.Stderr, "screen changed") {
			t.Fatalf("an input on a screen gone: exit %d\n%s%s", stale.Code, stale.Stdout, stale.Stderr)
		}
		input(t, s, id, hash, "Enter")
		if got := wait(t, s, send); got != "reached" {
			t.Fatalf("after the answer: %q", got)
		}
		if reply := muxsy(t, s, "agent", "read", "--last-reply", id); reply != "ok: pick a file (chose other.txt)" {
			t.Fatalf("last reply %q", reply)
		}
		settles(t, s, id, api.OutcomeOK)
		late := s.Muxsy("agent", "input", "--screen", screenHash(t, s, id), id, "x")
		if late.Code != 1 || !strings.Contains(late.Stderr, "waits on nothing") {
			t.Fatalf("an input to an agent at rest: exit %d\n%s", late.Code, late.Stderr)
		}
	})
}

// A dialog the agent reports nothing of, as a plugin's, stops its screen
// mid-turn: muxsy calls the agent blocked, tells agent.asked hooks so, and
// a person answers it as any other.
func TestADialogNothingReportsBlocksTheAgentUntilAnswered(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, s *sandbox.Sandbox, fake agents.Agent) {
		heard := filepath.Join(s.Root, "asked")
		// A command muxsy runs for a hook is no person, and may not answer.
		s.WriteConfig(fmt.Sprintf(`on("agent.asked", function(ev)
  run_command("local", { "sh", "-c", "echo " .. ev.state .. " >> %[1]s; muxsy agent input --screen x " .. ev.agent .. " Enter >> %[1]s 2>&1" })
end)
`, heard))
		id, send := spawn(t, s, fake, "deploy it [dialog]")
		s.Eventually(40*time.Second, func() (bool, string) {
			state := agent(t, s, id).State
			return state == api.AgentBlocked, "the agent is " + string(state)
		})
		if got := wait(t, s, send); got != "needs_input" {
			t.Fatalf("waiting on a blocked agent: %q", got)
		}
		s.Eventually(10*time.Second, func() (bool, string) {
			told, _ := os.ReadFile(heard)
			return strings.HasPrefix(string(told), "blocked\n") && strings.Contains(string(told), "muxsy runs this command for a hook"), "agent.asked hooks heard " + string(told)
		})
		_, hash := input(t, s, id, screenHash(t, s, id), "Down")
		// The screen the input left keeps the agent blocked: it is the
		// person's doing, not the agent moving on.
		time.Sleep(6 * time.Second)
		if state := agent(t, s, id).State; state != api.AgentBlocked {
			t.Fatalf("after moving the cursor, the agent is %s", state)
		}
		input(t, s, id, hash, "Enter")
		// The agent is blocked until it reports or its screen moves on.
		s.Eventually(15*time.Second, func() (bool, string) {
			state := agent(t, s, id).State
			return state != api.AgentBlocked, "the agent is " + string(state)
		})
		if got := wait(t, s, send); got != "reached" {
			t.Fatalf("after the answer: %q", got)
		}
		if reply := muxsy(t, s, "agent", "read", "--last-reply", id); reply != "ok: deploy it (chose production)" {
			t.Fatalf("last reply %q", reply)
		}
	})
}

// An agent may not answer another agent's dialog, even through the command
// line its shell runs, so an orchestrator cannot approve what its workers'
// settings leave to a person.
func TestAnAgentMayNotAnswerAnotherAgent(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, s *sandbox.Sandbox, fake agents.Agent) {
		worker, asked := spawn(t, s, fake, "write the file [ask]")
		if got := wait(t, s, asked); got != "needs_input" {
			t.Fatalf("waiting on a turn that asks: %q", got)
		}
		command := fmt.Sprintf("h=$(muxsy agent read %[1]s 2>&1 >/dev/null | cut -d' ' -f2); muxsy agent input --screen $h %[1]s Enter", worker)
		var started api.Spawned
		if err := json.Unmarshal([]byte(muxsy(t, s, "agent", "spawn", "--json", "--name", "boss", fake.Program().Name, "approve it [shell "+command+"]")), &started); err != nil {
			t.Fatal(err)
		}
		if got := wait(t, s, started.Send); got != "reached" {
			t.Fatalf("waiting on the orchestrator: %q", got)
		}
		if reply := muxsy(t, s, "agent", "read", "--last-reply", started.Agent); !strings.Contains(reply, "only a person answers another agent's dialogs") {
			t.Fatalf("the orchestrator's reply %q", reply)
		}
		if state := agent(t, s, worker).State; !state.Asking() {
			t.Fatalf("the worker is %s", state)
		}
	})
}

// A dialog an agent shows before its first prompt, as on starting in a
// folder it has not seen, and reports nothing of, holds the spawn's first
// prompt until a person answers it; then the prompt goes in.
func TestAStartupDialogNothingReportsHoldsTheFirstPromptUntilAnswered(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, s *sandbox.Sandbox, fake agents.Agent) {
		fresh := filepath.Join(s.Home, "fresh")
		if err := os.MkdirAll(fresh, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(fresh, ".fake-trust"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		var started api.Spawned
		if err := json.Unmarshal([]byte(muxsy(t, s, "agent", "spawn", "--json", "--name", "fresh", "--dir", fresh, fake.Program().Name, "hello there")), &started); err != nil {
			t.Fatal(err)
		}
		s.Eventually(40*time.Second, func() (bool, string) {
			state := agent(t, s, started.Agent).State
			return state == api.AgentBlocked, "the agent is " + string(state)
		})
		if held := s.Muxsy("agent", "wait", "--timeout", "0", started.Send); !strings.Contains(held.Stdout, "held") {
			t.Fatalf("the first prompt before the answer: %q", held.Stdout)
		}
		input(t, s, started.Agent, screenHash(t, s, started.Agent), "Enter")
		if got := wait(t, s, started.Send); got != "reached" {
			t.Fatalf("after the answer: %q", got)
		}
		if reply := muxsy(t, s, "agent", "read", "--last-reply", started.Agent); reply != "ok: hello there" {
			t.Fatalf("last reply %q", reply)
		}
	})
}
