package core_test

import (
	"slices"
	"testing"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/ui/picker/core"
	"github.com/napisani/muxsy/internal/ui/picker/core/coretest"
)

// The picker shows a mark and a lookup before the daemon's next list, so the
// filter and the sections must follow them at once.
func TestAFactLearnedAheadOfTheListMovesItsFacet(t *testing.T) {
	fake := &coretest.Fake{MarkAttention: &api.Attention{Status: api.AttentionIdle, ReturnedAt: returned}}
	c, row := inboxCore(fake, api.LocalHost, &api.Attention{Status: api.AttentionUnread, ReturnedAt: returned})
	task, err := c.MarkAgent(core.InboxSeen, row)
	if err != nil {
		t.Fatal(err)
	}
	c.Apply(task())
	c.ToggleFacet(core.ScreenInbox, api.FacetState, string(api.AttentionIdle))
	if rows := c.Inbox(); len(rows) != 1 || rows[0].Agent.ID != row.Agent.ID || rows[0].Section != string(api.AttentionIdle) {
		t.Fatalf("the marked agent under state=idle: %+v", rows)
	}

	fake = &coretest.Fake{LookupResult: api.Metadata{Project: "muxsy"}}
	c = open(fake, local("$1", "web"))
	c.Apply(c.Enrich(c.Rows()[0], false)())
	c.ToggleFacet(core.ScreenSessions, api.FacetRepo, "muxsy")
	if rows := c.SessionRows(); len(rows) != 1 {
		t.Fatalf("the session just looked up under repo=muxsy: %+v", rows)
	}
}

// Tasks run at once, so an earlier choice's may finish last.
func TestTheLastFilterChosenIsTheOneRemembered(t *testing.T) {
	fake := &coretest.Fake{}
	c := open(fake, local("$1", "web"))
	first := c.ToggleFacet(core.ScreenSessions, api.FacetHost, "beta")
	second := c.ToggleFacet(core.ScreenSessions, api.FacetHost, api.LocalHost)
	second()
	first()
	writes := fake.Writes(core.SettingSessionsFilter)
	if want := `{"host":["beta","local"]}`; !slices.Equal(writes, []string{want, want}) {
		t.Fatalf("remembered %q, want %q last", writes, want)
	}
	if len(fake.Writes(core.SettingSessionsGroup)) != 0 {
		t.Fatal("choosing a filter rewrote the grouping")
	}
}
