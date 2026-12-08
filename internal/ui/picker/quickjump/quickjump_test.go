package quickjump

import (
	"fmt"
	"testing"
)

func TestAssignStablePreservesExistingTagsAndDoesNotReuseRemovedTags(t *testing.T) {
	prior := map[string]string{"$1": "ff", "$2": "fj"}
	got := AssignStable([]string{"$2", "$3"}, prior)
	if got["$2"] != "fj" {
		t.Fatalf("existing tag = %q, want fj", got["$2"])
	}
	if got["$3"] != "fd" {
		t.Fatalf("new tag = %q, want fd", got["$3"])
	}
	if got["$1"] != "ff" {
		t.Fatalf("removed assignment was discarded: %#v", got)
	}
}

func TestAssignStableUsesStableIDsNotDisplayNames(t *testing.T) {
	got := AssignStable([]string{"$1", "$2"}, nil)
	if got["$1"] != "ff" || got["$2"] != "fj" {
		t.Fatalf("assignments = %#v", got)
	}
}

func TestAssignStableGrowsTagsAfterExhaustingCurrentLength(t *testing.T) {
	ids := make([]string, len(Keys)*len(Keys)+1)
	for i := range ids {
		ids[i] = fmt.Sprintf("$%d", i)
	}
	got := AssignStable(ids, nil)
	if len(got[ids[0]]) != 2 || len(got[ids[len(ids)-1]]) != 3 {
		t.Fatalf("first tag=%q last tag=%q", got[ids[0]], got[ids[len(ids)-1]])
	}
}

func TestValidAcceptsOnlyTagsAssignStableGives(t *testing.T) {
	for tag, want := range map[string]bool{"ff": true, "fjd": true, "f": false, "fF": false, "f\x1b": false, "fjdkf": false} {
		if Valid(tag) != want {
			t.Errorf("Valid(%q) = %v", tag, !want)
		}
	}
}
