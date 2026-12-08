// Package category owns configured session-category policy.
package category

import (
	"errors"
	"fmt"
	"strings"

	"github.com/napisani/muxsy/internal/hook"
)

var Defaults = []string{"Active", "PR", "Parked"}

// CategorySet is the configured categories in order: the first is the default
// for a session without one, and cycling wraps around.
type CategorySet struct{ names []string }

func New(values []string) (CategorySet, error) {
	if len(values) == 0 {
		values = Defaults
	}
	names := make([]string, 0, len(values))
	for _, value := range values {
		name := strings.TrimSpace(value)
		if name == "" || strings.ContainsAny(name, "\t\r\n") {
			return CategorySet{}, fmt.Errorf("invalid empty or multiline category %q", value)
		}
		for _, existing := range names {
			if strings.EqualFold(existing, name) {
				return CategorySet{}, fmt.Errorf("duplicate category %q", name)
			}
		}
		names = append(names, name)
	}
	return CategorySet{names: names}, nil
}
func (s CategorySet) Names() []string             { return append([]string(nil), s.names...) }
func (s CategorySet) Default() string             { return s.names[0] }
func (s CategorySet) Resolve(value string) string { return s.names[s.Index(value)] }
func (s CategorySet) Index(value string) int {
	for i, name := range s.names {
		if strings.EqualFold(name, value) {
			return i
		}
	}
	return 0
}
func (s CategorySet) Next(value string, delta int) string {
	return s.names[(s.Index(value)+delta+len(s.names))%len(s.names)]
}

// Setting is init.lua's categories list.
var Setting = hook.NewSetting("categories", func(names []name) ([]string, error) {
	plain := make([]string, len(names))
	for index, name := range names {
		plain[index] = string(name)
	}
	if _, err := New(plain); err != nil {
		return nil, err
	}
	return plain, nil
})

// name is one category name. Names travel joined by commas, so a comma cannot
// be part of one.
type name string

func (n *name) Validate() error {
	if strings.Contains(string(*n), ",") {
		return errors.New("must be a name without commas")
	}
	return nil
}
