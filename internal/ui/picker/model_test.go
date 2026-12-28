package picker

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/facets/facetstest"
	"github.com/napisani/muxsy/internal/ui/picker/core"
	"github.com/napisani/muxsy/internal/ui/picker/core/coretest"
	"github.com/napisani/muxsy/internal/ui/picker/sortorder"
)

type Row = api.Session

// fakeActions stands in for everything the core reaches outside itself.
type fakeActions = coretest.Fake

func local(id string) api.SessionRef { return api.SessionRef{Host: api.LocalHost, ID: id} }

// defaultCategories are what the daemon lists when init.lua sets none.
var defaultCategories = []string{"Active", "PR", "Parked"}

func newModel(rows []Row, fake *fakeActions) Model {
	return newModelWithCategories(rows, defaultCategories, fake)
}

func newModelWithCategories(rows []Row, categories []string, fake *fakeActions) Model {
	return newModelWithSort(rows, categories, sortorder.Recency, fake)
}

func newModelWithSort(rows []Row, categories []string, order sortorder.Order, fake *fakeActions) Model {
	fake.Remembered = map[string]string{core.SettingSort: string(order)}
	return newModelFromSnapshot(api.SessionList{All: rows, Categories: categories}, fake)
}

// newModelWithAgents shows rows with agents running in their panes.
func newModelWithAgents(rows []Row, agents []api.Agent, fake *fakeActions) Model {
	return newModelFromSnapshot(api.SessionList{All: rows, Categories: defaultCategories, Agents: agents}, fake)
}

// withAgent adds a pane to row with an agent of state in it.
func withAgent(row Row, pane string, state api.AgentState, outcome api.AgentOutcome) (Row, api.Agent) {
	row.Windows = append(row.Windows, api.Window{ID: "@" + pane, Panes: []api.Pane{{ID: pane}}})
	return row, api.Agent{ID: "a" + pane, Pane: pane, State: state, Outcome: outcome}
}

// newModelFromSnapshot hides the preview unless fake remembers otherwise, so
// a test sees only the commands it is about. It is in normal mode, where the
// commands are; a test of the filter presses / first.
func newModelFromSnapshot(current api.SessionList, fake *fakeActions) Model {
	if fake.Remembered == nil {
		fake.Remembered = map[string]string{}
	}
	if _, set := fake.Remembered[core.SettingPreview]; !set {
		fake.Remembered[core.SettingPreview] = "off"
	}
	if fake.Rows == nil {
		fake.Rows = current.All
	}
	model := New(fake.NewCore(facetstest.List(current)))
	// A command a test runs waits out its timer; a message's is cut short.
	model.footerLife = time.Millisecond
	model.core.TypeFilter(false)
	return model
}

// plain is a view without its escape sequences, as a person reads it.
func plain(content string) string { return ansi.Strip(content) }

// removeSelected asks to remove the selected session and confirms, as a
// person pressing Ctrl-X twice does.
func removeSelected(t *testing.T, model Model) (tea.Model, tea.Cmd) {
	t.Helper()
	updated, cmd := model.Update(key("x"))
	if _, pending := asModel(t, updated).core.Pending(); cmd != nil || !pending {
		return updated, cmd
	}
	return asModel(t, updated).Update(key("x"))
}

func key(text string) tea.KeyPressMsg {
	return tea.KeyPressMsg(tea.Key{Code: []rune(text)[0], Text: text})
}
func special(code rune) tea.KeyPressMsg { return tea.KeyPressMsg(tea.Key{Code: code}) }
func ctrl(code rune) tea.KeyPressMsg    { return tea.KeyPressMsg(tea.Key{Code: code, Mod: tea.ModCtrl}) }

func TestTypingFiltersAndArrowsMoveSelection(t *testing.T) {
	model := newModel([]Row{{Host: api.LocalHost, ID: "$1", Name: "alpha"}, {Host: api.LocalHost, ID: "$2", Name: "beta"}}, &fakeActions{})
	updated, _ := model.Update(key("/"))
	updated, lookup := asModel(t, updated).Update(key("b"))
	model = asModel(t, updated)
	if model.query != "b" || model.selected.Ref.ID != "$2" {
		t.Fatalf("query=%q selected=%q", model.query, model.selected.Ref.ID)
	}
	if lookup == nil {
		t.Fatal("filtering to beta did not start its metadata lookup")
	}
	finished, ok := lookup().(core.EnrichFinished)
	if !ok || finished.Ref != local("$2") {
		t.Fatalf("lookup result=%+v, want beta", finished)
	}
	updated, lookup = model.Update(special(tea.KeyBackspace))
	model = asModel(t, updated)
	if lookup == nil {
		t.Fatal("clearing the filter did not start the reselected session's metadata lookup")
	}
	updated, _ = model.Update(special(tea.KeyDown))
	model = asModel(t, updated)
	if model.selected.Ref.ID != "$2" {
		t.Fatalf("selected=%q, want $2", model.selected.Ref.ID)
	}
}

