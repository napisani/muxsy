package metadata

import (
	"reflect"
	"testing"
	"time"

	"github.com/napisani/muxsy/internal/github"
)

// fakeStore keeps one Session's settings.
type fakeStore struct{ options map[Key]string }

func (store *fakeStore) SessionValue(_ string, key Key) (string, error) {
	return store.options[key], nil
}
func (store *fakeStore) SetSessionValue(_ string, key Key, value string) error {
	store.options[key] = value
	return nil
}

func TestTmuxStorePersistsCompleteCacheRecord(t *testing.T) {
	store := &fakeStore{options: make(map[Key]string)}
	want := Record{
		Schema: CacheSchema, Repository: "o/r", Branch: "feature",
		CheckedAt: time.Date(2026, 9, 5, 12, 0, 0, 0, time.UTC),
		Found:     true, Number: 12, Title: "Title", URL: "https://example.test/12", State: "OPEN",
	}
	if err := SaveRecord(store, "$1", want); err != nil {
		t.Fatal(err)
	}
	got, ok := LoadRecord(store, "$1")
	if !ok || !reflect.DeepEqual(got, want) {
		t.Fatalf("got=%#v ok=%v want=%#v", got, ok, want)
	}
	if _, ok := store.options[PRKey]; !ok {
		t.Fatalf("record not under %s: %v", PRKey, store.options)
	}
}

func TestRecordRoundTripsAPullRequestWithItsStack(t *testing.T) {
	pr := github.PullRequest{
		Found: true, Number: 7, Title: "Status", URL: "https://example.test/7", State: "OPEN", Draft: true,
		Checks: github.ChecksPassing, Review: github.ReviewApproved, StackPosition: 2, StackTotal: 4, StackRoot: 5,
	}
	record := NewRecord("o/r", "feature", 0, "feature", time.Now(), pr)
	if record.Schema != CacheSchema || !reflect.DeepEqual(record.PullRequest(), pr) {
		t.Fatalf("record=%#v", record)
	}
}

func TestParseRecordRejectsEmptyAndMalformedValues(t *testing.T) {
	for _, raw := range []string{"", "not json", "{"} {
		if _, ok := ParseRecord(raw); ok {
			t.Errorf("ParseRecord(%q) accepted", raw)
		}
	}
}

func TestHydrateUsesCachedPullRequestAndDerivesMissingProjectName(t *testing.T) {
	raw := `{"schema":4,"repository":"o/repo","branch":"feature","found":true,"number":12,"title":"Title","url":"https://example.test/12","state":"OPEN","checks":"failing","review":"changes-requested","stackPosition":2,"stackTotal":4}`
	result := Hydrate("", raw)
	if result.Project != "repo" || result.Branch != "feature" || result.PullRequest.Number != 12 || result.PullRequest.Title != "Title" || result.PullRequest.Checks != github.ChecksFailing || result.PullRequest.Review != github.ReviewChangesRequested || result.PullRequest.StackPosition != 2 || result.PullRequest.StackTotal != 4 {
		t.Fatalf("result=%#v", result)
	}
	if got := Hydrate("named", raw).Project; got != "named" {
		t.Fatalf("an explicit project name must win, got %q", got)
	}
	if got := Hydrate("only-project", ""); got.Project != "only-project" || got.PullRequest.Found {
		t.Fatalf("no cache: %#v", got)
	}
}
