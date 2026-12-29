package daemon

import (
	"reflect"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/delivery"
	"github.com/napisani/muxsy/internal/forge"
	"github.com/napisani/muxsy/internal/host"
	"github.com/napisani/muxsy/internal/metadata"
	"github.com/napisani/muxsy/internal/snapshot"
)

// The API names the daemon's own values; a renamed one would reach clients
// as a value they do not know.
func TestTheAPIsValuesAreTheDaemons(t *testing.T) {
	for daemonValue, apiValue := range map[string]string{
		string(agents.Working): string(api.AgentWorking), string(agents.AwaitingApproval): string(api.AgentAwaitingApproval),
		string(agents.AwaitingInput): string(api.AgentAwaitingInput), string(agents.Settled): string(api.AgentSettled),
		string(agents.Unknown): string(api.AgentUnknown), string(agents.Exited): string(api.AgentExited),
		string(agents.OK): string(api.OutcomeOK), string(agents.Aborted): string(api.OutcomeAborted), string(agents.Errored): string(api.OutcomeErrored),
		string(forge.ChecksPending): string(api.ChecksPending), string(forge.ChecksPassing): string(api.ChecksPassing),
		string(forge.ChecksFailing): string(api.ChecksFailing), string(forge.ReviewNeeded): string(api.VerdictNeeded),
		string(forge.Approved): string(api.VerdictApproved), string(forge.ChangesRequested): string(api.VerdictChangesRequested),
		string(forge.Draft): string(api.ReviewDraft), string(forge.Open): string(api.ReviewOpen),
		string(forge.Merged): string(api.ReviewMerged), string(forge.Closed): string(api.ReviewClosed),
		string(host.Local): api.LocalHost, string(metadata.ProjectKey): api.CacheProject, string(metadata.ReviewKey): api.CacheReview,
		string(delivery.Queued): api.SendQueued, string(delivery.Held): api.SendHeld, string(delivery.Submitting): api.SendSubmitting,
		string(delivery.Submitted): api.SendSubmitted, string(delivery.Indeterminate): api.SendIndeterminate, string(delivery.Dropped): api.SendDropped,
	} {
		if daemonValue != apiValue {
			t.Errorf("the daemon's %q is the API's %q", daemonValue, apiValue)
		}
	}
	for daemonValue, apiValue := range map[snapshot.Freshness]api.Freshness{snapshot.Live: api.Live, snapshot.Stored: api.Stored, snapshot.Stale: api.Stale} {
		if uint8(daemonValue) != uint8(apiValue) {
			t.Errorf("freshness %d is the API's %d", daemonValue, apiValue)
		}
	}
	for _, state := range []delivery.State{delivery.Queued, delivery.Held, delivery.Submitting, delivery.Submitted, delivery.Indeterminate, delivery.Dropped} {
		if wired := wireSend(delivery.Send{State: state}); wired.State != string(state) {
			t.Errorf("send state %q became %q", state, wired.State)
		}
	}
}

func TestMetadataCrossesTheAPIBothWays(t *testing.T) {
	want := api.Metadata{Project: "muxsy", Line: "fix", Review: api.LineReview{
		ID: "7", Label: "!7", Noun: "merge request", State: api.ReviewDraft, Title: "fix", URL: "u", Base: "main",
		Checks: api.ChecksFailing, Verdict: api.VerdictApproved, Failing: []string{"unit"}, Comments: 3,
		Stack: &api.ReviewStack{Position: 1, Total: 2, Root: "6", Below: api.ReviewLink{Label: "!6", URL: "v"}, Above: api.ReviewLink{Label: "!8"}},
	}, Work: api.Work{Base: "main", Uncommitted: 1, Ahead: 2, Behind: 3}}
	if back := wireMetadata(metadataOf(want)); !reflect.DeepEqual(back, want) {
		t.Fatalf("round trip=%+v", back)
	}
}

// Attention holds statuses and times only, so the list says nothing while
// nothing happens, and one thing when a snooze ends.
func TestTheListIsQuietUntilASnoozeEnds(t *testing.T) {
	at := time.Date(2026, 11, 29, 9, 0, 0, 0, time.UTC)
	agent := agents.Agent{ID: "a1", Kind: "claude", Pane: "%1", State: agents.Settled, Outcome: agents.OK, Since: at}
	agent.SnoozedAt, agent.SnoozedUntil = at.Add(time.Minute), at.Add(time.Hour)
	list := func(now time.Time) api.SessionList {
		return api.SessionList{Agents: new(Server).wireAgents([]agents.Agent{agent}, now)}
	}
	if events := api.Diff(list(at.Add(2*time.Minute)), list(at.Add(30*time.Minute))); len(events) != 0 {
		t.Fatalf("the clock running moved the list: %+v", events)
	}
	events := api.Diff(list(at.Add(30*time.Minute)), list(at.Add(time.Hour)))
	if len(events) != 1 || events[0].Type != api.EventListChanged || events[0].List.Agents[0].Attention.Status != api.AttentionUnread {
		t.Fatalf("the end of a snooze: %+v", events)
	}
}

// Statuses and marks cross the API by name, as the other values do; two of
// them share a word with an agent's state, so the pairs are a list.
func TestTheAPIsAttentionValuesAreTheDaemons(t *testing.T) {
	for _, pair := range [][2]string{
		{string(agents.StatusNeedsYou), string(api.AttentionNeedsYou)}, {string(agents.StatusUnread), string(api.AttentionUnread)},
		{string(agents.StatusWorking), string(api.AttentionWorking)}, {string(agents.StatusIdle), string(api.AttentionIdle)},
		{string(agents.StatusSnoozed), string(api.AttentionSnoozed)}, {string(agents.StatusSettled), string(api.AttentionSettled)},
		{string(agents.ReasonAsking), string(api.ReasonAsking)}, {string(agents.ReasonFailed), string(api.ReasonFailed)},
		{string(agents.ReasonFinished), string(api.ReasonFinished)}, {string(agents.ReasonExited), string(api.ReasonExited)},
		{string(agents.MarkSeen), string(api.MarkSeen)}, {string(agents.MarkSnooze), string(api.MarkSnooze)},
		{string(agents.MarkUnsnooze), string(api.MarkUnsnooze)}, {string(agents.MarkSettle), string(api.MarkSettle)},
		{string(agents.MarkUnsettle), string(api.MarkUnsettle)}, {string(agents.MarkPin), string(api.MarkPin)},
		{string(agents.MarkUnpin), string(api.MarkUnpin)},
	} {
		if pair[0] != pair[1] {
			t.Errorf("the daemon says %q and the API %q", pair[0], pair[1])
		}
	}
}
