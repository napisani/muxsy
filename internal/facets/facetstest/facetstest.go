// Package facetstest gives a client's test lists the facets a daemon sends.
package facetstest

import (
	"slices"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/facets"
)

// List is list with its facets defined and every row's values derived.
func List(list api.SessionList) api.SessionList {
	list.Facets = facets.Definitions(list.Categories)
	list.All, list.Agents = slices.Clone(list.All), slices.Clone(list.Agents)
	for index := range list.All {
		list.All[index].Facets = facets.Session(list.All[index])
	}
	for index := range list.Agents {
		list.Agents[index].Facets = facets.Agent(list.Agents[index])
	}
	return list
}
