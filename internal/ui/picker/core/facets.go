package core

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"sync"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/ui/present"
)

// The settings that keep each list's chosen facet values and grouping.
const (
	SettingSessionsFilter = "sessions_filter"
	SettingSessionsGroup  = "sessions_group"
	SettingInboxFilter    = "inbox_filter"
	SettingInboxGroup     = "inbox_group"
)

// facetView is how one list is filtered and grouped.
type facetView struct {
	selected present.Selection
	group    string
}

// FacetItem is one line of the filter menu: a facet's heading, or one of its
// values with how many rows have it.
type FacetItem struct {
	Key, Value, Title string
	Count             int
	Heading, Selected bool
}

// FacetsSaved reports that a list's filter or grouping was remembered.
type FacetsSaved struct{ Err error }

func (FacetsSaved) event() {}

func (c *Core) applyFacetPreferences(settings map[string]string) {
	load := func(filter, group string) facetView {
		view := facetView{group: settings[group]}
		if json.Unmarshal([]byte(settings[filter]), &view.selected) != nil {
			view.selected = nil
		}
		return view
	}
	sessions := load(SettingSessionsFilter, SettingSessionsGroup)
	inbox := load(SettingInboxFilter, SettingInboxGroup)
	// An inbox grouped before the facet settings stays grouped by category.
	if _, chosen := settings[SettingInboxGroup]; !chosen && settings[SettingInboxGrouping] == "on" {
		inbox.group = api.FacetCategory
	}
	c.views = map[Screen]facetView{ScreenSessions: sessions, ScreenInbox: inbox}
	c.inboxRows = nil
}

// Facets reads rows by the daemon's definitions.
func (c *Core) Facets() present.Facets { return c.facets }

// Selection is the facet values chosen on screen's list.
func (c *Core) Selection(screen Screen) present.Selection { return c.views[screen].selected }

// Group is the facet screen's list is grouped by, empty for none.
func (c *Core) Group(screen Screen) string { return c.views[screen].group }

// SessionFacets are session's values with its agents'.
func (c *Core) SessionFacets(session api.Session) present.FacetValues {
	return present.SessionFacets(session, c.paneAgents)
}

// SessionRows is the active tab's Sessions that the chosen values keep.
func (c *Core) SessionRows() []api.Session {
	selected := c.Selection(ScreenSessions)
	return slices.DeleteFunc(c.CategoryRows(), func(row api.Session) bool {
		return !c.facets.Matches(c.SessionFacets(row), selected)
	})
}

// scope is the rows a list's menu counts, and the facets it offers. The
// sessions' tabs already choose a category.
func (c *Core) scope(screen Screen) ([]present.FacetValues, []string) {
	var values []present.FacetValues
	if screen == ScreenInbox {
		for _, row := range c.allInbox() {
			values = append(values, row.Facets())
		}
		return values, c.facets.Keys(values)
	}
	for _, row := range c.CategoryRows() {
		values = append(values, c.SessionFacets(row))
	}
	return values, slices.DeleteFunc(c.facets.Keys(values), func(key string) bool { return key == api.FacetCategory })
}

// FacetItems is screen's filter menu. A chosen value no row has now is listed
// too, so it can be taken back.
func (c *Core) FacetItems(screen Screen) []FacetItem {
	rows, keys := c.scope(screen)
	selected := c.Selection(screen)
	for key := range selected {
		if len(selected[key]) > 0 && !slices.Contains(keys, key) {
			keys = append(keys, key)
		}
	}
	var items []FacetItem
	for _, key := range keys {
		items = append(items, FacetItem{Key: key, Title: c.facets.Title(key), Heading: true})
		listed := map[string]bool{}
		for _, group := range present.GroupByFacet(c.facets, rows, func(row present.FacetValues) present.FacetValues { return row }, key) {
			listed[group.Value] = true
			items = append(items, FacetItem{
				Key: key, Value: group.Value, Title: group.Title, Count: len(group.Rows),
				Selected: slices.Contains(selected[key], group.Value),
			})
		}
		for _, value := range selected[key] {
			if !listed[value] {
				items = append(items, FacetItem{Key: key, Value: value, Title: c.facets.ValueTitle(key, value), Selected: true})
			}
		}
	}
	return items
}