func TestCtrlSCyclesSortPersistsAndPreservesSelection(t *testing.T) {
	actions := &fakeActions{}
	model := newModel([]Row{
		{Host: api.LocalHost, ID: "$3", Name: "three", Metadata: api.Metadata{Branch: "charlie", PullRequest: api.PullRequest{Number: 30}}},
		{Host: "peer", ID: "$3", Name: "one", Metadata: api.Metadata{Branch: "alpha", PullRequest: api.PullRequest{Number: 10}}},
	}, actions)
	for _, want := range []sortorder.Order{sortorder.Branch, sortorder.PRNumber, sortorder.Recency} {
		updated, persist := model.Update(key("s"))
		model = asModel(t, updated)
		if persist == nil || model.core.SortOrder() != want || model.selected.Ref != (api.SessionRef{Host: api.LocalHost, ID: "$3"}) {
			t.Fatalf("sort=%q selected=%q persist=%v", model.core.SortOrder(), model.selected.Ref.ID, persist)
		}
		updated, _ = model.Update(persist())
		model = asModel(t, updated)
	}
	if got := actions.Writes(core.SettingSort); !reflect.DeepEqual(got, []string{string(sortorder.Branch), string(sortorder.PRNumber), string(sortorder.Recency)}) {
		t.Fatalf("persisted=%#v", got)
	}
}

func TestSortPersistenceFailureDoesNotRevertActiveSort(t *testing.T) {
	actions := &fakeActions{RememberErr: errors.New("daemon failed")}
	model := newModel([]Row{{Host: api.LocalHost, ID: "$1", Name: "one"}}, actions)
	updated, persist := model.Update(key("s"))
	model = asModel(t, updated)
	updated, _ = model.Update(persist())
	model = asModel(t, updated)
	if model.core.SortOrder() != sortorder.Branch || model.footerTone != footerError || !strings.Contains(model.footer, "Could not remember the sort") {
		t.Fatalf("sort=%q footer=%q tone=%d", model.core.SortOrder(), model.footer, model.footerTone)
	}
}

func TestQueryChangesResetSelectionToFirstMatch(t *testing.T) {
	model := newModel([]Row{{Host: api.LocalHost, ID: "$1", Name: "alpha"}, {Host: api.LocalHost, ID: "$2", Name: "beta"}, {Host: api.LocalHost, ID: "$3", Name: "gamma"}}, &fakeActions{})
	for range 2 {
		updated, _ := model.Update(special(tea.KeyDown))
		model = asModel(t, updated)
	}
	updated, _ := model.Update(key("/"))
	updated, _ = asModel(t, updated).Update(key("a"))
	model = asModel(t, updated)
	if model.selected.Ref.ID != "$1" || model.cursor != 0 {
		t.Fatalf("after typing selected=%q cursor=%d, want $1 at top", model.selected.Ref.ID, model.cursor)
	}

	updated, _ = model.Update(special(tea.KeyDown))
	model = asModel(t, updated)
	updated, _ = model.Update(special(tea.KeyBackspace))
	model = asModel(t, updated)
	if model.selected.Ref.ID != "$1" || model.cursor != 0 {
		t.Fatalf("after backspace selected=%q cursor=%d, want $1 at top", model.selected.Ref.ID, model.cursor)
	}
}

func TestLazyMetadataLookupUpdatesProjectPRAndHeaderOnce(t *testing.T) {
	actions := &fakeActions{LookupResult: api.Metadata{Project: "loancrate", PullRequest: api.PullRequest{Found: true, Number: 42, Title: "Fix cache", URL: "https://example.test/42"}}}
	model := newModel([]Row{{Host: api.LocalHost, ID: "$1", Name: "feature"}}, actions)
	lookup := model.Init()
	if lookup == nil {
		t.Fatal("Init() lookup = nil")
	}
	updated, _ := model.Update(lookup())
	model = asModel(t, updated)
	if len(actions.LookupForces) != 1 || actions.LookupForces[0] || model.core.Rows()[0].Metadata.Project != "loancrate" || model.core.Rows()[0].Metadata.PullRequest.Number != 42 {
		t.Fatalf("forces=%#v row=%#v", actions.LookupForces, model.core.Rows()[0])
	}
	if content := model.View().Content; !strings.Contains(content, "Fix cache") {
		t.Fatalf("header missing PR title:\n%s", content)
	}
	if command := model.lookupSelected(); command != nil {
		t.Fatal("metadata looked up twice in one picker launch")
	}
}

