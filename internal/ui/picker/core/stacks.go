package core

import (
	"sort"

	"fmt"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/ui/present"
)

// StackKey names a Stack: the reviews of one project that share a root.
// The zero value means the review belongs to no Stack.
type StackKey struct {
	Project string
	Root    string
}

// StackKeyOf is the Stack a review belongs to.
func StackKeyOf(project string, review api.LineReview) StackKey {
	if StackFraction(review) == "" || review.Stack.Root == "" {
		return StackKey{}
	}
	return StackKey{Project: project, Root: review.Stack.Root}
}

// StackFraction is "position/total", or empty when the review is not a
// member of a Stack of two or more.
func StackFraction(review api.LineReview) string {
	stack := review.Stack
	if stack == nil || stack.Total < 2 || stack.Position < 1 || stack.Position > stack.Total {
		return ""
	}
	return fmt.Sprintf("%d/%d", stack.Position, stack.Total)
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
		if key := StackKeyOf(row.Metadata.Project, row.Metadata.Review); key.Root != "" {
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
		return present.CompareReviews(keys[i].Root, keys[j].Root) < 0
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
