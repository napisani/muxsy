package orchestrate_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/e2e/agents"
	"github.com/napisani/muxsy/e2e/agents/fakes"
	"github.com/napisani/muxsy/e2e/sandbox"
	agentsapi "github.com/napisani/muxsy/internal/agents"
)

// stopped is whether identity is among the host's stopped agents.
func stopped(t *testing.T, s *sandbox.Sandbox, identity string) bool {
	t.Helper()
	var agents []api.StoppedAgent
	_ = json.Unmarshal([]byte(muxsy(t, s, "agent", "stopped", "--json")), &agents)
	return slices.ContainsFunc(agents, func(agent api.StoppedAgent) bool { return agent.ID == identity })
}

// resumes skips t for a program muxsy cannot resume.
func resumes(t *testing.T, fake agents.Agent) {
	t.Helper()
	if _, ok := fakes.Program(fake).(agentsapi.Resumer); !ok {
		t.Skip(fake.Program().Name + " cannot be resumed")
	}
}

// stopWorker runs fake's worker to the end of its first turn, closes its
// session, and returns its identity once it is stopped.
func stopWorker(t *testing.T, s *sandbox.Sandbox, fake agents.Agent) string {
	t.Helper()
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
		return stopped(t, s, identity), "the worker is not stopped yet"
	})
	return identity
}

// An agent may resume another agent's stopped conversation through the
// command line its shell runs (ADR 0037).
func TestAnAgentMayResumeAnotherAgent(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, s *sandbox.Sandbox, fake agents.Agent) {
		resumes(t, fake)
		identity := stopWorker(t, s, fake)
		var started api.Spawned
		command := fmt.Sprintf("muxsy agent resume %s 2>&1", identity)
		if err := json.Unmarshal([]byte(muxsy(t, s, "agent", "spawn", "--json", "--name", "boss", fake.Program().Name, "bring it back [shell "+command+"]")), &started); err != nil {
			t.Fatal(err)
		}
		if got := wait(t, s, started.Send); got != "reached" {
			t.Fatalf("waiting on the orchestrator: %q", got)
		}
		s.Eventually(10*time.Second, func() (bool, string) {
			return !stopped(t, s, identity), "the worker is still stopped after the orchestrator resumed it"
		})
	})
}

// A send to a stopped identity is refused unless it wakes the agent, which
// resumes it with the message as its first prompt.
func TestASendWakesAStoppedAgentOnlyWhenAsked(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, s *sandbox.Sandbox, fake agents.Agent) {
		resumes(t, fake)
		identity := stopWorker(t, s, fake)
		if result := s.Muxsy("agent", "send", identity, "carry on"); result.Code == 0 {
			t.Fatalf("a send without --wake reached a stopped agent: %s", result.Stdout)
		}
		if !stopped(t, s, identity) {
			t.Fatal("a send without --wake resumed the agent")
		}
		var sent api.Send
		if err := json.Unmarshal([]byte(muxsy(t, s, "agent", "send", "--json", "--wake", identity, "carry on")), &sent); err != nil {
			t.Fatal(err)
		}
		if got := wait(t, s, sent.ID); got != "reached" {
			t.Fatalf("waiting on the woken agent: %q", got)
		}
		if resumed := agent(t, s, sent.Agent); resumed.Identity != identity {
			t.Fatalf("the message went to %+v, not a run of %s", resumed, identity)
		}
	})
}