func TestMetadataFailureShowsNonBlockingWarning(t *testing.T) {
	stale := api.Metadata{
		Project:     "loancrate",
		PullRequest: api.PullRequest{Found: true, Number: 42, Title: "Cached PR"},
	}
	actions := &fakeActions{LookupResult: stale, LookupErr: errors.New("github offline")}
	model := newModel([]Row{{Host: api.LocalHost, ID: "$1", Name: "feature"}, {Host: api.LocalHost, ID: "$2", Name: "other"}}, actions)
	updated, _ := model.Update(model.Init()())
	model = asModel(t, updated)
	if model.footer != "Project and PR lookups are unavailable; the picker still works" || model.footerTone != footerWarning {
		t.Fatalf("footer=%q tone=%d", model.footer, model.footerTone)
	}
	if model.core.Rows()[0].Metadata.PullRequest.Number != 42 {
		t.Fatalf("stale metadata was discarded: %#v", model.core.Rows()[0].Metadata)
	}

	actions.LookupErr = nil
	updated, lookup := model.Update(special(tea.KeyDown))
	model = asModel(t, updated)
	if model.selected.Ref.ID != "$2" || lookup == nil {
		t.Fatalf("picker stopped navigating: selected=%q lookup=%v", model.selected.Ref.ID, lookup)
	}
	updated, _ = model.Update(lookup())
	model = asModel(t, updated)
	if model.footer != "" || model.footerTone != footerNormal {
		t.Fatalf("recovery did not clear warning: footer=%q tone=%d", model.footer, model.footerTone)
	}
}

func TestMetadataWarningDoesNotReplaceRemovalProgress(t *testing.T) {
	model := newModel([]Row{{Host: api.LocalHost, ID: "$1", Name: "feature"}}, &fakeActions{})
	model.core.Remove(model.core.Rows()[0])
	model.setRemovalFooter(1)
	updated, _ := model.Update(core.EnrichFinished{Ref: local("$1"), Result: api.SessionEnrichResult{Lookups: []api.Lookup{{Name: coretest.LookupName, State: api.LookupFailed, Error: "github offline"}}}})
	model = asModel(t, updated)
	if model.footer != "Removing 1 session…" || model.footerTone != footerProgress {
		t.Fatalf("footer=%q tone=%d", model.footer, model.footerTone)
	}
}

func TestMForcesMetadataRefreshAndClearsAbsentPR(t *testing.T) {
	actions := &fakeActions{LookupResult: api.Metadata{Project: "loancrate"}}
	model := newModel([]Row{{Host: api.LocalHost, ID: "$1", Name: "feature", Metadata: api.Metadata{Project: "loancrate", PullRequest: api.PullRequest{Found: true, Number: 42, Title: "Old PR"}}}}, actions)
	model.core.Apply(core.EnrichFinished{Ref: local("$1"), Result: api.SessionEnrichResult{Lookups: []api.Lookup{{Name: coretest.LookupName, State: api.LookupPresent}}}})
	updated, refresh := model.Update(key("M"))
	model = asModel(t, updated)
	if refresh == nil || model.footer != "Refreshing metadata for all sessions…" {
		t.Fatalf("footer=%q cmd=%v", model.footer, refresh)
	}
	updated, _ = model.Update(refresh())
	model = asModel(t, updated)
	if len(actions.LookupForces) != 1 || !actions.LookupForces[0] || model.core.Rows()[0].Metadata.PullRequest.Number != 0 || model.footer != "Project and PR refreshed" {
		t.Fatalf("forces=%#v row=%#v footer=%q", actions.LookupForces, model.core.Rows()[0], model.footer)
	}
}

func TestMRefreshesEverySessionOnceWhileFiltered(t *testing.T) {
	actions := &fakeActions{LookupResult: api.Metadata{Project: "app"}}
	model := newModel([]Row{
		{Host: api.LocalHost, ID: "$1", Name: "one"},
		{Host: "desk", ID: "$1", Name: "two", Category: "PR"},
		{Host: api.LocalHost, ID: "$3", Name: "three"},
	}, actions)
	model.query = "one"
	model.selectFirst()
	older := model.core.Enrich(model.core.Rows()[0], false)()
	updated, cmd := model.Update(key("M"))
	model = asModel(t, updated)
	updated, duplicate := model.Update(key("M"))
	model = asModel(t, updated)
	if duplicate != nil {
		t.Fatal("started an overlapping refresh")
	}
	for cmd != nil {
		updated, cmd = model.Update(cmd())
		model = asModel(t, updated)
	}
	if model.core.Apply(older) {
		t.Fatal("accepted a lazy lookup that preceded the refresh")
	}
	if !slices.Equal(actions.LookupForces, []bool{false, true, true, true}) {
		t.Fatalf("lookups: %v", actions.LookupForces)
	}
	for _, row := range model.core.Rows() {
		if row.Metadata.Project != "app" {
			t.Fatalf("missed %v", row.Ref())
		}
	}
}

