package metadata

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/napisani/muxsy/internal/forge"
	"github.com/napisani/muxsy/internal/vcs"
)

var record = NewRecord(
	vcs.State{RemoteURL: "https://forge.example/o/repo.git", Line: "feature", UpstreamLine: "feature"}, time.Date(2026, 9, 5, 12, 0, 0, 0, time.UTC),
	forge.Review{ID: "12", Label: "!12", Noun: "merge request", Title: "Title", State: forge.Draft, Checks: forge.ChecksFailing, Verdict: forge.ChangesRequested, Stack: &forge.Stack{Position: 2, Total: 4, Root: "9"}},
)

func TestARecordRoundTripsAndHydratesARowWithoutAsking(t *testing.T) {
	raw, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := ParseRecord(string(raw)); !ok || !reflect.DeepEqual(got, record) {
		t.Fatalf("got %+v", got)
	}
	want := Result{Project: "repo", Line: "feature", Review: record.Review, Work: vcs.Standing{Base: "main", Ahead: 2}}
	if got := Hydrate("", string(raw), `{"base":"main","ahead":2}`); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	if got := Hydrate("named", string(raw), "").Project; got != "named" {
		t.Fatalf("an explicit project name must win, got %q", got)
	}
	if got := Hydrate("only-project", "", "not json"); !reflect.DeepEqual(got, Result{Project: "only-project"}) {
		t.Fatalf("no cache: %+v", got)
	}
}

func TestARecordThatIsEmptyMalformedOrOfAnotherSchemaIsNotRead(t *testing.T) {
	for _, raw := range []string{"", "not json", "{", `{"schema":9,"repository":"o/r","branch":"feature","found":true,"number":12}`} {
		if _, ok := ParseRecord(raw); ok {
			t.Errorf("ParseRecord(%q) accepted", raw)
		}
	}
}
