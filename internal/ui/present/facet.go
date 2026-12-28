package present

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"github.com/napisani/muxsy/api"
)

// FacetValues are one row's values of every facet it has.
type FacetValues map[string][]string

// MergeFacets joins the parts of a row, such as a session and its agents.
func MergeFacets(parts ...map[string][]string) FacetValues {
	merged := FacetValues{}
	for _, part := range parts {
		for key, values := range part {
			for _, value := range values {
				if !slices.Contains(merged[key], value) {
					merged[key] = append(merged[key], value)
				}
			}
		}
	}
	return merged
}

// Selection is the values chosen for each facet; "" chooses rows without one.
type Selection map[string][]string

// Facets filters and groups rows by the built-in facets' definitions and by
// any label. Every client follows these rules, held by testdata/facets.json.
type Facets struct{ defs []api.Facet }

// NewFacets reads rows as the daemon's definitions say.
func NewFacets(defs []api.Facet) Facets { return Facets{defs: defs} }

// Definitions are what f reads rows by.
func (f Facets) Definitions() []api.Facet { return f.defs }

func (f Facets) def(key string) api.Facet {
	for _, def := range f.defs {
		if def.Key == key {
			return def
		}
	}
	return api.Facet{Key: key, Title: key, None: "No " + key}
}

// Of are row's values of key as its definition reads them, [""] for none.
func (f Facets) Of(row FacetValues, key string) []string {
	def := f.def(key)
	var resolved []string
	for _, value := range row[key] {
		if value == "" {
			value = def.Default
		} else if def.Other != "" {
			if index := IndexFold(def.Values, value); index >= 0 {
				value = def.Values[index]
			} else {
				value = def.Other
			}
		}
		if value != "" && !slices.Contains(resolved, value) {
			resolved = append(resolved, value)
		}
	}
	if len(resolved) == 0 {
		return []string{""}
	}
	return resolved
}

// IndexFold is where value is in values, ignoring case, or -1.
func IndexFold(values []string, value string) int {
	return slices.IndexFunc(values, func(known string) bool { return strings.EqualFold(known, value) })
}

// Values are key's known values, in the order to show them.
func (f Facets) Values(key string) []string { return slices.Clone(f.def(key).Values) }

// Unlisted reports whether row's value of a closed facet is none it knows.
func (f Facets) Unlisted(row FacetValues, key string) bool {
	def := f.def(key)
	return def.Other != "" && !slices.Contains(def.Values, def.Other) && slices.Contains(f.Of(row, key), def.Other)
}

// Tabs are key's values as quick filters: every known one, and Other only
// while some row is under it.
func (f Facets) Tabs(key string, rows []FacetValues) []string {
	tabs := f.Values(key)
	if slices.ContainsFunc(rows, func(row FacetValues) bool { return f.Unlisted(row, key) }) {
		tabs = append(tabs, f.def(key).Other)
	}
	return tabs
}

// WithFacet is values with value alone under key, or without key when value is
// empty, for a fact a client learns ahead of the daemon's next list.
func WithFacet(values FacetValues, key, value string) FacetValues {
	changed := maps.Clone(values)
	if changed == nil {
		changed = FacetValues{}
	}
	delete(changed, key)
	if value != "" {
		changed[key] = []string{value}
	}
	return changed
}

// Matches reports whether row has, of each facet selected, one of the values.
func (f Facets) Matches(row FacetValues, selected Selection) bool {
	for key, wanted := range selected {
		if len(wanted) > 0 && !slices.ContainsFunc(f.Of(row, key), func(value string) bool { return slices.Contains(wanted, value) }) {
			return false
		}
	}
	return true
}

// Title is the facet's name.
func (f Facets) Title(key string) string { return f.def(key).Title }

// ValueTitle is how value of key reads.
func (f Facets) ValueTitle(key, value string) string {
	def := f.def(key)
	if value == "" {
		return def.None
	}
	return cmp.Or(def.Names[value], value)
}

// Keys are the facets some row has a value of: the built-in ones in their
// order, then the labels by name.
func (f Facets) Keys(rows []FacetValues) []string {
	found := map[string]bool{}
	for _, row := range rows {
		for key := range row {
			if !slices.Equal(f.Of(row, key), []string{""}) {
				found[key] = true
			}
		}
	}
	var keys []string
	for _, def := range f.defs {
		if found[def.Key] {
			keys = append(keys, def.Key)
			delete(found, def.Key)
		}
	}
	labels := make([]string, 0, len(found))
	for key := range found {
		labels = append(labels, key)
	}
	slices.Sort(labels)
	return append(keys, labels...)
}

// FacetGroup is one value of a facet and the rows that have it.
type FacetGroup[T any] struct {
	Value, Title string
	Rows         []T
}

// GroupByFacet lists rows under each of their values of key, so a row with two
// is in two groups. Groups follow the definition's order, then the alphabet,
// with the rows that have none last. Rows keep their order.
func GroupByFacet[T any](f Facets, rows []T, of func(T) FacetValues, key string) []FacetGroup[T] {
	members := map[string][]T{}
	for _, row := range rows {
		for _, value := range f.Of(of(row), key) {
			members[value] = append(members[value], row)
		}
	}
	values := make([]string, 0, len(members))
	for value := range members {
		values = append(values, value)
	}
	def := f.def(key)
	rank := func(value string) int {
		switch index := slices.Index(def.Values, value); {
		case value == "":
			return len(def.Values) + 2
		case index >= 0:
			return index
		case value == def.Other:
			return len(def.Values)
		}
		return len(def.Values) + 1
	}
	slices.SortFunc(values, func(a, b string) int {
		return cmp.Or(cmp.Compare(rank(a), rank(b)), cmp.Compare(strings.ToLower(a), strings.ToLower(b)), cmp.Compare(a, b))
	})
	groups := make([]FacetGroup[T], len(values))
	for index, value := range values {
		groups[index] = FacetGroup[T]{Value: value, Title: f.ValueTitle(key, value), Rows: members[value]}
	}
	return groups
}

// SessionFacets are a session's values with those of the agents in its panes.
func SessionFacets(session api.Session, agents PaneAgents) FacetValues {
	parts := []map[string][]string{session.Facets}
	for _, window := range session.Windows {
		for _, pane := range window.Panes {
			if agent, ok := agents[hostOf(session.Host)+"\x00"+pane.ID]; ok {
				parts = append(parts, agent.Facets)
			}
		}
	}
	return MergeFacets(parts...)
}

// Facets are the row's agent's values with those of the session showing it.
func (row InboxRow) Facets() FacetValues {
	if row.Session == nil {
		return MergeFacets(row.Agent.Facets)
	}
	return MergeFacets(row.Agent.Facets, row.Session.Facets)
}
