package picker

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/ui/picker/core"
	"github.com/napisani/muxsy/internal/ui/picker/icons"
)

var scannedAt = time.Date(2026, 10, 28, 12, 0, 0, 0, time.UTC)

func remoteRow(hostName string, id, name string, freshness api.Freshness) Row {
	return Row{Host: hostName, ID: id, Name: name, Freshness: freshness, ScannedAt: scannedAt}
}

func runBatch(t *testing.T, command tea.Cmd) []tea.Msg {
	t.Helper()
	batch, ok := command().(tea.BatchMsg)
	if !ok {
		t.Fatalf("command is not a batch")
	}
	var messages []tea.Msg
	for _, inner := range batch {
		if inner != nil {
			messages = append(messages, inner())
		}
	}
	return messages
}

func TestSessionsWithTheSameTmuxIDOnDifferentHostsAreIndependent(t *testing.T) {
	actions := &fakeActions{}
	model := newModel([]Row{{Host: api.LocalHost, ID: "$3", Name: "one"}, remoteRow("supermicro", "$3", "two", api.Live)}, actions)
	updated, _ := model.Update(special(tea.KeyDown))
	model = asModel(t, updated)
	updated, _ = removeSelected(t, model)
	model = asModel(t, updated)
	if _, local := model.core.Removing()[local("$3")]; local || len(model.core.Removing()) != 1 {
		t.Fatalf("removals=%v", model.core.Removing())
	}
	if content := model.View().Content; strings.Count(content, icons.Removing) != 1 {
		t.Fatalf("removal icon shown on both rows:\n%s", content)
	}
}

func TestResolvedMetadataSurvivesARowRefresh(t *testing.T) {
	actions := &fakeActions{
		Rows:         []Row{remoteRow("supermicro", "$3", "homelab", api.Live)},
		LookupResult: api.Metadata{Project: "monorepo", PullRequest: api.PullRequest{Found: true, Number: 407}},
	}
	model := newModel([]Row{remoteRow("supermicro", "$3", "homelab", api.Stored)}, actions)
	updated, _ := model.Update(model.core.Enrich(model.core.Rows()[0], false)())
	model = asModel(t, updated)
	stale := api.SessionList{All: []Row{remoteRow("supermicro", "$3", "homelab", api.Live)}, HostStates: []api.HostState{{Name: "supermicro"}}}
	updated, _ = model.Update(core.SnapshotChanged{Current: stale})
	model = asModel(t, updated)
	if model.core.Rows()[0].Metadata.PullRequest.Number != 407 || model.core.Rows()[0].Freshness != api.Live {
		t.Fatalf("row=%#v", model.core.Rows()[0])
	}
}

func TestViewShowsHostColumnWithAgeAndDimsStaleRows(t *testing.T) {
	model := newModel([]Row{
		{Host: api.LocalHost, ID: "$1", Name: "main"},
		remoteRow("supermicro", "$3", "homelab", api.Live),
		remoteRow("maclab", "$5", "builds", api.Stale),
		remoteRow("nicks-mbp", "$2", "notes", api.Stored),
	}, &fakeActions{})
	model.width, model.height = 100, 14
	model.now = func() time.Time { return scannedAt.Add(3 * time.Hour) }
	content := model.View().Content
	for _, want := range []string{"HOST", "supermicro", "maclab 3h", "nicks-mbp 3h"} {
		if !strings.Contains(content, want) {
			t.Fatalf("view missing %q:\n%s", want, content)
		}
	}
	if strings.Contains(content, "supermicro 3h") {
		t.Fatalf("live row shows an age:\n%s", content)
	}
	if hostCell(Row{Host: api.LocalHost, ID: "$1"}, scannedAt) != "" {
		t.Fatal("local row has a host cell")
	}
}

func TestViewOmitsHostColumnWithoutRemoteHosts(t *testing.T) {
	model := newModel([]Row{{Host: api.LocalHost, ID: "$1", Name: "main"}}, &fakeActions{})
	model.width, model.height = 80, 10
	if content := model.View().Content; strings.Contains(content, "HOST") {
		t.Fatalf("local-only view has a host column:\n%s", content)
	}
}

func TestEnterAndCategoryMovesActOnTheRemoteRow(t *testing.T) {
	actions := &fakeActions{Rows: []Row{remoteRow("supermicro", "$3", "homelab", api.Live)}}
	model := newModelWithCategories([]Row{remoteRow("supermicro", "$3", "homelab", api.Live)}, []string{"Active", "Parked"}, actions)
	updated, _ := model.Update(key("m"))
	model = asModel(t, updated)
	updated, _ = model.Update(key("l"))
	model = asModel(t, updated)
	updated, move := model.Update(special(tea.KeyEnter))
	model = asModel(t, updated)
	updated, _ = model.Update(move())
	model = asModel(t, updated)
	if actions.CategoryID != "$3" || actions.Category != "Parked" || actions.Reloads != 1 {
		t.Fatalf("category=%q %q reloads=%d", actions.CategoryID, actions.Category, actions.Reloads)
	}
}