func TestConfiguredCategoryScopesCycleMutuallyExclusively(t *testing.T) {
	model := newModelWithCategories([]Row{
		{Host: api.LocalHost, ID: "$1", Name: "active"},
		{Host: api.LocalHost, ID: "$2", Name: "pr", Category: "PR"},
		{Host: api.LocalHost, ID: "$3", Name: "parked", Category: "parked"},
		{Host: api.LocalHost, ID: "$4", Name: "old category", Category: "retired"},
	}, []string{"Active", "PR", "Parked"}, &fakeActions{})
	if rows := model.visibleRows(); len(rows) != 1 || rows[0].ID != "$1" {
		t.Fatalf("active rows = %#v", rows)
	}
	updated, _ := model.Update(ctrl('n'))
	model = asModel(t, updated)
	if model.core.ActiveCategory() != "PR" || len(model.visibleRows()) != 1 || model.selected.Ref.ID != "$2" {
		t.Fatalf("after ctrl-n category=%q rows=%#v selected=%q", model.core.ActiveCategory(), model.visibleRows(), model.selected.Ref.ID)
	}
	updated, _ = model.Update(ctrl('n'))
	model = asModel(t, updated)
	if model.core.ActiveCategory() != "Parked" || len(model.visibleRows()) != 1 || model.selected.Ref.ID != "$3" {
		t.Fatalf("after second ctrl-n category=%q rows=%#v selected=%q", model.core.ActiveCategory(), model.visibleRows(), model.selected.Ref.ID)
	}
	updated, _ = model.Update(ctrl('p'))
	model = asModel(t, updated)
	if model.core.ActiveCategory() != "PR" || model.selected.Ref.ID != "$2" {
		t.Fatalf("after ctrl-p category=%q selected=%q", model.core.ActiveCategory(), model.selected.Ref.ID)
	}

	updated, _ = model.Update(ctrl('h'))
	model = asModel(t, updated)
	if model.core.ActiveCategory() != "Active" || model.selected.Ref.ID != "$1" {
		t.Fatalf("after ctrl-h category=%q selected=%q", model.core.ActiveCategory(), model.selected.Ref.ID)
	}
	updated, _ = model.Update(ctrl('l'))
	model = asModel(t, updated)
	if model.core.ActiveCategory() != "PR" || model.selected.Ref.ID != "$2" {
		t.Fatalf("after ctrl-l category=%q selected=%q", model.core.ActiveCategory(), model.selected.Ref.ID)
	}
	updated, _ = model.Update(special(tea.KeyRight))
	model = asModel(t, updated)
	if model.core.ActiveCategory() != "Parked" || model.selected.Ref.ID != "$3" {
		t.Fatalf("after right category=%q selected=%q", model.core.ActiveCategory(), model.selected.Ref.ID)
	}
	updated, _ = model.Update(special(tea.KeyLeft))
	model = asModel(t, updated)
	if model.core.ActiveCategory() != "PR" || model.selected.Ref.ID != "$2" {
		t.Fatalf("after left category=%q selected=%q", model.core.ActiveCategory(), model.selected.Ref.ID)
	}
}

