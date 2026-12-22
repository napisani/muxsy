package orchestrate_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/e2e/agents"
	"github.com/napisani/muxsy/e2e/sandbox"
)

// An agent may not resume another agent's stopped conversation, even through
// the command line its shell runs: bringing work back is a person's decision.
func TestAnAgentMayNotResumeAnotherAgent(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, s *sandbox.Sandbox, fake agents.Agent) {
		worker, done := spawn(t, s, fake, "do the work")
		if got := wait(t, s, done); got != "reached" {
			t.Fatalf("waiting on the worker: %q", got)
		}
		var identity string
		s.Eventually(10*time.Second, func() (bool, string) {
			identity = agent(t, s, worker).Identity
			return identity != "", "the worker has no identity yet"
		})
		s.Tmux("kill-session", "-t", "=w-"+fake.Program().Name)
		s.Eventually(10*time.Second, func() (bool, string) {
			var stopped []api.StoppedAgent
			_ = json.Unmarshal([]byte(muxsy(t, s, "agent", "stopped", "--json")), &stopped)
			return slices.ContainsFunc(stopped, func(agent api.StoppedAgent) bool { return agent.ID == identity }), "the worker is not stopped yet"
		})
		var started api.Spawned
		command := fmt.Sprintf("muxsy agent resume %s 2>&1", identity)
		if err := json.Unmarshal([]byte(muxsy(t, s, "agent", "spawn", "--json", "--name", "boss", fake.Program().Name, "bring it back [shell "+command+"]")), &started); err != nil {
			t.Fatal(err)
		}
		if got := wait(t, s, started.Send); got != "reached" {
			t.Fatalf("waiting on the orchestrator: %q", got)
		}
		if reply := muxsy(t, s, "agent", "read", "--last-reply", started.Agent); !strings.Contains(reply, "only a person resumes a stopped agent") {
			t.Fatalf("the orchestrator's reply %q", reply)
		}
		var stopped []api.StoppedAgent
		_ = json.Unmarshal([]byte(muxsy(t, s, "agent", "stopped", "--json")), &stopped)
		if !slices.ContainsFunc(stopped, func(agent api.StoppedAgent) bool { return agent.ID == identity }) {
			t.Fatalf("an agent's call resumed the worker: %+v", stopped)
		}
	})
}
