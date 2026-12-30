package daemon

import (
	"testing"
	"time"

	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/automations"
)

func TestOnlyASuccessfulAutomationAgentLeftIdleIsDueToClose(t *testing.T) {
	now := time.Now()
	engine := automations.New("here", automations.Saved{}, nil, now)
	automation := func(name string, closeAfter time.Duration) automations.Automation {
		return automations.Automation{Name: name, Host: "here", Source: automations.Config, CloseAfter: closeAfter}
	}
	if _, err := engine.Configure([]automations.Automation{automation("review", 10*time.Minute), automation("kept", 0)}, now); err != nil {
		t.Fatal(err)
	}
	s := &Server{deps: Deps{Self: "here"}, automations: &automationRunner{engine: engine}}
	for name, c := range map[string]struct {
		change func(*agents.Agent)
		due    bool
	}{
		"finished and idle":       {func(*agents.Agent) {}, true},
		"idle for less":           {func(a *agents.Agent) { a.Since = now.Add(-9 * time.Minute) }, false},
		"errored":                 {func(a *agents.Agent) { a.Outcome = agents.Errored }, false},
		"aborted":                 {func(a *agents.Agent) { a.Outcome = agents.Aborted }, false},
		"ready without a turn":    {func(a *agents.Agent) { a.Outcome = "" }, false},
		"working again":           {func(a *agents.Agent) { a.State = agents.Working }, false},
		"asking":                  {func(a *agents.Agent) { a.State = agents.AwaitingInput }, false},
		"exited":                  {func(a *agents.Agent) { a.State = agents.Exited }, false},
		"pinned":                  {func(a *agents.Agent) { a.Pinned = true }, false},
		"resumed":                 {func(a *agents.Agent) { a.Plan = &agents.LaunchPlan{Resume: &agents.Conversation{ID: "s1"}} }, false},
		"without close_after":     {func(a *agents.Agent) { a.Initiator.ID = "here/kept" }, false},
		"a removed automation's":  {func(a *agents.Agent) { a.Initiator.ID = "here/gone" }, false},
		"another host's":          {func(a *agents.Agent) { a.Initiator.ID = "there/review" }, false},
		"a person's of that name": {func(a *agents.Agent) { a.Initiator.Kind = agents.ByPerson }, false},
	} {
		t.Run(name, func(t *testing.T) {
			agent := agents.Agent{
				State: agents.Settled, Outcome: agents.OK, Since: now.Add(-10 * time.Minute), Plan: &agents.LaunchPlan{},
				Initiator: agents.Initiator{Kind: agents.ByAutomation, ID: "here/review"},
			}
			c.change(&agent)
			if due := s.closeDue(agent, now); due != c.due {
				t.Fatalf("due=%v, want %v", due, c.due)
			}
		})
	}
}