func TestCategoryChooserOnlyAssignsConfiguredCategories(t *testing.T) {
	actions := &fakeActions{Rows: []Row{{Host: api.LocalHost, ID: "$1", Name: "target", Category: "Parked"}}}
	model := newModelWithCategories([]Row{{Host: api.LocalHost, ID: "$1", Name: "target"}}, []string{"Active", "PR", "Parked"}, actions)
	updated, _ := model.Update(key("m"))
	model = asModel(t, updated)
	if choice, open := model.core.Choice(); !open || choice.Session.ID != "$1" || choice.Index != 0 {
		t.Fatalf("chooser = %+v open=%v", choice, open)
	}
	// The chooser sits at the top, under the tabs, in place of the filter.
	if second := strings.Split(plain(model.View().Content), "\n")[1]; !strings.Contains(second, "Move target to") {
		t.Fatalf("the chooser is not the second line, which reads %q", second)
	}
	updated, _ = model.Update(key("l"))
	model = asModel(t, updated)
	if choice, _ := model.core.Choice(); choice.Index != 1 {
		t.Fatalf("category choice = %d, want PR", choice.Index)
	}
	updated, _ = model.Update(special(tea.KeyLeft))
	model = asModel(t, updated)
	if choice, _ := model.core.Choice(); choice.Index != 0 {
		t.Fatalf("left-arrow category choice = %d, want Active", choice.Index)
	}
	updated, _ = model.Update(special(tea.KeyRight))
	model = asModel(t, updated)
	if choice, _ := model.core.Choice(); choice.Index != 1 {
		t.Fatalf("right-arrow category choice = %d, want PR", choice.Index)
	}
	updated, moveCategory := model.Update(special(tea.KeyEnter))
	model = asModel(t, updated)
	if !model.core.Busy() || moveCategory == nil || model.footer != "Moving category…" {
		t.Fatalf("busy=%v cmd=%v footer=%q", model.core.Busy(), moveCategory, model.footer)
	}
	updated, _ = model.Update(moveCategory())
	model = asModel(t, updated)
	if actions.CategoryID != "$1" || actions.Category != "PR" || actions.Reloads != 1 {
		t.Fatalf("set category=%q %q reloads=%d", actions.CategoryID, actions.Category, actions.Reloads)
	}
	if model.core.Busy() || model.footer != "Moved to PR" || model.core.ActiveCategory() != "Active" {
		t.Fatalf("after move busy=%v footer=%q category=%q", model.core.Busy(), model.footer, model.core.ActiveCategory())
	}
	if model.core.Rows()[0].Category != "Parked" {
		t.Fatalf("rows were not reloaded: %#v", model.core.Rows())
	}
}

func TestSwitchBlocksConflictingActionsUntilCompletion(t *testing.T) {
	actions := &fakeActions{}
	model := newModel([]Row{{Host: api.LocalHost, ID: "$1", Name: "target"}}, actions)
	updated, switchCmd := model.Update(special(tea.KeyEnter))
	model = asModel(t, updated)
	if !model.core.Busy() || switchCmd == nil {
		t.Fatalf("busy=%v cmd=%v", model.core.Busy(), switchCmd)
	}

	for _, msg := range []tea.KeyPressMsg{special(tea.KeyEscape), ctrl('c'), special(tea.KeyEnter), key("x"), ctrl('h'), ctrl('l'), special(tea.KeyLeft), special(tea.KeyRight)} {
		updated, blocked := model.Update(msg)
		model = asModel(t, updated)
		if blocked != nil || !model.core.Busy() {
			t.Fatalf("key %q was not blocked during switch", msg.String())
		}
	}
	if actions.Removed != "" {
		t.Fatalf("removal started during switch: %q", actions.Removed)
	}

	updated, quit := model.Update(switchCmd())
	model = asModel(t, updated)
	if quit == nil || actions.LastSwitch().ID != "$1" {
		t.Fatalf("switch completion: cmd=%v switched=%v", quit, actions.LastSwitch())
	}
}

func TestStaleSwitchCompletionCannotQuitDuringRemoval(t *testing.T) {
	model := newModel([]Row{{Host: api.LocalHost, ID: "$1", Name: "target"}}, &fakeActions{})
	updated, _ := removeSelected(t, model)
	model = asModel(t, updated)

	updated, cmd := model.Update(core.SwitchFinished{Ref: local("$1")})
	model = asModel(t, updated)
	if cmd != nil || len(model.core.Removing()) == 0 || model.core.Busy() {
		t.Fatalf("stale switch changed removal: busy=%v removals=%#v cmd=%v", model.core.Busy(), model.core.Removing(), cmd)
	}
}