// ToggleFacet chooses or drops value of key on screen's list.
func (c *Core) ToggleFacet(screen Screen, key, value string) Task {
	view := c.views[screen]
	selected := maps.Clone(view.selected)
	if selected == nil {
		selected = present.Selection{}
	}
	if index := slices.Index(selected[key], value); index >= 0 {
		selected[key] = slices.Delete(slices.Clone(selected[key]), index, index+1)
	} else {
		selected[key] = append(slices.Clone(selected[key]), value)
	}
	if len(selected[key]) == 0 {
		delete(selected, key)
	}
	view.selected = selected
	return c.saveFilter(screen, view)
}

// ClearFacets drops every chosen value on screen's list.
func (c *Core) ClearFacets(screen Screen) Task {
	view := c.views[screen]
	view.selected = nil
	return c.saveFilter(screen, view)
}

// CycleGroup groups screen's list by the next facet its rows have, then none.
func (c *Core) CycleGroup(screen Screen) Task {
	_, keys := c.scope(screen)
	// The inbox's sections already group by state, and may be grouped by
	// category while empty.
	if screen == ScreenInbox {
		keys = slices.DeleteFunc(keys, func(key string) bool { return key == api.FacetState })
		if !slices.Contains(keys, api.FacetCategory) {
			keys = append([]string{api.FacetCategory}, keys...)
		}
	}
	keys = append([]string{""}, keys...)
	view := c.views[screen]
	view.group = keys[(slices.Index(keys, view.group)+1)%len(keys)]
	c.setView(screen, view)
	setting := SettingSessionsGroup
	if screen == ScreenInbox {
		setting = SettingInboxGroup
	}
	return c.saveView(setting, view.group)
}

func (c *Core) setView(screen Screen, view facetView) {
	c.views[screen] = view
	c.inboxRows = nil
}

func (c *Core) saveFilter(screen Screen, view facetView) Task {
	c.setView(screen, view)
	setting, chosen := SettingSessionsFilter, ""
	if screen == ScreenInbox {
		setting = SettingInboxFilter
	}
	if len(view.selected) > 0 {
		encoded, err := json.Marshal(view.selected)
		if err != nil {
			return func() Event { return FacetsSaved{Err: err} }
		}
		chosen = string(encoded)
	}
	return c.saveView(setting, chosen)
}

func (c *Core) saveView(setting, value string) Task {
	c.viewWrites.ask(setting, value)
	return func() Event {
		return FacetsSaved{Err: c.viewWrites.write(setting, c.remember)}
	}
}

// settingWrites leaves the last value asked for stored: Tasks run at once and
// may finish in any order.
type settingWrites struct {
	// writing admits one write at a time, and mu guards latest.
	writing sync.Mutex
	mu      sync.Mutex
	latest  map[string]string
}

func (w *settingWrites) ask(setting, value string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.latest == nil {
		w.latest = map[string]string{}
	}
	w.latest[setting] = value
}

// write stores the value last asked for, which may be newer than its caller's.
func (w *settingWrites) write(setting string, remember func(setting, value string) error) error {
	w.writing.Lock()
	defer w.writing.Unlock()
	w.mu.Lock()
	value := w.latest[setting]
	w.mu.Unlock()
	return remember(setting, value)
}

// SetLabel sets one of session's labels from key=value, or removes it from key=.
func (c *Core) SetLabel(session api.Session, label string) Task {
	return func() Event {
		ctx, cancel := context.WithTimeout(context.Background(), settingTimeout)
		defer cancel()
		return LabelSaved{Label: label, Err: c.deps.Daemon.SetLabel(ctx, session, label)}
	}
}

// LabelSaved reports session.set of a label.
type LabelSaved struct {
	Label string
	Err   error
}

func (LabelSaved) event() {}
