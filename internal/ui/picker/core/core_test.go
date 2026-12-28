package core_test

import (
	"context"
	"errors"
	"os/exec"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/facets/facetstest"
	"github.com/napisani/muxsy/internal/ui/picker/core"
	"github.com/napisani/muxsy/internal/ui/picker/core/coretest"
	"github.com/napisani/muxsy/internal/ui/picker/sortorder"
)

func local(id, name string) api.Session {
	return api.Session{Host: api.LocalHost, ID: id, Name: name}
}

func remote(name string, id, sessionName string) api.Session {
	return api.Session{Host: name, ID: id, Name: sessionName, Freshness: api.Live}
}

func open(fake *coretest.Fake, rows ...api.Session) *core.Core {
	return fake.NewCore(facetstest.List(api.SessionList{All: rows, Categories: []string{"Active", "PR", "Parked"}}))
}

func TestCoreImportsNoTerminalUI(t *testing.T) {
	deps, err := exec.Command("go", "list", "-deps", ".").Output()
	if err != nil {
		t.Skipf("go list unavailable: %v", err)
	}
	for _, dependency := range strings.Fields(string(deps)) {
		if strings.Contains(dependency, "bubbletea") || strings.Contains(dependency, "lipgloss") {
			t.Fatalf("core depends on %s", dependency)
		}
	}
}

func TestNewResolvesTheRememberedCategoryAndSort(t *testing.T) {
	rows := []api.Session{local("$1", "active"), {Host: api.LocalHost, ID: "$2", Name: "parked", Category: "Parked"}}
	for _, test := range []struct{ remembered, want string }{
		{"Parked", "Parked"}, {"parked", "Parked"}, {"Retired", "Active"}, {"", "Active"},
	} {
		fake := &coretest.Fake{Remembered: map[string]string{core.SettingCategory: test.remembered, core.SettingSort: string(sortorder.Branch)}}
		c := fake.NewCore(facetstest.List(api.SessionList{All: rows, Categories: []string{"Active", "PR", "Parked"}}))
		if c.ActiveCategory() != test.want || c.SortOrder() != sortorder.Branch {
			t.Errorf("remembered %q: category=%q sort=%q", test.remembered, c.ActiveCategory(), c.SortOrder())
		}
	}
}

func TestNoCategoriesLeaveOneTabForEverySession(t *testing.T) {
	c := (&coretest.Fake{}).NewCore(facetstest.List(api.SessionList{All: []api.Session{local("$1", "one"), {Host: api.LocalHost, ID: "$2", Name: "two", Category: "PR"}}}))
	if len(c.Categories()) != 1 || len(c.CategoryRows()) != 2 {
		t.Fatalf("categories=%q rows=%v", c.Categories(), c.CategoryRows())
	}
}

func TestCategoryRowsFollowTheActiveCategoryAndSortOrder(t *testing.T) {
	c := (&coretest.Fake{}).NewCore(facetstest.List(api.SessionList{
		Categories: []string{"Active", "PR"},
		All: []api.Session{
			{Host: api.LocalHost, ID: "$1", Name: "zeta"},
			{Host: api.LocalHost, ID: "$2", Name: "pr", Category: "PR"},
			{Host: api.LocalHost, ID: "$3", Name: "alpha", Category: "Active"},
		},
	}))
	ids := func() (got []string) {
		for _, row := range c.CategoryRows() {
			got = append(got, row.ID)
		}
		return got
	}
	if got := ids(); !reflect.DeepEqual(got, []string{"$1", "$3"}) {
		t.Fatalf("active rows=%v", got)
	}
	c.CycleSort()
	if got := ids(); !reflect.DeepEqual(got, []string{"$3", "$1"}) {
		t.Fatalf("branch-sorted rows=%v", got)
	}
	c.MoveCategory(1)
	if got := ids(); !reflect.DeepEqual(got, []string{"$2"}) {
		t.Fatalf("PR rows=%v", got)
	}
}

func TestMissingCategoryIsAViewNotAnAssignment(t *testing.T) {
	row := local("$1", "lost")
	row.Category = "Old"
	list := api.SessionList{All: []api.Session{row}, Categories: []string{"Active", "Uncategorized", "Old"}}
	c := (&coretest.Fake{}).NewCore(facetstest.List(list))
	c.ChooseCategory(row)
	list.Categories = list.Categories[:2]
	c.Apply(core.SnapshotChanged{Current: facetstest.List(list)})
	if _, ok := c.Choice(); ok {
		t.Fatal("stale choice survived reload")
	}
	c.MoveCategory(-1)
	if c.ActiveCategory() != "Uncategorized (missing)" || len(c.CategoryRows()) != 1 || len(c.Categories()) != 2 {
		t.Fatalf("tabs=%v rows=%v", c.Tabs(), c.CategoryRows())
	}
	c.ChooseCategory(row)
	if choice, ok := c.Choice(); !ok || choice.Index != 0 {
		t.Fatal("fallback offered as a destination")
	}
	list.Categories = append(list.Categories, "OLD")
	c.Apply(core.SnapshotChanged{Current: facetstest.List(list)})
	c.MoveCategory(-1)
	if c.ActiveCategory() != "OLD" || len(c.CategoryRows()) != 1 || c.CategoryRows()[0].Category != "Old" {
		t.Fatalf("restored rows=%v", c.CategoryRows())
	}
}

