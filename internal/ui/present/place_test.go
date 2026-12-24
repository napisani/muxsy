package present

import (
	"testing"

	"github.com/napisani/muxsy/api"
)

// Pane ids repeat across hosts, so an agent is placed by its host and pane
// together, and a daemon's own agents, with no Host, by its local sessions.
func TestAnAgentIsPlacedInItsOwnHostsSession(t *testing.T) {
	sessions := []api.Session{
		{Host: api.LocalHost, Name: "web", Windows: []api.Window{{Panes: []api.Pane{{ID: "%3"}}}}},
		{Host: "supermicro", Name: "homelab", Windows: []api.Window{{Panes: []api.Pane{{ID: "%3"}}}}},
	}
	placement := Place(sessions)
	for _, test := range []struct {
		agent api.Agent
		want  string
	}{
		{api.Agent{ID: "a1", Pane: "%3"}, "web"},
		{api.Agent{ID: "a2", Host: api.LocalHost, Pane: "%3"}, "web"},
		{api.Agent{ID: "a3", Host: "supermicro", Pane: "%3"}, "homelab"},
	} {
		shown := placement.SessionOf(test.agent)
		if shown == nil || shown.Name != test.want {
			t.Errorf("%s: placed in %v, want %s", test.agent.ID, shown, test.want)
		}
	}
	if shown := placement.SessionOf(api.Agent{Host: "laptop", Pane: "%3"}); shown != nil {
		t.Errorf("an agent on a host with no placed session was placed in %s", shown.Name)
	}
}

func TestAgentsInListsOnlyTheHostsAgentsInPaneOrder(t *testing.T) {
	windows := []api.Window{{Panes: []api.Pane{{ID: "%2"}, {ID: "%1"}}}}
	agents := []api.Agent{
		{ID: "a1", Pane: "%1"},
		{ID: "a2", Pane: "%2", State: api.AgentExited},
		{ID: "remote", Host: "supermicro", Pane: "%1"},
	}
	got := AgentsIn("", windows, agents)
	if len(got) != 2 || got[0].ID != "a2" || got[1].ID != "a1" {
		t.Fatalf("agents in = %+v", got)
	}
	if remote := AgentsIn("supermicro", windows, agents); len(remote) != 1 || remote[0].ID != "remote" {
		t.Fatalf("remote agents in = %+v", remote)
	}
}