func TestRemovalsRunIndependentlyWhileExitRemainsBlocked(t *testing.T) {
	actions := &fakeActions{}
	model := newModel([]Row{{Host: api.LocalHost, ID: "$1", Name: "first"}, {Host: api.LocalHost, ID: "$2", Name: "second"}}, actions)
	updated, first := removeSelected(t, model)
	model = asModel(t, updated)
	if first == nil || len(model.core.Removing()) != 1 || len(model.core.Removing()) == 0 {
		t.Fatalf("first removal state = %#v cmd=%v", model.core.Removing(), first)
	}
	for _, msg := range []tea.KeyPressMsg{special(tea.KeyEscape), ctrl('c'), special(tea.KeyEnter)} {
		_, blocked := model.Update(msg)
		if blocked != nil {
			t.Fatalf("key %q produced command during removal", msg.String())
		}
	}
	updated, _ = model.Update(special(tea.KeyDown))
	model = asModel(t, updated)
	updated, second := removeSelected(t, model)
	model = asModel(t, updated)
	if second == nil || len(model.core.Removing()) != 2 || model.core.Busy() {
		t.Fatalf("second removal was blocked: busy=%v removals=%#v cmd=%v", model.core.Busy(), model.core.Removing(), second)
	}

	updated, _ = model.Update(first())
	model = asModel(t, updated)
	if len(model.core.Removing()) != 1 {
		t.Fatalf("first outcome cleared every removal: %#v", model.core.Removing())
	}
	updated, _ = model.Update(second())
	model = asModel(t, updated)
	if len(model.core.Removing()) > 0 || model.footer != "Removed" {
		t.Fatalf("removals did not settle: %#v footer=%q", model.core.Removing(), model.footer)
	}
}

func TestRemovalCommandsCanExecuteConcurrently(t *testing.T) {
	actions := &fakeActions{RemoveStarted: make(chan string, 2), RemoveRelease: make(chan struct{})}
	model := newModel([]Row{{Host: api.LocalHost, ID: "$1", Name: "first"}, {Host: api.LocalHost, ID: "$2", Name: "second"}}, actions)
	updated, first := removeSelected(t, model)
	model = asModel(t, updated)
	updated, _ = model.Update(special(tea.KeyDown))
	model = asModel(t, updated)
	updated, second := removeSelected(t, model)
	model = asModel(t, updated)

	completed := make(chan tea.Msg, 2)
	go func() { completed <- first() }()
	go func() { completed <- second() }()
	for range 2 {
		select {
		case <-actions.RemoveStarted:
		case <-time.After(time.Second):
			t.Fatal("a removal command was serialized behind another")
		}
	}
	close(actions.RemoveRelease)
	for range 2 {
		<-completed
	}
}

func TestRemovalOutcomeUnlocksAndSurfacesAggregateFailure(t *testing.T) {
	actions := &fakeActions{Rows: []Row{{Host: api.LocalHost, ID: "$1", Name: "target"}}, RemoveErr: errors.New("failed")}
	model := newModel(actions.Rows, actions)
	updated, cmd := removeSelected(t, model)
	model = asModel(t, updated)
	updated, _ = model.Update(cmd())
	model = asModel(t, updated)
	if model.core.Busy() || model.footer != "Could not remove: target: failed" {
		t.Fatalf("busy=%v footer=%q", model.core.Busy(), model.footer)
	}
}

func TestMovingCategoryPersistsTheActiveTab(t *testing.T) {
	actions := &fakeActions{}
	model := newModelWithCategories([]Row{{Host: api.LocalHost, ID: "$1", Name: "one"}}, []string{"Active", "PR", "Parked"}, actions)
	for _, step := range []struct {
		key  tea.KeyPressMsg
		want string
	}{{ctrl('l'), "PR"}, {special(tea.KeyRight), "Parked"}, {ctrl('p'), "PR"}, {ctrl('h'), "Active"}} {
		updated, persist := model.Update(step.key)
		model = asModel(t, updated)
		if persist == nil || model.core.ActiveCategory() != step.want {
			t.Fatalf("category=%q want=%q persist=%v", model.core.ActiveCategory(), step.want, persist)
		}
		updated, _ = model.Update(persist())
		model = asModel(t, updated)
	}
	if want, got := []string{"PR", "Parked", "PR", "Active"}, actions.Writes(core.SettingCategory); !reflect.DeepEqual(got, want) {
		t.Fatalf("persisted=%#v want=%#v", got, want)
	}
}

func TestActiveCategoryPersistenceFailureKeepsTheTab(t *testing.T) {
	actions := &fakeActions{RememberErr: errors.New("daemon failed")}
	model := newModel([]Row{{Host: api.LocalHost, ID: "$1", Name: "one"}}, actions)
	updated, persist := model.Update(ctrl('n'))
	model = asModel(t, updated)
	updated, _ = model.Update(persist())
	model = asModel(t, updated)
	if model.core.ActiveCategory() != "PR" || model.footerTone != footerError || !strings.Contains(model.footer, "Could not remember the category") {
		t.Fatalf("category=%q footer=%q tone=%d", model.core.ActiveCategory(), model.footer, model.footerTone)
	}
}