func TestSwitchHoldsTheOperationUntilItsEventArrives(t *testing.T) {
	fake := &coretest.Fake{}
	c := open(fake, local("$1", "target"))
	task := c.Switch(core.Entry{Session: local("$1", "target")})
	if !c.Busy() || !c.Blocked(core.SessionSwitch) || !c.Blocked(core.PickerClose) || c.Blocked(core.PROpen) {
		t.Fatalf("busy=%v", c.Busy())
	}
	event := task()
	if switched := fake.LastSwitch(); switched.ID != "$1" {
		t.Fatalf("switched=%v", switched)
	}
	if !c.Apply(event) || !c.Busy() {
		t.Fatal("a finished switch should stay in flight while the view closes")
	}
}

func TestFailedSwitchReleasesTheOperation(t *testing.T) {
	fake := &coretest.Fake{SwitchErr: errors.New("no client")}
	c := open(fake, local("$1", "target"))
	event := c.Switch(core.Entry{Session: local("$1", "target")})()
	if finished := eventAs[core.SwitchFinished](t, event); finished.Err == nil {
		t.Fatalf("event=%#v", event)
	}
	if !c.Apply(event) || c.Busy() {
		t.Fatalf("busy=%v", c.Busy())
	}
}

func TestStaleSwitchEventIsIgnored(t *testing.T) {
	c := open(&coretest.Fake{}, local("$1", "target"))
	c.Remove(local("$1", "target"))
	if c.Apply(core.SwitchFinished{Ref: api.SessionRef{Host: api.LocalHost, ID: "$1"}}) || c.Busy() || len(c.Removing()) != 1 {
		t.Fatal("a switch event with no switch in flight changed state")
	}
}

func TestRemovalsTrackEachSessionAndOnlyBlockClosing(t *testing.T) {
	fake := &coretest.Fake{Rows: []api.Session{local("$2", "second")}}
	c := open(fake, local("$1", "first"), local("$2", "second"))
	first := c.Remove(local("$1", "first"))
	if first == nil || len(c.Removing()) != 1 || c.Idle() {
		t.Fatalf("removing=%v", c.Removing())
	}
	if c.Remove(local("$1", "first")) != nil {
		t.Fatal("the same session was removed twice")
	}
	if !c.Blocked(core.PickerClose) || !c.Blocked(core.SessionSwitch) || c.Blocked(core.SessionRemove) || c.Busy() {
		t.Fatal("removal blocking policy")
	}
	second := c.Remove(local("$2", "second"))
	if len(c.Removing()) != 2 {
		t.Fatalf("removing=%v", c.Removing())
	}
	if !c.Apply(first()) || len(c.Removing()) != 1 {
		t.Fatalf("first outcome cleared every removal: %v", c.Removing())
	}
	if rows := c.Rows(); len(rows) != 1 || rows[0].ID != "$2" {
		t.Fatalf("rows not refreshed: %#v", rows)
	}
	if !c.Apply(second()) || !c.Idle() {
		t.Fatal("removals did not settle")
	}
	if c.Apply(core.RemovalFinished{Outcome: core.Outcome{Ref: api.SessionRef{Host: api.LocalHost, ID: "$9"}}}) {
		t.Fatal("an outcome for an untracked removal applied")
	}
}

func TestRemovalTasksRunConcurrently(t *testing.T) {
	fake := &coretest.Fake{RemoveStarted: make(chan string, 2), RemoveRelease: make(chan struct{})}
	c := open(fake, local("$1", "first"), local("$2", "second"))
	first, second := c.Remove(local("$1", "first")), c.Remove(local("$2", "second"))
	done := make(chan core.Event, 2)
	go func() { done <- first() }()
	go func() { done <- second() }()
	for range 2 {
		select {
		case <-fake.RemoveStarted:
		case <-time.After(time.Second):
			t.Fatal("a removal was serialized behind another")
		}
	}
	close(fake.RemoveRelease)
	for range 2 {
		<-done
	}
}

func TestMoveSessionStoresTheCategoryReloadsAndAppliesRows(t *testing.T) {
	fake := &coretest.Fake{Rows: []api.Session{{Host: api.LocalHost, ID: "$1", Name: "target", Category: "PR"}}}
	c := open(fake, local("$1", "target"))
	event := c.MoveSession(local("$1", "target"), "PR")()
	moved := eventAs[core.CategoryMoved](t, event)
	if fake.CategoryID != "$1" || fake.Category != "PR" || !moved.Refreshed || moved.Err != nil {
		t.Fatalf("stored %q=%q event=%#v", fake.CategoryID, fake.Category, moved)
	}
	if !c.Busy() {
		t.Fatal("move not in flight")
	}
	if !c.Apply(event) || c.Busy() || c.Rows()[0].Category != "PR" {
		t.Fatalf("busy=%v rows=%#v", c.Busy(), c.Rows())
	}
}

func TestMoveSessionToTheDefaultCategoryStoresItUnset(t *testing.T) {
	fake := &coretest.Fake{}
	c := open(fake, local("$1", "target"))
	c.MoveSession(local("$1", "target"), "Active")()
	if fake.Category != "" || fake.CategoryID != "$1" {
		t.Fatalf("stored %q=%q", fake.CategoryID, fake.Category)
	}
}

func TestMoveSessionOnARemoteHostReloadsThatHost(t *testing.T) {
	row := remote("supermicro", "$3", "homelab")
	fake := &coretest.Fake{Rows: []api.Session{row}}
	c := open(fake, row)
	c.Apply(c.MoveSession(row, "Parked")())
	if fake.Reloads != 1 || fake.Category != "Parked" {
		t.Fatalf("reloads=%d category=%q", fake.Reloads, fake.Category)
	}
}

