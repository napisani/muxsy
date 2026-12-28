package cli

import (
	"reflect"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
)

func TestFormatListRowsAlignsStatusesAndQualifiesRemoteNames(t *testing.T) {
	lines := formatListRows([]api.Session{
		{Host: api.LocalHost, Name: "one", Windows: []api.Window{{Panes: []api.Pane{{ID: "%1"}}}}},
		{Host: "supermicro", Name: "homelab", Windows: []api.Window{{Panes: []api.Pane{{ID: "%1"}}}}},
	}, []api.Agent{{Pane: "%1", State: api.AgentWorking}})
	want := []string{"🤖 one", "   supermicro/homelab"}
	if !reflect.DeepEqual(lines, want) {
		t.Fatalf("lines = %#v, want %#v", lines, want)
	}
}

// Another host's agent is listed under its own host's session, though its
// pane id is the same as one here.
func TestAgentRowsNameAnotherHostsAgentAndSessionWithItsHost(t *testing.T) {
	lines := formatAgentRows(api.SessionList{
		All: []api.Session{
			{Host: api.LocalHost, Name: "web", Windows: []api.Window{{Panes: []api.Pane{{ID: "%3"}}}}},
			{Host: "supermicro", Name: "homelab", Windows: []api.Window{{Panes: []api.Pane{{ID: "%3"}}}}},
		},
		Agents: []api.Agent{
			{
				ID: "a1", Identity: "g2", Kind: "pi", Model: "provider/id", Effort: "high", Pane: "%3", State: api.AgentWorking, Source: "hook",
				Initiator: &api.Initiator{Kind: api.InitiatorAgent, ID: "g1"}, Labels: map[string]string{"role": "worker", "job": "x"},
			},
			{
				ID: "a1", Host: "supermicro", Kind: "claude", Pane: "%3", State: api.AgentSettled, Outcome: api.OutcomeOK, Source: "hook",
				Initiator: &api.Initiator{Kind: api.InitiatorPerson},
			},
		},
	})
	want := []string{
		"a1\tpi\tweb\t%3\tworking\thook\tg2\tg1\tjob=x,role=worker\tprovider/id\thigh",
		"supermicro/a1\tclaude\tsupermicro/homelab\t%3\tsettled/ok\thook\t\tperson\t\t\t",
	}
	if !reflect.DeepEqual(lines, want) {
		t.Fatalf("lines = %#v, want %#v", lines, want)
	}
}

func TestAWaitThatTimedOutSaysWhereTheSendStands(t *testing.T) {
	for result, want := range map[api.WaitResult]string{
		{Result: api.WaitTimedOut, State: "held", Reason: "a draft is in the composer"}: "timed_out: held (a draft is in the composer)",
		{Result: api.WaitTimedOut, State: "working"}:                                    "timed_out: working",
		{Result: api.WaitReached, State: "settled"}:                                     "reached",
	} {
		if got := describeWait(result); got != want {
			t.Errorf("%+v: %q, want %q", result, got, want)
		}
	}
}

func TestAnAuditLineDropsTheEscapesInAnAgentsText(t *testing.T) {
	entry := api.AuditEntry{Time: time.Date(2026, 11, 19, 10, 0, 0, 0, time.Local), Agent: "a1", Kind: "claude", Action: api.MethodSend, Target: "a2",
		Detail: "m1: copy \x1b]52;c;ZXZpbA==\x07this\nnow"}
	if got, want := describeEntry(entry), "2026-11-19 10:00:00 a1 (claude) agent.send a2: m1: copy ]52;c;ZXZpbA==this now"; got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}
