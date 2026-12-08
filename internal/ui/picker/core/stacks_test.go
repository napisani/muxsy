package core

import (
	"fmt"
	"testing"

	"github.com/napisani/muxsy/api"
)

func stackSession(id, project string, root, position, total int) api.Session {
	return api.Session{
		Host: api.LocalHost, ID: id,
		Metadata: api.Metadata{Project: project, PullRequest: api.PullRequest{
			Found: true, Number: root + position - 1, State: "OPEN",
			StackRoot: root, StackPosition: position, StackTotal: total,
		}},
	}
}

func TestStacksShareASlotWithinAFamilyAndDifferBetweenFamilies(t *testing.T) {
	rows := []api.Session{
		stackSession("$1", "repo", 10, 1, 3),
		stackSession("$2", "repo", 10, 2, 3),
		stackSession("$3", "repo", 10, 3, 3),
		stackSession("$4", "repo", 20, 1, 2),
		stackSession("$5", "other", 10, 1, 2),
		{Host: api.LocalHost, ID: "$6", Metadata: api.Metadata{Project: "repo", PullRequest: api.PullRequest{Found: true, Number: 30, State: "OPEN"}}},
	}
	slots := AssignStacks(rows, 5, 7)
	if len(slots) != 3 {
		t.Fatalf("got %d families, want 3: %v", len(slots), slots)
	}
	key := func(row api.Session) StackKey {
		return StackKeyOf(row.Metadata.Project, row.Metadata.PullRequest)
	}
	if key(rows[0]) != key(rows[2]) {
		t.Fatalf("members of one stack have different keys: %v vs %v", key(rows[0]), key(rows[2]))
	}
	seen := map[StackSlot]bool{}
	for _, row := range []api.Session{rows[0], rows[3], rows[4]} {
		slot := slots[key(row)]
		if seen[slot] {
			t.Fatalf("two families share slot %v", slot)
		}
		seen[slot] = true
	}
	if _, ok := slots[key(rows[5])]; ok {
		t.Fatal("pull request outside a stack received a slot")
	}
}

func TestStackSlotsAreDistinctForTheFirstShapesTimesColorsStacks(t *testing.T) {
	const shapes = 5
	for _, colors := range []int{1, 5, 6, 7, 8, 10} {
		t.Run(fmt.Sprintf("%d colors", colors), func(t *testing.T) {
			var rows []api.Session
			for root := 1; root <= shapes*colors; root++ {
				rows = append(rows, stackSession(fmt.Sprintf("$%d", root), "repo", root, 1, 2))
			}
			slots := AssignStacks(rows, shapes, colors)
			if len(slots) != shapes*colors {
				t.Fatalf("got %d slots, want %d", len(slots), shapes*colors)
			}
			seen := map[StackSlot]int{}
			for _, row := range rows {
				pr := row.Metadata.PullRequest
				slot := slots[StackKeyOf(row.Metadata.Project, pr)]
				if first, repeated := seen[slot]; repeated {
					t.Fatalf("stacks %d and %d share slot %v", first, pr.StackRoot, slot)
				}
				seen[slot] = pr.StackRoot
			}
		})
	}
}

func TestStackSlotsAssignInProjectAndRootOrder(t *testing.T) {
	rows := []api.Session{stackSession("$1", "b", 1, 1, 2), stackSession("$2", "a", 9, 1, 2), stackSession("$3", "a", 3, 1, 2)}
	slots := AssignStacks(rows, 5, 7)
	for index, key := range []StackKey{{"a", 3}, {"a", 9}, {"b", 1}} {
		if slots[key] != (StackSlot{Shape: index, Color: index}) {
			t.Fatalf("slot of %v = %v, want index %d", key, slots[key], index)
		}
	}
}

func TestStackSlotsTolerateNoShapesOrColors(t *testing.T) {
	rows := []api.Session{stackSession("$1", "repo", 1, 1, 2), stackSession("$2", "repo", 2, 1, 2)}
	for _, counts := range [][2]int{{5, 0}, {0, 7}, {0, 0}} {
		if slots := AssignStacks(rows, counts[0], counts[1]); len(slots) != 2 {
			t.Fatalf("counts %v: got %d slots, want 2", counts, len(slots))
		}
	}
}