func TestMoveSessionFailures(t *testing.T) {
	for _, test := range []struct {
		name      string
		fake      *coretest.Fake
		refreshed bool
		wantErr   bool
	}{
		{"store fails", &coretest.Fake{SetCategoryErr: errors.New("tmux failed")}, false, true},
		{"reload fails", &coretest.Fake{ReloadErr: errors.New("scan failed")}, false, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			c := open(test.fake, local("$1", "target"))
			event := c.MoveSession(local("$1", "target"), "PR")()
			moved := eventAs[core.CategoryMoved](t, event)
			if moved.Refreshed != test.refreshed || (moved.Err != nil) != test.wantErr {
				t.Fatalf("event=%#v", moved)
			}
			if !c.Apply(event) || c.Busy() {
				t.Fatalf("busy=%v", c.Busy())
			}
		})
	}
}

func TestCategoryMoveEventIsStaleWhenNothingIsMoving(t *testing.T) {
	c := open(&coretest.Fake{}, local("$1", "target"))
	if c.Apply(core.CategoryMoved{Ref: api.SessionRef{Host: api.LocalHost, ID: "$1"}}) {
		t.Fatal("stale category event applied")
	}
}

func TestMoveCategoryChangesTheTabAtOnceAndPersistsAfter(t *testing.T) {
	fake := &coretest.Fake{}
	c := open(fake, local("$1", "one"))
	var events []core.Event
	for _, step := range []struct {
		delta int
		want  string
	}{{1, "PR"}, {1, "Parked"}, {-1, "PR"}, {-1, "Active"}} {
		task := c.MoveCategory(step.delta)
		if c.ActiveCategory() != step.want {
			t.Fatalf("category=%q want %q", c.ActiveCategory(), step.want)
		}
		events = append(events, task())
	}
	if want, got := []string{"PR", "Parked", "PR", "Active"}, fake.Writes(core.SettingCategory); !reflect.DeepEqual(got, want) {
		t.Fatalf("persisted=%v", got)
	}
	if saved := eventAs[core.ActiveCategorySaved](t, events[0]); saved.Category != "PR" || saved.Err != nil {
		t.Fatalf("event=%#v", saved)
	}
}

func TestCycleSortChangesTheOrderAtOnceAndPersistsAfter(t *testing.T) {
	fake := &coretest.Fake{RememberErr: errors.New("daemon failed")}
	c := open(fake, local("$1", "one"))
	var saved []core.SortSaved
	for _, want := range []sortorder.Order{sortorder.Branch, sortorder.PRNumber, sortorder.Recency} {
		task := c.CycleSort()
		if c.SortOrder() != want {
			t.Fatalf("sort=%q want %q", c.SortOrder(), want)
		}
		saved = append(saved, eventAs[core.SortSaved](t, task()))
	}
	if want, got := []string{string(sortorder.Branch), string(sortorder.PRNumber), string(sortorder.Recency)}, fake.Writes(core.SettingSort); !reflect.DeepEqual(got, want) {
		t.Fatalf("persisted=%v", got)
	}
	if saved[0].Err == nil || saved[0].Order != sortorder.Branch || c.SortOrder() != sortorder.Recency {
		t.Fatalf("a failed save changed the active order: %#v", saved[0])
	}
}

func TestEnrichEventsMarkTheSessionLookedUpAndMergeIntoItsRow(t *testing.T) {
	row := api.Session{Host: api.LocalHost, ID: "$1", Name: "feature", Metadata: api.Metadata{Project: "kept", Branch: "main"}}
	fake := &coretest.Fake{LookupResult: api.Metadata{PullRequest: api.PullRequest{Found: true, Number: 42}}}
	c := open(fake, row)
	if c.Enriched(row.Ref()) || c.LookupState(row.Ref(), coretest.LookupName) != api.LookupUnknown {
		t.Fatal("looked up before any lookup")
	}
	if !c.Apply(c.Enrich(row, false)()) {
		t.Fatal("enrich event ignored")
	}
	got := c.Rows()[0].Metadata
	if !c.Enriched(row.Ref()) || c.LookupState(row.Ref(), coretest.LookupName) != api.LookupPresent || got.PullRequest.Number != 42 || got.Project != "kept" || got.Branch != "main" {
		t.Fatalf("metadata=%#v state=%v", got, c.LookupState(row.Ref(), coretest.LookupName))
	}
	if !reflect.DeepEqual(fake.LookupForces, []bool{false}) {
		t.Fatalf("forces=%v", fake.LookupForces)
	}
}

func TestEnrichmentStateDistinguishesAbsentStaleAndFailed(t *testing.T) {
	row := api.Session{Host: api.LocalHost, ID: "$1", Name: "feature", Metadata: api.Metadata{Project: "kept"}}
	cases := []struct {
		name string
		fake *coretest.Fake
		want api.LookupState
	}{
		{"no pull request", &coretest.Fake{LookupResult: api.Metadata{Project: "kept"}}, api.LookupAbsent},
		{"found", &coretest.Fake{LookupResult: api.Metadata{PullRequest: api.PullRequest{Found: true, Number: 7}}}, api.LookupPresent},
		{"stale answer", &coretest.Fake{LookupResult: api.Metadata{Project: "cached", PullRequest: api.PullRequest{Found: true, Number: 7}}, LookupErr: errors.New("offline")}, api.LookupStale},
		{"nothing at all", &coretest.Fake{LookupErr: errors.New("offline")}, api.LookupFailed},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cr := open(c.fake, row)
			cr.Apply(cr.Enrich(row, false)())
			if got := cr.LookupState(row.Ref(), coretest.LookupName); got != c.want {
				t.Fatalf("state = %v, want %v", got, c.want)
			}
			if !cr.Enriched(row.Ref()) {
				t.Fatal("a failed lookup must still count as looked up, or it retries on every cursor move")
			}
		})
	}
}

