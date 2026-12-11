package daemon

import (
	"context"
	"errors"
	"testing"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/agents"
)

func TestDiffContextRequiresALocalPerson(t *testing.T) {
	s := &Server{}
	for _, test := range []struct {
		name string
		ctx  context.Context
	}{
		{name: "no local provenance", ctx: t.Context()},
		{name: "network", ctx: context.WithValue(context.WithValue(t.Context(), peerKey{}, []int{1}), connectionKey{}, 1)},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := s.sessionDiffContext(test.ctx, api.SessionDiffParams{})
			var refused *api.Error
			if !errors.As(err, &refused) || refused.Code != api.CodeForbidden {
				t.Fatalf("diff context was not denied: %v", err)
			}
		})
	}
}

func TestDiffAgentNeverSubstitutesAnotherRun(t *testing.T) {
	pi := agents.Agent{ID: "a1", Pane: "%1", Kind: "pi", Session: "chosen", PID: 12, State: agents.Settled}
	other := agents.Agent{ID: "a2", Pane: "%2", Kind: "pi", Session: "other", PID: 13, State: agents.Settled}
	if got, ok := diffAgent([]agents.Agent{other, pi}, api.SessionDiffParams{Pane: "%1", Agent: "a1"}); !ok || got.Session != "chosen" {
		t.Fatalf("the chosen run was not returned: %+v, %v", got, ok)
	}
	for _, test := range []struct {
		name   string
		params api.SessionDiffParams
		runs   []agents.Agent
	}{
		{name: "run belongs to another pane", params: api.SessionDiffParams{Pane: "%1", Agent: "a2"}, runs: []agents.Agent{other, pi}},
		{name: "selected run disappeared", params: api.SessionDiffParams{Pane: "%2", Agent: "missing"}, runs: []agents.Agent{other}},
		{name: "recovered run hasn't reported yet", params: api.SessionDiffParams{Pane: "%1"}, runs: []agents.Agent{{ID: "a1", Pane: "%1", Session: "saved", PID: 12, Restored: true}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, ok := diffAgent(test.runs, test.params); ok {
				t.Fatal("unverified agent was associated with the diff")
			}
		})
	}
}
