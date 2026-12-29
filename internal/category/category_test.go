package category

import (
	"slices"
	"testing"
)

func TestNewUsesDefaultsAndRejectsDuplicates(t *testing.T) {
	categorySet, err := New(nil)
	if err != nil || !slices.Equal(categorySet.Names(), []string{"Active", "Review", "Parked"}) {
		t.Fatalf("defaults = %#v, %v", categorySet.Names(), err)
	}
	if _, err := New([]string{"Active", "PR", "active"}); err == nil {
		t.Fatal("duplicate categories accepted")
	}
}
