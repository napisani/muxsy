package snapshot

import (
	"log/slog"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/napisani/muxsy/internal/hook"
	"github.com/napisani/muxsy/internal/host"
	"github.com/napisani/muxsy/internal/mux"
)

var discard = slog.New(slog.DiscardHandler)

func session(id mux.SessionID, name string, attached int64) mux.Session {
	return mux.Session{ID: id, Name: name, LastAttached: time.Unix(attached, 0)}
}

func reading(sessions ...mux.Session) Reading {
	return Reading{Topology: mux.Topology{Instance: "muxtest/default", Sessions: sessions}, Categories: []string{"Active", "PR", "Parked"}}
}

func TestBuildInterpretsOneReadingForAllCallers(t *testing.T) {
	loader := NewLocalLoader(nil, discard)
	loader.SetHooks(listingHooks(func(ev hook.Table) bool {
		// SAFETY: hook.TableOf builds every session as a Table of strings.
		return !strings.HasPrefix(ev["session"].(hook.Table)["name"].(string), "_popup_")
	}))
	read := reading(session("$2", "older", 10), session("$1", "newer", 20), session("$3", "_popup_hidden", 30))
	read.Settings = map[mux.SessionID]Settings{"$1": {
		ShortID: "s1", Category: "PR", Project: "loancrate",
		PullRequest: `{"schema":1,"repository":"loancrate/loancrate","branch":"feature","found":true,"number":42,"title":"Fix cache","url":"https://example.test/42","state":"OPEN"}`,
	}}
	current, err := loader.Build(read)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(current.Categories, []string{"Active", "PR", "Parked"}) {
		t.Fatalf("categories = %#v", current.Categories)
	}
	if len(current.Visible) != 2 || len(current.All) != 3 {
		t.Fatalf("visible=%#v all=%#v", current.Visible, current.All)
	}
	first := current.Visible[0]
	if first.ID != "$1" || first.ShortID != "s1" || first.Category != "PR" || first.Instance != "muxtest/default" || first.LastAttached != "20" || first.Metadata.Project != "loancrate" || first.Metadata.PullRequest.Number != 42 {
		t.Fatalf("visible rows = %#v", current.Visible)
	}
}

func TestBuildListsEverySessionWithoutAShowPolicy(t *testing.T) {
	current, err := Build(reading(session("$1", "main", 40), session("$2", "_popup_x", 30), session("$3", "_proctmux-dev", 20)))
	if err != nil {
		t.Fatal(err)
	}
	if len(current.Visible) != 3 || len(current.All) != 3 {
		t.Fatalf("visible=%#v all=%#v", current.Visible, current.All)
	}
}

func TestBuildRejectsAnInvalidCategoryConfiguration(t *testing.T) {
	read := reading(session("$1", "main", 1))
	read.Categories = []string{"Active", "active"}
	if _, err := Build(read); err == nil {
		t.Fatal("a duplicate category was accepted")
	}
}

func TestASessionNoClientHasUsedHasNoLastAttached(t *testing.T) {
	current, err := Build(reading(mux.Session{ID: "$1", Name: "idle"}))
	if err != nil || current.All[0].LastAttached != "" {
		t.Fatalf("sessions=%#v err=%v", current.All, err)
	}
}

func TestBuildGivesLocalSessionsLocalRefs(t *testing.T) {
	current, err := Build(reading(session("$1", "main", 20)))
	if err != nil {
		t.Fatal(err)
	}
	if len(current.All) != 1 || current.Visible[0].Ref() != (host.Ref{Host: host.Local, ID: "$1"}) || current.Visible[0].Freshness != Live {
		t.Fatalf("sessions=%#v", current.All)
	}
}

func window(id mux.WindowID, index int, name string, active bool, panes ...mux.PaneID) mux.Window {
	built := mux.Window{ID: id, Index: index, Name: name, Active: active}
	for _, pane := range panes {
		built.Panes = append(built.Panes, mux.Pane{ID: pane})
	}
	return built
}

func TestBuildListsEachSessionsWindowsAndPanes(t *testing.T) {
	first := mux.Session{ID: "$1", Name: "s1", Windows: []mux.Window{window("@1", 0, "editor", false, "%1"), window("@2", 1, "build", true, "%2", "%3")}}
	second := mux.Session{ID: "$2", Name: "s2", Windows: []mux.Window{window("@3", 4, "main", true, "%4")}}
	current, err := Build(reading(first, second))
	if err != nil {
		t.Fatal(err)
	}
	if len(current.All) != 2 {
		t.Fatalf("sessions = %#v", current.All)
	}
	got := map[string][]Window{}
	for _, found := range current.All {
		got[found.ID] = found.Windows
	}
	// The panes have no rectangles, so the two of one window are an even row.
	row := mux.Layout{Horizontal: true, Percent: 50, First: &mux.Layout{Pane: "%2"}, Second: &mux.Layout{Pane: "%3"}}
	want := map[string][]Window{
		"$1": {
			{ID: "@1", Index: 0, Name: "editor", Panes: []Pane{{ID: "%1"}}, Layout: mux.Layout{Pane: "%1"}},
			{ID: "@2", Index: 1, Name: "build", Active: true, Panes: []Pane{{ID: "%2"}, {ID: "%3"}}, Layout: row},
		},
		"$2": {{ID: "@3", Index: 4, Name: "main", Active: true, Panes: []Pane{{ID: "%4"}}, Layout: mux.Layout{Pane: "%4"}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("windows = %#v, want %#v", got, want)
	}
}

// orderedSource answers its first read only after its second has finished,
// as a slow read overtaken by a later one would.
type orderedSource struct {
	calls          atomic.Int32
	secondFinished chan struct{}
}

func (s *orderedSource) Read() (Reading, error) {
	if s.calls.Add(1) == 1 {
		<-s.secondFinished
		return reading(mux.Session{ID: "$1", Name: "removed since"}), nil
	}
	defer close(s.secondFinished)
	return reading(mux.Session{ID: "$2", Name: "current"}), nil
}

func TestAnOvertakenLoadKeepsTheNewerRows(t *testing.T) {
	source := &orderedSource{secondFinished: make(chan struct{})}
	loader := NewLocalLoader(source, slog.New(slog.DiscardHandler))
	older := make(chan Snapshot, 1)
	go func() {
		current, _ := loader.Load()
		older <- current
	}()
	for source.calls.Load() == 0 {
		time.Sleep(time.Millisecond)
	}
	if current, err := loader.Load(); err != nil || len(current.All) != 1 || current.All[0].Name != "current" {
		t.Fatalf("newer load=%v err=%v", current.All, err)
	}
	if current := <-older; len(current.All) != 1 || current.All[0].Name != "current" {
		t.Fatalf("the overtaken load published its rows: %v", current.All)
	}
}

// listingHooks answers session.listing for each payload: false hides it.
type listingHooks func(ev hook.Table) bool

func (h listingHooks) Fire(spec hook.Spec, payloads []hook.Table) []hook.Result {
	results := make([]hook.Result, len(payloads))
	for index, payload := range payloads {
		if spec.Name == Listing.Name && !h(payload) {
			results[index].Veto = "hidden"
		}
	}
	return results
}
