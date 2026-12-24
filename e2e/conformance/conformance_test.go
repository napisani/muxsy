// Package conformance_test runs the fakes' scenarios against the real agent
// programs, so the fakes cannot drift from them unnoticed. It costs
// inference, so it runs only when asked: MUXSY_E2E_REAL_AGENTS=1 for every
// agent, or a list such as claude,pi.
package conformance_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/e2e/agents"
	"github.com/napisani/muxsy/e2e/agents/fakes"
	"github.com/napisani/muxsy/e2e/sandbox"
	agentsapi "github.com/napisani/muxsy/internal/agents"
)

// real lists the agents to run for real, or skips the test.
func real(t *testing.T) []agents.Agent {
	t.Helper()
	asked := os.Getenv("MUXSY_E2E_REAL_AGENTS")
	switch asked {
	case "":
		t.Skip("the real agents cost inference; set MUXSY_E2E_REAL_AGENTS=1 or a list such as claude,pi")
	case "1":
		return fakes.All()
	}
	var listed []agents.Agent
	for _, name := range strings.Split(asked, ",") {
		agent, ok := fakes.Named(name)
		if !ok {
			t.Fatalf("MUXSY_E2E_REAL_AGENTS names %s; the agents are %v", name, fakes.Names())
		}
		listed = append(listed, agent)
	}
	return listed
}

// each runs test against each real agent asked for that needs, in a sandbox
// of its own.
func each(t *testing.T, needs func(agents.Agent) bool, test func(t *testing.T, s *sandbox.Sandbox, real agents.Agent)) {
	for _, agent := range real(t) {
		if !needs(agent) {
			continue
		}
		t.Run(agent.Program().Name, func(t *testing.T) {
			t.Parallel()
			// Cleanups run last first: the records go once the agents have
			// exited with the sandbox.
			var s *sandbox.Sandbox
			t.Cleanup(func() { forget(s) })
			s = sandbox.New(t, sandbox.RealAgents)
			s.WriteConfig(askingConfig())
			test(t, s, agent)
		})
	}
}

// askingConfig has the programs that ask approval ask it as they did when
// recorded, whatever the user's own settings allow.
func askingConfig() string {
	var config strings.Builder
	config.WriteString("agents = {\n")
	for _, agent := range fakes.All() {
		if approver, ok := agent.(agents.Approver); ok {
			quoted := make([]string, 0, len(approver.AskingCommand()))
			for _, word := range approver.AskingCommand() {
				quoted = append(quoted, strconv.Quote(word))
			}
			fmt.Fprintf(&config, "  %s = { command = { %s } },\n", agent.Program().Name, strings.Join(quoted, ", "))
		}
	}
	config.WriteString("}\n")
	return config.String()
}

func every(agents.Agent) bool { return true }

// restarts is a program muxsy can quit and start again on its conversation.
func restarts(agent agents.Agent) bool {
	_, resumes := fakes.Program(agent).(agentsapi.Resumer)
	_, quits := fakes.Program(agent).(agentsapi.Quitter)
	return resumes && quits
}

func asksApproval(agent agents.Agent) bool {
	_, ok := agent.(agents.Approver)
	return ok
}

// forget removes the session records the real programs keep in the user's
// home, by the sandbox directory they ran in.
func forget(s *sandbox.Sandbox) {
	home, err := os.UserHomeDir()
	if s == nil || err != nil {
		return
	}
	// macOS's /tmp is /private/tmp, the directory the agents saw.
	dir := s.Home
	if resolved, err := filepath.EvalSymlinks(filepath.Dir(s.Root)); err == nil {
		dir = filepath.Join(resolved, filepath.Base(s.Root), filepath.Base(s.Home))
	}
	for _, agent := range fakes.All() {
		if recorder, ok := agent.(agents.Recorder); ok {
			_ = os.RemoveAll(recorder.Records(home, dir))
		}
	}
}

// spawn starts the real program with prompt, answering the questions a new
// directory makes it ask first, and returns the agent's id and the
// prompt's send.
func spawn(t *testing.T, s *sandbox.Sandbox, real agents.Agent, prompt string) (string, string) {
	t.Helper()
	program := real.Program().Name
	result := s.Muxsy("agent", "spawn", "--json", "--name", "real-"+program, program, prompt)
	var started api.Spawned
	if result.Code != 0 || json.Unmarshal([]byte(result.Stdout), &started) != nil {
		t.Fatalf("spawn: %s%s", result.Stdout, result.Stderr)
	}
	if truster, ok := real.(agents.Truster); ok {
		trust(t, s, truster, "=real-"+program+":", started.Send)
	}
	return started.Agent, started.Send
}

