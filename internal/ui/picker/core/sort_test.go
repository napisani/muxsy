package core

import (
	"reflect"
	"testing"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/ui/picker/sortorder"
)

func TestSortRows(t *testing.T) {
	rows := []api.Session{
		{Host: api.LocalHost, ID: "$3", Name: "session-c", Metadata: api.Metadata{Line: "charlie", Review: api.LineReview{ID: "30", Label: "#30"}}},
		{Host: api.LocalHost, ID: "$1", Name: "session-a", Metadata: api.Metadata{Line: "alpha", Review: api.LineReview{ID: "10", Label: "#10"}}},
		{Host: api.LocalHost, ID: "$4", Name: "no-pr", Metadata: api.Metadata{Line: "delta"}},
		{Host: api.LocalHost, ID: "$2", Name: "session-b", Metadata: api.Metadata{Line: "bravo", Review: api.LineReview{ID: "20", Label: "#20"}}},
	}
	for _, test := range []struct {
		name  string
		order sortorder.Order
		want  []string
	}{
		{
			name:  "recency preserves snapshot order",
			order: sortorder.Recency,
			want:  []string{"$3", "$1", "$4", "$2"},
		},
		{
			name:  "branch is alphabetical",
			order: sortorder.Branch,
			want:  []string{"$1", "$2", "$3", "$4"},
		},
		{
			name:  "PR number is ascending with missing PRs last",
			order: sortorder.ByReview,
			want:  []string{"$1", "$2", "$3", "$4"},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			gotRows := SortRows(rows, test.order)
			got := make([]string, len(gotRows))
			for index := range gotRows {
				got[index] = gotRows[index].ID
			}
			if !reflect.DeepEqual(got, test.want) {
				t.Fatalf("IDs=%#v want=%#v", got, test.want)
			}
		})
	}
	if rows[0].ID != "$3" {
		t.Fatal("SortRows mutated snapshot order")
	}
}

func TestBranchSortFallsBackToSessionName(t *testing.T) {
	rows := SortRows([]api.Session{{Host: api.LocalHost, ID: "$2", Name: "zeta"}, {Host: api.LocalHost, ID: "$1", Name: "alpha"}}, sortorder.Branch)
	if rows[0].ID != "$1" {
		t.Fatalf("rows=%#v", rows)
	}
}
