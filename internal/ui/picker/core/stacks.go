package core

import (
	"sort"

	"fmt"

	"github.com/napisani/muxsy/api"
)

// StackKey names a Stack: the pull requests of one project that share a root.
// The zero value means the pull request belongs to no Stack.
type StackKey struct {
	Project string
	Root    int
}

// StackKeyOf is the Stack a pull request belongs to.
func StackKeyOf(project string, pr api.PullRequest) StackKey {
	if StackFraction(pr) == "" || pr.StackRoot < 1 {
		return StackKey{}
	}
	return StackKey{Project: project, Root: pr.StackRoot}
}

// StackFraction is "position/total", or empty when the pull request is not a
// member of a Stack of two or more.
func StackFraction(pr api.PullRequest) string {
	if pr.StackTotal < 2 || pr.StackPosition < 1 || pr.StackPosition > pr.StackTotal {
		return ""
	}
	return fmt.Sprintf("%d/%d", pr.StackPosition, pr.StackTotal)
}

// StackSlot is a Stack's place in the view's shape and color cycles.
type StackSlot struct{ Shape, Color int }

// AssignStacks gives each Stack a slot over every row, so filtering never
// changes a Stack's mark. It is a derivation run after enrichment, not an
// Enricher, because a Stack exists only across rows. Slots go out in project
// and root order. Shape and color pairs stay distinct for the first
// shapes*colors Stacks whatever the two counts, which a theme's color ramp is
// free to change.
func AssignStacks(rows []api.Session, shapes, colors int) map[StackKey]StackSlot {
	families := make(map[StackKey]struct{})
	for _, row := range rows {
		if key := StackKeyOf(row.Metadata.Project, row.Metadata.PullRequest); key.Root > 0 {
			families[key] = struct{}{}
		}
	}
	keys := make([]StackKey, 0, len(families))
	for key := range families {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].Project != keys[j].Project {
			return keys[i].Project < keys[j].Project
		}
		return keys[i].Root < keys[j].Root
	})
	slots := make(map[StackKey]StackSlot, len(keys))
	// Pairs repeat every lcm(shapes, colors) stacks; shifting the color once
	// per cycle keeps the first shapes*colors pairs distinct.
	cycle := 0
	if shapes > 0 && colors > 0 {
		cycle = shapes / gcd(shapes, colors) * colors
	}
	for index, key := range keys {
		slot := StackSlot{Color: index}
		if shapes > 0 {
			slot.Shape = index % shapes
		}
		if cycle > 0 {
			slot.Color += index / cycle
		}
		slots[key] = slot
	}
	return slots
}

func gcd(a, b int) int {
	for b != 0 {
		a, b = b, a%b
	}
	return a
}