func TestNewFromSnapshotOpensOnTheRememberedTab(t *testing.T) {
	rows := []Row{
		{Host: api.LocalHost, ID: "$1", Name: "active"},
		{Host: api.LocalHost, ID: "$2", Name: "parked", Category: "Parked"},
	}
	for _, test := range []struct {
		name, remembered, wantCategory, wantSelected string
	}{
		{"remembered", "Parked", "Parked", "$2"},
		{"case-insensitive", "parked", "Parked", "$2"},
		{"removed category", "Retired", "Active", "$1"},
		{"never set", "", "Active", "$1"},
	} {
		t.Run(test.name, func(t *testing.T) {
			model := newModelFromSnapshot(api.SessionList{All: rows, Categories: []string{"Active", "PR", "Parked"}},
				&fakeActions{Remembered: map[string]string{core.SettingCategory: test.remembered}})
			if model.core.ActiveCategory() != test.wantCategory || model.selected.Ref.ID != test.wantSelected {
				t.Fatalf("category=%q selected=%q", model.core.ActiveCategory(), model.selected.Ref.ID)
			}
		})
	}
}

func TestReboundKeysDispatchByActionAndDriveTheHelpLine(t *testing.T) {
	actions := &fakeActions{}
	model := newModel([]Row{{Host: api.LocalHost, ID: "$1", Name: "target"}}, actions).WithKeymap(core.Keymap{
		core.ModeNormal: {
			{Key: "ctrl+q", Action: core.SessionRemove},
			{Key: "ctrl+d", Action: core.PickerClose},
		},
		core.ModeConfirm: {{Key: "y", Action: core.ConfirmRemove}},
	})
	if content := plain(model.View().Content); !strings.Contains(content, "^q remove") || strings.Contains(content, "^x") {
		t.Fatalf("the key line does not follow the keymap:\n%s", content)
	}
	updated, cmd := model.Update(key("x"))
	model = asModel(t, updated)
	if cmd != nil || actions.Removed != "" || model.core.Mode() == core.ModeConfirm {
		t.Fatalf("default key still removes: removed=%q cmd=%v", actions.Removed, cmd)
	}
	updated, _ = model.Update(ctrl('q'))
	model = asModel(t, updated)
	if content := plain(model.View().Content); !strings.Contains(content, "Remove target?") || !strings.Contains(content, "y remove") {
		t.Fatalf("the rebound key did not ask:\n%s", content)
	}
	updated, cmd = model.Update(key("y"))
	model = asModel(t, updated)
	if cmd == nil || len(model.core.Removing()) == 0 {
		t.Fatalf("rebound key did not remove: cmd=%v", cmd)
	}
	if cmd(); actions.Removed != "$1" {
		t.Fatalf("removed=%q", actions.Removed)
	}
}

// The key line keeps the keys that matter most, and the help key, at any
// width; what does not apply to the row is left out.
func TestTheKeyLineFitsTheWidthInPriorityOrder(t *testing.T) {
	model := newModel([]Row{{Host: api.LocalHost, ID: "$1", Name: "main"}}, &fakeActions{})
	for _, test := range []struct {
		width int
		want  string
	}{
		{120, "⏎ switch  / filter  c new  v preview  x remove"},
		{40, "⏎ switch  / filter  c new"},
	} {
		model.width = test.width
		lines := strings.Split(plain(model.View().Content), "\n")
		keyLine := lines[len(lines)-1]
		if !strings.HasPrefix(keyLine, test.want) || !strings.HasSuffix(keyLine, "? keys") || strings.Contains(keyLine, "reply") || len([]rune(keyLine)) > test.width {
			t.Errorf("at %d: %q", test.width, keyLine)
		}
	}
}

func TestUpdatesReplaceTheRowsAndKeepWaiting(t *testing.T) {
	updates := make(chan core.Event, 1)
	updates <- core.SnapshotChanged{Current: api.SessionList{All: []Row{
		{Host: api.LocalHost, ID: "$1", Name: "alpha"}, {Host: api.LocalHost, ID: "$2", Name: "beta"},
	}}}
	waited := 0
	model := newModel([]Row{{Host: api.LocalHost, ID: "$1", Name: "alpha"}}, &fakeActions{}).
		WithUpdates(func() core.Event {
			waited++
			select {
			case event := <-updates:
				return event
			default:
				return nil
			}
		})
	var current tea.Model = model
	if message := model.awaitUpdate()(); message != nil {
		var next tea.Cmd
		current, next = current.Update(message)
		if next == nil {
			t.Fatal("the picker stopped waiting for updates")
		}
	}
	if rows := asModel(t, current).visibleRows(); len(rows) != 2 || rows[1].Name != "beta" {
		t.Fatalf("rows=%v", rows)
	}
	if waited != 1 {
		t.Fatalf("waited %d times", waited)
	}
}

