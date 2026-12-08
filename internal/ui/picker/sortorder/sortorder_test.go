package sortorder

import "testing"

func TestParseDefaultsUnknownValuesToRecency(t *testing.T) {
	for input, want := range map[string]Order{
		"":          Recency,
		"unknown":   Recency,
		" RECENCY ": Recency,
		"BRANCH":    Branch,
		"pr-number": PRNumber,
	} {
		if got := Parse(input); got != want {
			t.Errorf("Parse(%q)=%q want=%q", input, got, want)
		}
	}
}

func TestNextCyclesAllOrders(t *testing.T) {
	order := Recency
	for _, want := range []Order{Branch, PRNumber, Recency} {
		order = order.Next()
		if order != want {
			t.Fatalf("Next()=%q want=%q", order, want)
		}
	}
}
