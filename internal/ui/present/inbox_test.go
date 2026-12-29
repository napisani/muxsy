package present

import (
	"slices"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/facets/facetstest"
)

var base = time.Date(2026, 11, 29, 9, 0, 0, 0, time.UTC)

func agent(id string, status api.AttentionStatus, minutes int, pinned bool) api.Agent {
	return api.Agent{
		ID: id, Pane: "%" + id, State: api.AgentSettled,
		Attention: &api.Attention{Status: status, ReturnedAt: base.Add(time.Duration(minutes) * time.Minute), Pinned: pinned},
	}
}

func ids(rows []InboxRow) []string {
	listed := make([]string, len(rows))
	for index, row := range rows {
		listed[index] = row.Agent.ID
	}
	return listed
}

func TestTheInboxReadsPinnedFirstThenNeedsYouThenNewest(t *testing.T) {
	list := api.SessionList{Agents: []api.Agent{
		agent("settled", api.AttentionSettled, 9, false),
		agent("idle", api.AttentionIdle, 9, false),
		agent("old", api.AttentionUnread, 1, false),
		agent("pinned-old", api.AttentionUnread, 0, true),
		agent("new", api.AttentionUnread, 5, false),
		agent("asks", api.AttentionNeedsYou, 2, false),
		agent("busy", api.AttentionWorking, 3, false),
		agent("later", api.AttentionSnoozed, 4, false),
	}}
	want := []string{"pinned-old", "asks", "new", "old", "busy", "idle", "later", "settled"}
	if got := ids(Inbox(facetstest.List(list))); !slices.Equal(got, want) {
		t.Fatalf("order %v, want %v", got, want)
	}
	rows := Inbox(facetstest.List(list))
	if rows[0].SectionTitle != "Pinned" || rows[1].SectionTitle != "Needs you" || rows[len(rows)-1].SectionTitle != "Settled" {
		t.Fatalf("sections: %+v", rows)
	}
}

// A pinned agent keeps its place as it works, asks and is settled, so a person
// always finds it there.
func TestAPinnedAgentStaysPutWhateverItDoes(t *testing.T) {
	place := func(status api.AttentionStatus, returned int) []string {
		list := api.SessionList{Agents: []api.Agent{
			agent("a1", api.AttentionIdle, 5, true), agent("a2", status, returned, true), agent("a3", api.AttentionNeedsYou, 9, false),
		}}
		for _, row := range Inbox(facetstest.List(list)) {
			if row.Agent.ID == "a2" && row.Folded() {
				t.Errorf("%s: folded away", status)
			}
		}
		return ids(Inbox(facetstest.List(list)))
	}
	for _, status := range []api.AttentionStatus{api.AttentionNeedsYou, api.AttentionUnread, api.AttentionWorking, api.AttentionIdle, api.AttentionSnoozed, api.AttentionSettled} {
		if got := place(status, 9); !slices.Equal(got, []string{"a1", "a2", "a3"}) {
			t.Errorf("%s: %v", status, got)
		}
	}
}

func TestTiesInTheInboxKeepOneOrder(t *testing.T) {
	list := api.SessionList{Agents: []api.Agent{
		agent("a2", api.AttentionUnread, 1, false), agent("a10", api.AttentionUnread, 1, false), agent("a1", api.AttentionUnread, 1, false),
	}}
	first := ids(Inbox(facetstest.List(list)))
	slices.Reverse(list.Agents)
	if second := ids(Inbox(facetstest.List(list))); !slices.Equal(first, second) {
		t.Fatalf("the order depends on the list's: %v then %v", first, second)
	}
}

func TestAnInboxRowJoinsItsAgentToTheVisibleSessionThatShowsItsPane(t *testing.T) {
	web := api.Session{Host: api.LocalHost, ID: "$1", Name: "web", Windows: []api.Window{{Panes: []api.Pane{{ID: "%a1"}}}}}
	db := api.Session{Host: "beta", ID: "$1", Name: "db", Windows: []api.Window{{Panes: []api.Pane{{ID: "%a2"}}}}}
	popup := api.Session{Host: api.LocalHost, ID: "$9", Name: "_popup", Hidden: true, Windows: []api.Window{{Panes: []api.Pane{{ID: "%a3"}}}}}
	remote := agent("a2", api.AttentionIdle, 0, false)
	remote.Host = "beta"
	list := api.SessionList{All: []api.Session{web, db, popup}, Agents: []api.Agent{
		agent("a1", api.AttentionIdle, 2, false), remote, agent("a3", api.AttentionIdle, 1, false), agent("a4", api.AttentionIdle, 0, false),
	}}
	byAgent := map[string]*api.Session{}
	for _, row := range Inbox(facetstest.List(list)) {
		byAgent[row.Agent.ID] = row.Session
	}
	if byAgent["a1"] == nil || byAgent["a1"].Name != "web" {
		t.Fatalf("a local agent: %+v", byAgent["a1"])
	}
	if byAgent["a2"] == nil || byAgent["a2"].Name != "db" {
		t.Fatalf("another host's agent: %+v", byAgent["a2"])
	}
	if byAgent["a3"] != nil || byAgent["a4"] != nil {
		t.Fatalf("an agent in a hidden session, or in none, has a session: %+v %+v", byAgent["a3"], byAgent["a4"])
	}
}

func TestAnAgentFromAnOlderPeerIsPlacedByItsState(t *testing.T) {
	older := func(id string, state api.AgentState) api.Agent { return api.Agent{ID: id, State: state, Since: base} }
	list := api.SessionList{Agents: []api.Agent{
		older("idle", api.AgentSettled), older("busy", api.AgentWorking), older("asks", api.AgentAwaitingApproval), older("stuck", api.AgentBlocked),
	}}
	rows := Inbox(facetstest.List(list))
	got := map[string]api.AttentionStatus{}
	for _, row := range rows {
		got[row.Agent.ID] = api.AttentionStatus(row.Section)
	}
	want := map[string]api.AttentionStatus{"idle": api.AttentionIdle, "busy": api.AttentionWorking, "asks": api.AttentionNeedsYou, "stuck": api.AttentionNeedsYou}
	for id, section := range want {
		if got[id] != section {
			t.Errorf("%s is %q, want %q", id, got[id], section)
		}
	}
}

func TestAStatusThisBuildDoesNotKnowSortsLast(t *testing.T) {
	list := api.SessionList{Agents: []api.Agent{agent("odd", "escalated", 9, false), agent("settled", api.AttentionSettled, 0, false)}}
	if got := ids(Inbox(facetstest.List(list))); !slices.Equal(got, []string{"settled", "odd"}) {
		t.Fatalf("order %v", got)
	}
}