func TestAPausedStreamIsShownUntilItResumes(t *testing.T) {
	rows := api.SessionList{All: []Row{{Host: api.LocalHost, ID: "$1", Name: "alpha"}}}
	var current tea.Model = newModel(rows.Visible(), &fakeActions{})
	current, _ = current.Update(core.SnapshotChanged{Current: rows, Problem: "live updates paused: no daemon"})
	if footer := asModel(t, current).footer; !strings.Contains(footer, "live updates paused") {
		t.Fatalf("footer=%q", footer)
	}
	current, _ = current.Update(core.SnapshotChanged{Current: rows})
	if footer := asModel(t, current).footer; footer != "Live updates resumed" {
		t.Fatalf("footer=%q", footer)
	}
}

// asModel is the model Update returned, which is always a Model.
func asModel(t *testing.T, updated tea.Model) Model {
	t.Helper()
	model, ok := updated.(Model)
	if !ok {
		t.Fatalf("Update returned %T, not a Model", updated)
	}
	return model
}

// The picker opens typing into the filter; Esc leaves it for single-key
// commands, keeping it, and / goes back.
func TestEscLeavesTheFilterForCommandsAndSlashReturns(t *testing.T) {
	model := newModel([]Row{
		{Host: api.LocalHost, ID: "$1", Name: "alpha"}, {Host: api.LocalHost, ID: "$2", Name: "beta"},
		{Host: api.LocalHost, ID: "$3", Name: "gamma"}, {Host: api.LocalHost, ID: "$4", Name: "parked", Category: "Parked"},
	}, &fakeActions{})
	model.core.TypeFilter(true)
	model.width, model.height = 80, 20
	model, _ = keys(t, model, key("a"))
	if model.query != "a" || model.core.Mode() != core.ModeInsert {
		t.Fatalf("typing: query=%q mode=%s", model.query, model.core.Mode())
	}
	model, cmd := keys(t, model, special(tea.KeyEscape))
	if cmd != nil || model.core.Mode() != core.ModeNormal || model.query != "a" || !strings.Contains(plain(model.View().Content), "NORMAL  / a") {
		t.Fatalf("esc: mode=%s query=%q quit=%v", model.core.Mode(), model.query, cmd != nil)
	}
	model, cmd = keys(t, model, special(tea.KeyEscape), key("y"))
	if cmd != nil || model.query != "a" || model.core.Mode() != core.ModeNormal {
		t.Fatalf("esc and a letter in normal mode: query=%q mode=%s", model.query, model.core.Mode())
	}
	model, _ = keys(t, model, key("G"))
	last := model.selected.Ref.ID
	model, _ = keys(t, model, key("g"))
	if last != "$3" || model.selected.Ref.ID != "$1" {
		t.Fatalf("G then g selected %q then %q", last, model.selected.Ref.ID)
	}
	model, _ = keys(t, model, key("/"), special(tea.KeyBackspace), key("n"), special(tea.KeyEscape), key("n"))
	if model.query != "n" || model.core.ActiveCategory() != "PR" {
		t.Fatalf("/ then n: query=%q category=%q", model.query, model.core.ActiveCategory())
	}
	model, _ = keys(t, model, key("p"))
	if model.core.ActiveCategory() != "Active" {
		t.Fatalf("p: category=%q", model.core.ActiveCategory())
	}
	if _, cmd = keys(t, model, key("q")); cmd == nil {
		t.Fatal("q did not close the picker")
	}
}

// tmux merges an Esc and a key typed just after it into one alt key; that is
// still Esc, then the key.
func TestAnEscMergedWithTheNextKeyIsBoth(t *testing.T) {
	model := newModel([]Row{{Host: api.LocalHost, ID: "$1", Name: "alpha"}, {Host: api.LocalHost, ID: "$2", Name: "beta"}}, &fakeActions{})
	model.core.TypeFilter(true)
	model, _ = keys(t, model, tea.KeyPressMsg(tea.Key{Code: 'x', Mod: tea.ModAlt}))
	if model.query != "" || model.core.Mode() != core.ModeConfirm {
		t.Fatalf("alt+x in the filter: query=%q mode=%s", model.query, model.core.Mode())
	}
	model, _ = keys(t, model, special(tea.KeyEscape), tea.KeyPressMsg(tea.Key{Code: 'g', ShiftedCode: 'G', Mod: tea.ModAlt | tea.ModShift}))
	if model.selected.Ref.ID != "$2" {
		t.Fatalf("alt+shift+g in normal mode selected %q", model.selected.Ref.ID)
	}
}