func TestMetadataFailureKeepsTheRowUnlessTheLookupReturnedStaleData(t *testing.T) {
	row := api.Session{Host: api.LocalHost, ID: "$1", Name: "feature", Metadata: api.Metadata{Project: "kept"}}
	c := open(&coretest.Fake{LookupErr: errors.New("offline")}, row)
	c.Apply(c.Enrich(row, false)())
	if got := c.Rows()[0].Metadata; got.Project != "kept" || !c.Enriched(row.Ref()) {
		t.Fatalf("metadata=%#v", got)
	}
	stale := api.Metadata{Project: "cached", PullRequest: api.PullRequest{Found: true, Number: 7}}
	c = open(&coretest.Fake{LookupResult: stale, LookupErr: errors.New("offline")}, row)
	c.Apply(c.Enrich(row, false)())
	if got := c.Rows()[0].Metadata; got.PullRequest.Number != 7 {
		t.Fatalf("stale metadata discarded: %#v", got)
	}
}

func TestAReplacementSessionNeverInheritsTheOldRowsPR(t *testing.T) {
	for _, delayed := range []bool{true, false} {
		old := local("$1", "feature")
		old.ShortID = "s1"
		replacement := local("$1", "unrelated")
		replacement.ShortID = "s2"
		c := open(&coretest.Fake{LookupResult: api.Metadata{PullRequest: api.PullRequest{Found: true, Number: 7}}}, old)
		answer := c.Enrich(old, false)()
		if !delayed {
			c.Apply(answer)
		}
		c.Apply(core.SnapshotChanged{Current: api.SessionList{All: []api.Session{replacement}}})
		if delayed {
			c.Apply(answer)
		}
		if got := c.Rows()[0]; got.Metadata.PullRequest.Found || c.Enriched(got.Ref()) {
			t.Errorf("delayed=%t: replacement treated as looked up, metadata=%+v", delayed, got.Metadata)
		}
	}
}

func TestAFailedRefreshKeepsTheEarlierAnswerAsStale(t *testing.T) {
	row := api.Session{Host: api.LocalHost, ID: "$1", Name: "feature"}
	fake := &coretest.Fake{LookupResult: api.Metadata{Project: "monorepo", PullRequest: api.PullRequest{Found: true, Number: 9}}}
	c := open(fake, row)
	c.Apply(c.Enrich(row, false)())
	fake.LookupResult, fake.LookupErr = api.Metadata{}, errors.New("offline")
	c.Apply(c.Enrich(row, true)())
	if got := c.Rows()[0].Metadata; got.PullRequest.Number != 9 {
		t.Fatalf("a failed refresh erased the earlier answer: %#v", got)
	}
	if state := c.LookupState(row.Ref(), coretest.LookupName); state != api.LookupStale {
		t.Fatalf("state = %v, want stale", state)
	}
	// The kept answer must also survive the next row replacement.
	c.Apply(core.SnapshotChanged{Current: api.SessionList{All: []api.Session{{Host: api.LocalHost, ID: "$1", Name: "feature"}}, HostStates: []api.HostState{{Name: api.LocalHost}}}})
	if got := c.Rows()[0].Metadata; got.PullRequest.Number != 9 {
		t.Fatalf("row replacement dropped the stale answer: %#v", got)
	}
}

// scripted is a daemon whose lookups answer from a script, one result per
// call.
type scripted struct {
	*coretest.Fake
	answers []api.SessionEnrichResult
}

func (d *scripted) Enrich(context.Context, api.Session, bool) (api.SessionEnrichResult, error) {
	answer := d.answers[0]
	d.answers = d.answers[1:]
	return answer, nil
}

func TestLookupsAnswerAndFailIndependently(t *testing.T) {
	row := api.Session{Host: api.LocalHost, ID: "$1", Name: "feature"}
	found := api.Metadata{Project: "muxsy", PullRequest: api.PullRequest{Found: true, Number: 5}}
	daemon := &scripted{Fake: &coretest.Fake{}, answers: []api.SessionEnrichResult{
		{Lookups: []api.Lookup{{Name: "project", State: api.LookupPresent, Applied: true}, {Name: "pr", State: api.LookupPresent, Applied: true}}, Metadata: found},
		{Lookups: []api.Lookup{{Name: "project", State: api.LookupPresent, Applied: true}, {Name: "pr", State: api.LookupFailed, Error: "offline"}}, Metadata: found},
	}}
	deps := daemon.Deps()
	deps.Daemon = daemon
	c := core.New(deps, api.SessionList{All: []api.Session{row}}, nil)
	c.Apply(c.Enrich(row, false)())
	if got := c.Rows()[0].Metadata; got != found {
		t.Fatalf("metadata=%#v", got)
	}
	finished := eventAs[core.EnrichFinished](t, c.Enrich(row, true)())
	var failed *core.LookupError
	if !errors.As(finished.Err(), &failed) || failed.Lookup != "pr" || failed.Reason != "offline" {
		t.Fatalf("err=%v", finished.Err())
	}
	c.Apply(finished)
	if c.LookupState(row.Ref(), "project") != api.LookupPresent || c.LookupState(row.Ref(), "pr") != api.LookupStale {
		t.Fatalf("states = %v, %v", c.LookupState(row.Ref(), "project"), c.LookupState(row.Ref(), "pr"))
	}
	// The answers survive a row replacement.
	c.Apply(core.SnapshotChanged{Current: api.SessionList{All: []api.Session{row}, HostStates: []api.HostState{{Name: api.LocalHost}}}})
	if got := c.Rows()[0].Metadata; got != found {
		t.Fatalf("row replacement lost data: %#v", got)
	}
}

