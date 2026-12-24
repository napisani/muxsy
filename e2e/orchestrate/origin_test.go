package orchestrate_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/e2e/agents"
	"github.com/napisani/muxsy/e2e/sandbox"
)

// An agent that spawns another, from its shell, is the new agent's
// initiator and passes its labels on, under the new agent's own.
func TestAnAgentsChildNamesItAsInitiatorAndTakesItsLabels(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, s *sandbox.Sandbox, fake agents.Agent) {
		program := fake.Program().Name
		command := "muxsy agent spawn --name child --label role=worker " + program + " hello"
		var boss api.Spawned
		if err := json.Unmarshal([]byte(muxsy(t, s, "agent", "spawn", "--json", "--name", "boss",
			"--label", "job=explore-7", "--label", "role=lead", program, "hand it off [shell "+command+"]")), &boss); err != nil {
			t.Fatal(err)
		}
		if got := wait(t, s, boss.Send); got != "reached" {
			t.Fatalf("waiting on the boss: %q", got)
		}
		lead := agent(t, s, boss.Agent)
		if lead.Initiator == nil || lead.Initiator.Kind != api.InitiatorPerson || lead.Labels["role"] != "lead" {
			t.Fatalf("the boss=%+v initiator=%+v", lead, lead.Initiator)
		}
		var workers []api.Agent
		s.Eventually(10*time.Second, func() (bool, string) {
			_ = json.Unmarshal([]byte(muxsy(t, s, "agent", "list", "--json", "--label", "job=explore-7", "--label", "role=worker")), &workers)
			return len(workers) == 1, "the child is not listed with the boss's job label: " + muxsy(t, s, "agent", "list", "--json")
		})
		child := workers[0]
		if child.Initiator == nil || child.Initiator.Kind != api.InitiatorAgent ||
			(child.Initiator.ID != lead.Identity && child.Initiator.ID != lead.ID) {
			t.Fatalf("the child's initiator=%+v, want the boss %s (%s)", child.Initiator, lead.Identity, lead.ID)
		}
		var started []api.Agent
		_ = json.Unmarshal([]byte(muxsy(t, s, "agent", "list", "--json", "--initiator", child.Initiator.ID)), &started)
		if len(started) != 1 || started[0].ID != child.ID {
			t.Fatalf("agents the boss started: %+v", started)
		}
	})
}
