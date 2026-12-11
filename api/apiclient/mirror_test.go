package apiclient

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/napisani/muxsy/api"
)

func TestAMirrorKeepsEachHostsRowsStateAndAgentsApart(t *testing.T) {
	mirror := NewMirror(api.SessionList{All: []api.Session{{Host: "local", ShortID: "s1", Name: "web"}}}, 1)
	mirror.Apply(api.Event{Seq: 2, Type: api.EventSessionAdded, Relayed: true, Session: &api.Session{Host: "beta", ShortID: "s1", Name: "db"}})
	mirror.Apply(api.Event{Seq: 3, Type: api.EventHostChanged, Relayed: true, List: &api.SessionList{
		HostStates: []api.HostState{{Name: "beta", Freshness: api.Live}},
		Agents:     []api.Agent{{ID: "a1", Host: "beta", Kind: "codex"}},
	}})
	mirror.Apply(api.Event{Seq: 4, Type: api.EventListChanged, List: &api.SessionList{Agents: []api.Agent{{ID: "a1", Kind: "claude"}}}})
	list := mirror.List()
	if len(list.All) != 2 || len(list.HostStates) != 1 || len(list.Agents) != 2 {
		t.Fatalf("list=%+v", list)
	}
	mirror.Apply(api.Event{Seq: 5, Type: api.EventHostChanged, Relayed: true, List: &api.SessionList{
		HostStates: []api.HostState{{Name: "beta", Freshness: api.Stale, Err: "gone"}},
	}})
	list = mirror.List()
	for _, session := range list.All {
		if session.Host == "beta" && session.Freshness != api.Stale {
			t.Fatalf("beta's row stayed %v while its link is down", session.Freshness)
		}
	}
	if list.HostStates[0].Err != "gone" || len(list.Agents) != 1 || list.Agents[0].Host != "" {
		t.Fatalf("after beta went down=%+v", list)
	}
	mirror.Apply(api.Event{Seq: 6, Type: api.EventHostRemoved, Relayed: true, List: &api.SessionList{
		HostStates: []api.HostState{{Name: "beta"}},
	}})
	list = mirror.List()
	if len(list.All) != 1 || list.All[0].Name != "web" || len(list.HostStates) != 0 {
		t.Fatalf("after beta left the hosts list=%+v", list)
	}
}

func TestRemovingAPeerDoesNotRewriteAnEarlierMirrorSnapshot(t *testing.T) {
	initial := api.SessionList{
		HostStates: []api.HostState{{Name: "alpha"}, {Name: "beta"}},
		Agents:     []api.Agent{{Host: "alpha", ID: "a1"}, {Host: "beta", ID: "a1"}},
	}
	m := NewMirror(initial, 1)
	before := m.List()
	m.Apply(api.Event{Type: api.EventHostRemoved, Seq: 2, List: &api.SessionList{HostStates: []api.HostState{{Name: "alpha"}}}})
	for _, list := range []api.SessionList{initial, before} {
		if list.HostStates[0].Name != "alpha" || list.HostStates[1].Name != "beta" || list.Agents[0].Host != "alpha" || list.Agents[1].Host != "beta" {
			t.Fatalf("removal rewrote the earlier snapshot: hosts=%+v agents=%+v", list.HostStates, list.Agents)
		}
	}
}

func TestReplayedRemovalCannotDeleteTheSnapshotRow(t *testing.T) {
	row := api.Session{Host: "beta", ShortID: "s1", Name: "replacement"}
	mirror := NewMirror(api.SessionList{All: []api.Session{row}}, 7)
	mirror.Apply(api.Event{Seq: 7, Type: api.EventSessionRemoved, Session: &row})
	if got := mirror.List().All; len(got) != 1 || got[0].Name != row.Name {
		t.Fatalf("replayed removal changed the snapshot row: %+v", got)
	}
}

// rowsOf makes a list from bytes: each names a host, a short id and a
// name; a later byte for the same host and id is dropped.
func rowsOf(data []byte) api.SessionList {
	var list api.SessionList
	seen := map[string]bool{}
	for _, b := range data {
		row := api.Session{Host: []string{api.LocalHost, "beta"}[b&1], ShortID: fmt.Sprintf("s%d", b>>1&3), Name: fmt.Sprintf("n%d", b>>3)}
		if key := row.Host + "/" + row.ShortID; !seen[key] {
			seen[key] = true
			list.All = append(list.All, row)
		}
	}
	return list
}

func encodedRows(list api.SessionList) []string {
	var rows []string
	for _, row := range list.All {
		encoded, _ := json.Marshal(row)
		rows = append(rows, string(encoded))
	}
	slices.Sort(rows)
	return rows
}

// A mirror of any list, given the events the daemon publishes between it
// and any next list, holds the next list's rows.
func FuzzAMirrorRebuildsTheNextList(f *testing.F) {
	f.Add([]byte{0, 2, 4}, []byte{2, 6, 9})
	f.Add([]byte{}, []byte{1, 3, 200})
	f.Add([]byte{8, 1}, []byte{})
	f.Fuzz(func(t *testing.T, before, after []byte) {
		previous, next := rowsOf(before), rowsOf(after)
		mirror := NewMirror(previous, 7)
		for index, event := range api.Diff(previous, next) {
			event.Seq = uint64(8 + index)
			mirror.Apply(event)
		}
		if got, want := encodedRows(mirror.List()), encodedRows(next); !slices.Equal(got, want) {
			t.Fatalf("mirror rows\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	})
}
