// Package sortorder defines the persisted picker ordering modes.
package sortorder

import "strings"

type Order string

const (
	Recency  Order = "recency"
	Branch   Order = "branch"
	ByReview Order = "review"
)

var cycle = [...]Order{Recency, Branch, ByReview}

func Parse(value string) Order {
	value = strings.ToLower(strings.TrimSpace(value))
	for _, order := range cycle {
		if value == string(order) {
			return order
		}
	}
	return Recency
}

func (order Order) Next() Order {
	for index, candidate := range cycle {
		if order == candidate {
			return cycle[(index+1)%len(cycle)]
		}
	}
	return Recency
}

func (order Order) Label() string {
	switch order {
	case Branch:
		return "branch"
	case ByReview:
		return "review"
	default:
		return "recency"
	}
}
