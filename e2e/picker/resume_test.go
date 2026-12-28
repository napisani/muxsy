package picker_test

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/e2e/agents/fakes"
	agentsapi "github.com/napisani/muxsy/internal/agents"
)

// u on a session offers its stopped agents, and resuming one starts a new run
// of the same agent on its conversation, in that session.
func TestUResumesASessionsStoppedAgentOnItsConversation(t *testing.T) {
	for _, fake := range fakes.All() {
		kind := fake.Program().Name
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			if _, ok := fakes.Program(fake).(agentsapi.Resumer); !ok {
				t.Skip(kind + " cannot be resumed")
			}
			s, term := world(t)
			result := s.Muxsy("agent", "spawn", "--json", "--in", "beta", kind, "hello before stopping")
			var started api.Spawned
			if result.Code != 0 || json.Unmarshal([]byte(result.Stdout), &started) != nil {
				t.Fatalf("spawn: %+v", result)
			}
			if waited := s.Muxsy("agent", "wait", "--timeout", "20s", started.Send); waited.Code != 0 {
				t.Fatalf("first turn: %+v", waited)
			}
			var before api.Agent
			s.Eventually(10*time.Second, func() (bool, string) {
				before = agentInSession(t, s, "beta")
				return before.Identity != "", "beta's agent has no identity: " + before.ID
			})
			s.Tmux("kill-pane", "-t", before.Pane)
			s.Eventually(10*time.Second, func() (bool, string) {
				listed := s.Muxsy("agent", "stopped", "--json")
				var stopped []api.StoppedAgent
				_ = json.Unmarshal([]byte(listed.Stdout), &stopped)
				return slices.ContainsFunc(stopped, func(agent api.StoppedAgent) bool { return agent.ID == before.Identity }), "stopped: " + listed.Stdout + listed.Stderr
			})

			pick(term)
			term.Type("beta")
			term.Press("Escape")
			term.Type("u")
			term.Expect("resume " + kind + " " + before.Identity)
			program := fakes.Program(fake)
			tune := agentsapi.FeaturesOf(program).ConversationTuning
			effort := ""
			if tune {
				term.Press("Tab")
				term.Expect("› Model")
				term.Type("reviewer@v1")
				if agentsapi.Takes(program, nil, "reviewer@v1", "high") {
					effort = "high"
					term.Press("Tab")
					term.Expect("› Effort")
					term.Type(effort)
				}
			}
			term.Press("Enter")
			term.Expect("Agent resumed in beta")
			if tune {
				s.ExpectTuning(kind, "reviewer@v1", effort)
			}
			s.Eventually(20*time.Second, func() (bool, string) {
				after := agentInSession(t, s, "beta")
				return after.Identity == before.Identity && after.ID != before.ID, "beta's agent: " + after.ID + " " + after.Identity
			})
		})
	}
}