func TestAFailedLookupThatClearedItsAnswerIsNotKeptAsStale(t *testing.T) {
	row := api.Session{Host: api.LocalHost, ID: "$1", Name: "feature"}
	daemon := &scripted{Fake: &coretest.Fake{}, answers: []api.SessionEnrichResult{
		{Lookups: []api.Lookup{{Name: "pr", State: api.LookupPresent, Applied: true}}, Metadata: api.Metadata{PullRequest: api.PullRequest{Found: true, Number: 5}}},
		{Lookups: []api.Lookup{{Name: "pr", State: api.LookupFailed, Error: "closed", Applied: true}}},
	}}
	deps := daemon.Deps()
	deps.Daemon = daemon
	c := core.New(deps, api.SessionList{All: []api.Session{row}}, nil)
	c.Apply(c.Enrich(row, false)())
	c.Apply(c.Enrich(row, true)())
	if got := c.Rows()[0].Metadata.PullRequest; got.Found {
		t.Fatalf("the core restored the answer the lookup cleared: %#v", got)
	}
	if state := c.LookupState(row.Ref(), "pr"); state != api.LookupFailed {
		t.Fatalf("state = %v, want failed", state)
	}
}

func TestAnotherClientsRefreshSupersedesThePickerLookup(t *testing.T) {
	row := remote("supermicro", "$3", "homelab")
	row.Metadata.Project = "original"
	fake := &coretest.Fake{LookupResult: api.Metadata{Project: "local", PullRequest: api.PullRequest{Found: true, Number: 17}}}
	c := open(fake, row)
	c.Apply(c.Enrich(row, false)())
	update := func(want int) {
		t.Helper()
		c.Apply(core.SnapshotChanged{Current: api.SessionList{All: []api.Session{row}}})
		if got := c.Rows()[0].Metadata.PullRequest.Number; got != want {
			t.Fatalf("got PR %d, want %d", got, want)
		}
	}
	update(17)
	row.Metadata = fake.LookupResult
	update(17)
	row.Metadata.PullRequest.Number = 21
	update(21)
	row.Metadata.PullRequest = api.PullRequest{}
	update(0)
}

func TestUpdatesReplaceRowsAndKeepResolvedMetadata(t *testing.T) {
	stored := remote("supermicro", "$3", "homelab")
	stored.Freshness = api.Stored
	fake := &coretest.Fake{Rows: []api.Session{stored}, LookupResult: api.Metadata{Project: "monorepo", PullRequest: api.PullRequest{Found: true, Number: 407}}}
	c := open(fake, stored)
	c.Apply(c.Enrich(stored, false)())

	fresh := api.SessionList{All: []api.Session{remote("supermicro", "$3", "homelab")}, HostStates: []api.HostState{{Name: "supermicro"}}}
	if !c.Apply(core.SnapshotChanged{Current: fresh}) {
		t.Fatal("update ignored")
	}
	if row := c.Rows()[0]; row.Metadata.PullRequest.Number != 407 || row.Freshness != api.Live || len(c.HostStates()) != 1 {
		t.Fatalf("row=%#v states=%v", row, c.HostStates())
	}
}

func TestCreateSwitchesToTheNewSessionAndReleasesTheOperation(t *testing.T) {
	fake := &coretest.Fake{}
	c := open(fake, local("$1", "main"))
	task := c.Create(core.CreateRequest{Host: "supermicro", Name: "notes", Dir: "~"})
	if !c.Busy() || !c.Blocked(core.SessionCreate) {
		t.Fatal("create not in flight")
	}
	event := task()
	if finished := eventAs[core.CreateFinished](t, event); finished.Err != nil || !reflect.DeepEqual(fake.Created, []string{"supermicro/notes ~"}) {
		t.Fatalf("event=%#v created=%v", event, fake.Created)
	}
	if want := []api.SessionRef{{Host: "supermicro", ID: "$new"}}; !reflect.DeepEqual(fake.Switched, want) {
		t.Fatalf("switched=%v", fake.Switched)
	}
	if !c.Apply(event) || c.Busy() {
		t.Fatalf("busy=%v", c.Busy())
	}
}

func TestCreateInAWorktreeSwitchesToItsSession(t *testing.T) {
	fake := &coretest.Fake{}
	c := open(fake, local("$1", "main"))
	event := c.Create(core.CreateRequest{Host: "supermicro", Name: "feat", Dir: "/code/app", Worktree: true})()
	if finished := eventAs[core.CreateFinished](t, event); finished.Err != nil || !reflect.DeepEqual(fake.Created, []string{"supermicro:/code/app@feat"}) {
		t.Fatalf("event=%#v created=%v", event, fake.Created)
	}
	if want := []api.SessionRef{{Host: "supermicro", ID: "$wt"}}; !reflect.DeepEqual(fake.Switched, want) {
		t.Fatalf("switched=%v", fake.Switched)
	}
}

