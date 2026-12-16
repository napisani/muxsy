package core

import (
	"reflect"
	"testing"

	"github.com/napisani/muxsy/api"
)

func TestFilterRowsMatchesNameTagOrPRNumberCaseInsensitively(t *testing.T) {
	rows := []api.Session{
		{Host: api.LocalHost, ID: "$1", Name: "New-Picker", Metadata: api.Metadata{PullRequest: api.PullRequest{Found: true, Number: 123}}},
		{Host: api.LocalHost, ID: "$2", Name: "home"},
	}
	tags := map[api.SessionRef]string{rows[0].Ref(): "ff", rows[1].Ref(): "fj"}
	tag := func(ref api.SessionRef) string { return tags[ref] }
	for query, wantID := range map[string]string{"PICK": "$1", "NPk": "$1", "FJ": "$2", "13": "$1"} {
		got := FilterRows(rows, query, tag)
		if len(got) != 1 || got[0].ID != wantID {
			t.Fatalf("FilterRows(%q) = %#v, want %s", query, got, wantID)
		}
	}
	if got := FilterRows([]api.Session{{Host: api.LocalHost, ID: "$3"}}, "23", tag); len(got) != 0 {
		t.Fatalf("session without a PR unexpectedly matched: %#v", got)
	}
}

func TestFilterRowsEmptyQueryPreservesOrderWithoutMutatingSource(t *testing.T) {
	rows := []api.Session{{Host: api.LocalHost, ID: "$1"}, {Host: api.LocalHost, ID: "$2"}}
	got := FilterRows(rows, "", noTags)
	got[0].ID = "changed"
	if rows[0].ID != "$1" || reflect.DeepEqual(rows, got) {
		t.Fatalf("source was mutated: source=%#v filtered=%#v", rows, got)
	}
}

func TestFilterMatchesRemoteHostNamesOnly(t *testing.T) {
	rows := []api.Session{{Host: api.LocalHost, ID: "$1", Name: "main"}, {Host: "supermicro", ID: "$3", Name: "homelab", Freshness: api.Live}}
	if got := FilterRows(rows, "super", noTags); len(got) != 1 || got[0].Host != "supermicro" {
		t.Fatalf("super matched %#v", got)
	}
	if got := FilterRows(rows, "local", noTags); len(got) != 0 {
		t.Fatalf("local matched %#v", got)
	}
}

func noTags(api.SessionRef) string { return "" }