// trust answers the questions a program asks as it starts, such as about a
// directory it has not seen, which hold a spawn's first prompt, until the
// prompt is submitted.
func trust(t *testing.T, s *sandbox.Sandbox, truster agents.Truster, target, send string) {
	t.Helper()
	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(500 * time.Millisecond) {
		status, err := s.Client().SendStatus(context.Background(), api.SendStatusParams{Send: send})
		if err != nil {
			t.Fatal(err)
		}
		if status.State != "queued" && status.State != "held" {
			return
		}
		keys, err := truster.Trust(s.Tmux("capture-pane", "-p", "-t", target))
		if err != nil {
			t.Fatal(err)
		}
		for _, key := range keys {
			s.Tmux("send-keys", "-t", target, key)
		}
	}
}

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

// wait waits on send, and on a failure prints the agent's screen, which
// shows what the real program made of it.
func wait(t *testing.T, s *sandbox.Sandbox, id, send string) string {
	t.Helper()
	result := s.Muxsy("agent", "wait", "--timeout", "3m", send)
	if strings.TrimSpace(result.Stdout) == "" {
		t.Logf("wait: %s\nthe agent's screen:\n%s", result.Stderr, s.Tmux("capture-pane", "-p", "-t", agent(t, s, id).Pane))
	}
	return strings.TrimSpace(result.Stdout)
}

func settles(t *testing.T, s *sandbox.Sandbox, id string, outcome api.AgentOutcome) {
	t.Helper()
	s.Eventually(time.Minute, func() (bool, string) {
		found := agent(t, s, id)
		return found.State == api.AgentSettled && found.Outcome == outcome, "agent " + id + " is " + string(found.State) + "/" + string(found.Outcome)
	})
}

func TestARealAgentAnswersAndSettles(t *testing.T) {
	each(t, every, func(t *testing.T, s *sandbox.Sandbox, program agents.Agent) {
		id, send := spawn(t, s, program, "Reply with exactly the word pong and nothing else.")
		if got := wait(t, s, id, send); got != "reached" {
			t.Fatalf("wait: %q", got)
		}
		settles(t, s, id, api.OutcomeOK)
		if reply := strings.TrimSpace(s.Muxsy("agent", "read", "--last-reply", id).Stdout); !strings.Contains(strings.ToLower(reply), "pong") {
			t.Fatalf("last reply %q", reply)
		}
	})
}

func TestARealAgentRestartsOnItsSavedConversation(t *testing.T) {
	each(t, restarts, func(t *testing.T, s *sandbox.Sandbox, program agents.Agent) {
		id, send := spawn(t, s, program, "Reply with exactly the word pong and nothing else.")
		if got := wait(t, s, id, send); got != "reached" {
			t.Fatalf("wait: %q", got)
		}
		settles(t, s, id, api.OutcomeOK)
		before := agent(t, s, id)
		ctx, cancel := context.WithTimeout(t.Context(), api.RestartTimeout+time.Second)
		defer cancel()
		restarted, err := s.Client().RestartAgent(ctx, api.RestartParams{Run: id})
		if err != nil {
			t.Fatalf("restart the real %s agent: %v", program.Program().Name, err)
		}
		after := agent(t, s, restarted.Run)
		if after.ID == "" || after.ID == before.ID || after.PID == before.PID || after.Pane != before.Pane || after.Session != before.Session {
			t.Fatalf("before=%+v after=%+v", before, after)
		}
	})
}

// Only the programs that ask approval are asked.
func TestARealAgentsDeniedApprovalSettlesItAsAborted(t *testing.T) {
	each(t, asksApproval, func(t *testing.T, s *sandbox.Sandbox, program agents.Agent) {
		id, send := spawn(t, s, program, "Create a file named probe.txt containing the word hello.")
		if got := wait(t, s, id, send); got != "needs_input" {
			t.Fatalf("wait: %q", got)
		}
		s.Tmux("send-keys", "-t", agent(t, s, id).Pane, "Escape")
		settles(t, s, id, api.OutcomeAborted)
	})
}
