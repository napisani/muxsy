package api

import (
	"slices"
	"testing"
)

// A selector names an agent only when every field it sets matches: one of
// its ids, every label, and the initiator by id or, for a person, by kind.
func TestASelectorNamesAnAgentOnlyWhenEveryFieldItSetsMatches(t *testing.T) {
	ids := []string{"a3", "g2", "mac/a3", "mac/g2"}
	labels := map[string]string{"job": "explore-7", "role": "worker"}
	byAgent := &Initiator{Kind: InitiatorAgent, ID: "g1"}
	for _, test := range []struct {
		name      string
		selector  Selector
		initiator *Initiator
		want      bool
	}{
		{"its run", Selector{Agents: []string{"a3"}}, byAgent, true},
		{"its qualified identity", Selector{Agents: []string{"mac/g2"}}, byAgent, true},
		{"another agent", Selector{Agents: []string{"a4"}}, byAgent, false},
		{"one of its labels", Selector{Labels: map[string]string{"job": "explore-7"}}, byAgent, true},
		{"a label with another value", Selector{Labels: map[string]string{"job": "explore-8"}}, byAgent, false},
		{"a label it lacks", Selector{Labels: map[string]string{"team": "a"}}, byAgent, false},
		{"its initiator", Selector{Initiator: "g1"}, byAgent, true},
		{"another initiator", Selector{Initiator: "g9"}, byAgent, false},
		{"a person, by kind", Selector{Initiator: InitiatorPerson}, &Initiator{Kind: InitiatorPerson}, true},
		{"an agent is not a person", Selector{Initiator: InitiatorPerson}, byAgent, false},
		{"no initiator recorded", Selector{Initiator: "g1"}, nil, false},
		{"every field", Selector{Agents: []string{"g2"}, Labels: map[string]string{"role": "worker"}, Initiator: "g1"}, byAgent, true},
		{"one field off", Selector{Agents: []string{"g2"}, Labels: map[string]string{"role": "lead"}, Initiator: "g1"}, byAgent, false},
	} {
		if got := test.selector.Matches(ids, labels, test.initiator); got != test.want {
			t.Errorf("%s: matched=%t, want %t", test.name, got, test.want)
		}
	}
	if !(Selector{}).Empty() || (Selector{Initiator: "g1"}).Empty() {
		t.Fatal("Empty is wrong")
	}
}

// Another host's agents arrive named with that host; what already names a
// host keeps its name, and a selector sent to a host loses only its prefix.
func TestPeerNamesTranslateBothWays(t *testing.T) {
	for _, test := range []struct {
		in, want *Initiator
	}{
		{&Initiator{Kind: InitiatorAgent, ID: "g4"}, &Initiator{Kind: InitiatorAgent, ID: "supermicro/g4"}},
		{&Initiator{Kind: InitiatorAgent, ID: "mbp/g2"}, &Initiator{Kind: InitiatorAgent, ID: "mbp/g2"}},
		{&Initiator{Kind: InitiatorAutomation, ID: "supermicro/nightly"}, &Initiator{Kind: InitiatorAutomation, ID: "supermicro/nightly"}},
		{&Initiator{Kind: InitiatorPerson}, &Initiator{Kind: InitiatorPerson}},
		{nil, nil},
	} {
		got := test.in.RelayedFrom("supermicro")
		if (got == nil) != (test.want == nil) || got != nil && *got != *test.want {
			t.Errorf("%+v relayed as %+v, want %+v", test.in, got, test.want)
		}
	}
	got := Selector{Agents: []string{"supermicro/a1", "a2", "mbp/g3"}, Initiator: "supermicro/g4"}.To("supermicro")
	if !slices.Equal(got.Agents, []string{"a1", "a2", "mbp/g3"}) || got.Initiator != "g4" {
		t.Fatalf("selector to supermicro: %+v", got)
	}
}
