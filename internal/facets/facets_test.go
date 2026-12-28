package facets_test

import (
	"reflect"
	"testing"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/facets"
)

func TestALabelCannotTakeABuiltInFacetsKey(t *testing.T) {
	labels := map[string]string{"area": "ui"}
	for _, facet := range facets.Definitions([]string{"Active"}) {
		if !facets.Reserved(facet.Key) {
			t.Errorf("%s is defined but not reserved", facet.Key)
		}
		labels[facet.Key] = "taken"
	}
	got := facets.Session(api.Session{Host: "beta", Labels: labels})
	want := map[string][]string{"host": {"beta"}, "category": {""}, "area": {"ui"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("facets=%v, want %v", got, want)
	}
}

func TestAnAgentsStateFacetIsWhatItNeedsFromAPerson(t *testing.T) {
	for want, agent := range map[api.AttentionStatus]api.Agent{
		api.AttentionUnread:   {State: api.AgentSettled, Attention: &api.Attention{Status: api.AttentionUnread}},
		api.AttentionNeedsYou: {State: api.AgentAwaitingApproval},
		api.AttentionWorking:  {State: api.AgentWorking},
		api.AttentionIdle:     {State: api.AgentSettled},
	} {
		if got := facets.Agent(agent)[api.FacetState]; !reflect.DeepEqual(got, []string{string(want)}) {
			t.Errorf("%+v: state=%v, want %s", agent, got, want)
		}
	}
}