// The Host picks a repo root Session's free name: it sees every Session,
// hidden ones too, and the picker's rows may be stale.
func TestARepoRootCreateAsksItsHostForAFreeName(t *testing.T) {
	fake := &coretest.Fake{}
	c := open(fake, local("$1", "monorepo"))
	c.Create(core.CreateRequest{Host: api.LocalHost, Name: "monorepo", Dir: "/r", Unique: true})()
	if want := []string{"local/monorepo /r unique"}; !reflect.DeepEqual(fake.Created, want) {
		t.Fatalf("created=%v", fake.Created)
	}
}

// linkedTo opens a Core whose rows include one on each of hosts, so they are
// the other hosts a form offers.
func linkedTo(fake *coretest.Fake, hosts ...string) *core.Core {
	current := api.SessionList{All: []api.Session{{Host: api.LocalHost, ID: "$1", Name: "main"}}}
	for _, name := range hosts {
		current.HostStates = append(current.HostStates, api.HostState{Name: name, Freshness: api.Live})
	}
	return fake.NewCore(current)
}

func TestTheFormLoadsWhatEachHostOffersAndAFailingHostSaysWhy(t *testing.T) {
	fake := &coretest.Fake{
		HostRepos:  map[string][]api.Repo{api.LocalHost: {{Name: "monorepo", Root: "/code/monorepo"}}},
		HostAgents: map[string]api.AgentKinds{api.LocalHost: {Default: "pi", Installed: []string{"pi"}}},
		ReposErr:   map[string]error{"supermicro": errors.New("unreachable")},
		AgentsErr:  map[string]error{"supermicro": errors.New("unreachable")},
	}
	c := linkedTo(fake, "supermicro")
	tasks := c.OpenCreateForm(api.LocalHost, "monorepo")
	// The hosts answer in any order; each one's choices apply as they come.
	for index := len(tasks) - 1; index >= 0; index-- {
		if !c.Apply(tasks[index]()) {
			t.Fatal("the open form's load was refused")
		}
	}
	form, open := c.CreateForm()
	if options, chosen := form.Choices(core.FieldRepo); !open || options[chosen] != "monorepo" || form.Host().Agents.Default != "pi" {
		t.Fatalf("open=%v options=%v chosen=%d host=%+v", open, options, chosen, form.Host())
	}
	// From the prompt, the next field wraps to the host.
	c.FormInput(core.FormNext, "")
	c.FormInput(core.FormChooseNext, "")
	if form, _ := c.CreateForm(); form.Host().Host != "supermicro" || form.Host().ReposProblem != "unreachable" || form.Host().AgentProblem != "unreachable" {
		t.Fatalf("supermicro=%+v", form.Host())
	}
}

// A form closed and opened again while its choices load gets only its own
// load's.
func TestAReopenedFormGetsOnlyItsOwnLoad(t *testing.T) {
	fake := &coretest.Fake{HostRepos: map[string][]api.Repo{api.LocalHost: {{Name: "monorepo", Root: "/m"}}}}
	c := linkedTo(fake)
	earlier := c.OpenCreateForm(api.LocalHost, "")[0]
	c.FormInput(core.FormCancel, "")
	if _, open := c.CreateForm(); open {
		t.Fatal("cancel left the form open")
	}
	if c.Apply(earlier()) {
		t.Fatal("a closed form's load applied")
	}
	later := c.OpenCreateForm(api.LocalHost, "")[0]
	if c.Apply(earlier()) || !c.Apply(later()) {
		t.Fatal("the earlier form's load applied, or the open one's did not")
	}
	if form, _ := c.CreateForm(); !form.Host().ReposLoaded {
		t.Fatal("the open form's load did not apply")
	}
}

// Typing or pasting the prompt shows the model field, and that change itself
// returns the load of the agent's models; nothing else has to ask for them.
func TestAFormChangeLoadsTheModelsItNowNeeds(t *testing.T) {
	for name, change := range map[string]func(c *core.Core) core.Task{
		"typed": func(c *core.Core) core.Task {
			task, request, err := c.FormInput("", "f")
			if err != nil || request.Host != "" {
				t.Fatalf("a keystroke created: request=%+v err=%v", request, err)
			}
			return task
		},
		"pasted": func(c *core.Core) core.Task { return c.FormPaste("fix it") },
	} {
		t.Run(name, func(t *testing.T) {
			fake := &coretest.Fake{
				HostAgents: map[string]api.AgentKinds{api.LocalHost: {Default: "pi", Installed: []string{"pi"}}},
				KindModels: map[string][]api.AgentModel{"pi": {{ID: "anthropic/claude-e2e"}}},
			}
			c := linkedTo(fake)
			for _, task := range c.OpenCreateForm(api.LocalHost, "") {
				c.Apply(task())
			}
			load := change(c)
			if load == nil {
				t.Fatal("the change asked for no models")
			}
			if !c.Apply(load()) {
				t.Fatal("the models' answer was refused")
			}
			if form, _ := c.CreateForm(); !form.Models().Loaded || len(form.Models().Models) != 1 {
				t.Fatalf("models=%+v", form.Models())
			}
			if again, _, _ := c.FormInput("", "x"); again != nil {
				t.Fatal("the models were asked for twice")
			}
		})
	}
}

func TestFormInputRunsTheFormToItsCreate(t *testing.T) {
	fake := &coretest.Fake{
		HostRepos:  map[string][]api.Repo{api.LocalHost: {{Name: "monorepo", Root: "/m"}}},
		HostAgents: map[string]api.AgentKinds{api.LocalHost: {Default: "pi", Installed: []string{"claude", "pi"}}},
	}
	c := linkedTo(fake)
	for _, task := range c.OpenCreateForm(api.LocalHost, "monorepo") {
		c.Apply(task())
	}
	for _, key := range []string{"f", "i", "x"} {
		c.FormInput("", key)
	}
	// Back past the name to the worktree choice.
	c.FormInput(core.FormPrev, "")
	c.FormInput(core.FormPrev, "")
	c.FormInput(core.FormChooseNext, "")
	if _, _, err := c.FormInput(core.FormSubmit, ""); !errors.Is(err, core.ErrWorktreeNameNeeded) {
		t.Fatalf("err=%v", err)
	}
	c.FormInput(core.FormNext, "")
	c.FormInput("", "feat")
	task, request, err := c.FormInput(core.FormSubmit, "")
	if err != nil || task == nil || !request.Worktree || request.Name != "feat" || request.Kind != "pi" || !c.Busy() {
		t.Fatalf("request=%+v err=%v busy=%v", request, err, c.Busy())
	}
	if got, _, _ := c.FormInput("", "x"); got != nil {
		t.Fatal("the form took input while its create ran")
	}
	if finished := eventAs[core.CreateFinished](t, task()); finished.Err != nil || !reflect.DeepEqual(fake.Created, []string{"local:/m@feat pi: fix"}) {
		t.Fatalf("finished=%+v created=%v", finished, fake.Created)
	}
	// A worktree on that line already is opened, not refused.
	if !fake.Worktrees[0].OpenIfExists {
		t.Fatalf("worktree.create %+v does not open an existing one", fake.Worktrees[0])
	}
}

func TestAPromptWithoutAWorktreeSpawnsTheAgentInItsSession(t *testing.T) {
	fake := &coretest.Fake{}
	c := open(fake, local("$1", "main"))
	event := c.Create(core.CreateRequest{Host: "supermicro", Name: "app", Dir: "/srv/app", Unique: true, Prompt: "fix it", Kind: "codex"})()
	if finished := eventAs[core.CreateFinished](t, event); finished.Err != nil || !reflect.DeepEqual(fake.Created, []string{"supermicro/app /srv/app unique codex: fix it"}) {
		t.Fatalf("finished=%+v created=%v", finished, fake.Created)
	}
	if want := []api.SessionRef{{Host: "supermicro", ID: "$ag"}}; !reflect.DeepEqual(fake.Switched, want) {
		t.Fatalf("switched=%v", fake.Switched)
	}
}

func TestTagsStayWithTheirSessionsAsRowsChange(t *testing.T) {
	one, two := api.Session{Host: api.LocalHost, ID: "$1", Name: "one", LastAttached: "20"}, api.Session{Host: api.LocalHost, ID: "$2", Name: "two", LastAttached: "10"}
	c := open(&coretest.Fake{}, one, two)
	first, second := c.Tag(one.Ref()), c.Tag(two.Ref())
	if first == "" || first == second {
		t.Fatalf("tags=%q %q", first, second)
	}
	three := api.Session{Host: api.LocalHost, ID: "$3", Name: "three", LastAttached: "30"}
	c.Apply(core.SnapshotChanged{Current: api.SessionList{All: []api.Session{three, one, two}}})
	if c.Tag(one.Ref()) != first || c.Tag(two.Ref()) != second || c.Tag(three.Ref()) == "" {
		t.Fatalf("tags moved: %q %q %q", c.Tag(one.Ref()), c.Tag(two.Ref()), c.Tag(three.Ref()))
	}
	// A session that went keeps its tag reserved for the launch, so a filter
	// typed for it never selects a newcomer.
	c.Apply(core.SnapshotChanged{Current: api.SessionList{All: []api.Session{one, three}}})
	four := api.Session{Host: api.LocalHost, ID: "$4", Name: "four"}
	c.Apply(core.SnapshotChanged{Current: api.SessionList{All: []api.Session{one, three, four}}})
	if c.Tag(four.Ref()) == second {
		t.Fatalf("a newcomer took the tag %q of a session that just went", second)
	}
}

func TestTagsAreRememberedForTheNextLaunch(t *testing.T) {
	one, two := api.Session{Host: api.LocalHost, ID: "$1", Name: "one", LastAttached: "20"}, api.Session{Host: api.LocalHost, ID: "$2", Name: "two", LastAttached: "10"}
	fake := &coretest.Fake{}
	c := open(fake, one, two)
	save := c.SaveTags()
	if save == nil {
		t.Fatal("new tags were not saved")
	}
	if saved := eventAs[core.TagsSaved](t, save()); saved.Err != nil {
		t.Fatal(saved.Err)
	}
	if c.SaveTags() != nil {
		t.Fatal("unchanged tags were saved again")
	}
	writes := fake.Writes(core.SettingTags)
	// The next launch lists two first, as recently attached, and keeps its tag.
	two.LastAttached = "30"
	next := (&coretest.Fake{Remembered: map[string]string{core.SettingTags: writes[0]}}).NewCore(api.SessionList{All: []api.Session{two, one}})
	if next.Tag(one.Ref()) != c.Tag(one.Ref()) || next.Tag(two.Ref()) != c.Tag(two.Ref()) {
		t.Fatalf("tags changed between launches: %q %q, then %q %q", c.Tag(one.Ref()), c.Tag(two.Ref()), next.Tag(one.Ref()), next.Tag(two.Ref()))
	}
	if next.SaveTags() != nil {
		t.Fatal("the remembered tags were saved again unchanged")
	}
	// Only the sessions shown are remembered.
	gone := (&coretest.Fake{Remembered: map[string]string{core.SettingTags: writes[0]}}).NewCore(api.SessionList{All: []api.Session{one}})
	if save := gone.SaveTags(); save == nil {
		t.Fatal("a session that went stayed remembered")
	}
}

func TestRemovalsStartedTogetherReportTogether(t *testing.T) {
	fake := &coretest.Fake{RemoveErr: errors.New("cleanup failed")}
	c := open(fake, local("$1", "first"), local("$2", "second"))
	first, second := c.Remove(local("$1", "first")), c.Remove(local("$2", "second"))
	firstEvent, secondEvent := first(), second()
	c.Apply(firstEvent)
	c.Apply(secondEvent)
	firstOutcome, secondOutcome := eventAs[core.RemovalFinished](t, firstEvent).Outcome, eventAs[core.RemovalFinished](t, secondEvent).Outcome
	if firstOutcome.Pending != 1 || secondOutcome.Pending != 0 {
		t.Fatalf("pending first=%d second=%d", firstOutcome.Pending, secondOutcome.Pending)
	}
	if want := []string{"first: cleanup failed", "second: cleanup failed"}; !reflect.DeepEqual(secondOutcome.Failures, want) {
		t.Fatalf("failures=%q", secondOutcome.Failures)
	}
	// A removal after the batch settled starts a new one.
	if outcome := c.Remove(local("$1", "first"))().(core.RemovalFinished).Outcome; len(outcome.Failures) != 1 {
		t.Fatalf("failures=%q", outcome.Failures)
	}
}

func TestRememberedTagsAKeyCannotTypeAreGivenAnew(t *testing.T) {
	one, two, three := local("$1", "one"), local("$2", "two"), local("$3", "three")
	saved := `{"local/$1":"\u001b]52;c;x\u0007","local/$2":"jd","local/$3":"jd"}`
	c := (&coretest.Fake{Remembered: map[string]string{core.SettingTags: saved}}).NewCore(api.SessionList{All: []api.Session{one, two, three}})
	tags := map[string]bool{}
	for _, row := range []api.Session{one, two, three} {
		tag := c.Tag(row.Ref())
		if strings.ContainsAny(tag, "\x1b\x07") || tags[tag] {
			t.Fatalf("tag %q of %s was kept or repeated", tag, row.ID)
		}
		tags[tag] = true
	}
}

// eventAs is the event a task reported, as the type the test expects.
func eventAs[T core.Event](t *testing.T, event core.Event) T {
	t.Helper()
	want, ok := event.(T)
	if !ok {
		t.Fatalf("the task reported %T", event)
	}
	return want
}

func TestRestoreAsksTheSelectedHostsDaemonAndSaysWhatItDid(t *testing.T) {
	daemon := &coretest.Fake{RestoreReport: api.RestoreReport{
		Restored: []string{"web", "api"}, Skipped: []string{"notes"},
		Started: []api.RestoreStarted{{Session: "web", Program: "claude", Agent: "a3"}},
	}}
	c := open(daemon, local("s1", "work"))
	event, ok := c.Restore("supermicro")().(core.RestoreFinished)
	if !ok || !reflect.DeepEqual(daemon.Restores, []string{"supermicro"}) || event.Failed() {
		t.Fatalf("event=%+v restores=%v", event, daemon.Restores)
	}
	for _, want := range []string{"restored web, api", "started 1", "skipped 1 already live"} {
		if !strings.Contains(event.Summary(), want) {
			t.Errorf("summary %q lacks %q", event.Summary(), want)
		}
	}
}

func TestRestoreSummaryShowsWarningsAndNothingAnEscapeSequenceCouldDo(t *testing.T) {
	daemon := &coretest.Fake{RestoreReport: api.RestoreReport{
		Restored: []string{"we\x1b[2Jb"}, Warnings: []string{"web: type \"x\": \x1b]0;owned\x07", "second"},
	}}
	event, ok := open(daemon).Restore("")().(core.RestoreFinished)
	if !ok || !event.Warned() || event.Failed() {
		t.Fatalf("event=%+v", event)
	}
	if got := event.Summary(); strings.ContainsAny(got, "\x1b\x07") || !strings.Contains(got, "2 warnings") {
		t.Fatalf("summary=%q", got)
	}
}

func TestRestoreWithNothingPinnedSaysSoInsteadOfFailing(t *testing.T) {
	daemon := &coretest.Fake{RestoreErr: &api.Error{Code: api.CodeNoSnapshot, Message: "no saved layout is pinned"}}
	c := open(daemon)
	event, ok := c.Restore("")().(core.RestoreFinished)
	if got := event.Summary(); !ok || got != "Nothing to restore: no saved layout is pinned" {
		t.Fatalf("summary=%q", got)
	}
}
