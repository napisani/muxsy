package daemon

import (
	"context"

	"github.com/napisani/muxsy/api"
)

func (s *Server) managePlugins(ctx context.Context, p api.PluginParams) (api.PluginStatus, error) {
	caller := s.callerOf(ctx, nil)
	if !caller.localPerson() && (p.Action != "" || caller.pairing != api.PairBrowser) {
		return api.PluginStatus{}, &api.Error{Code: api.CodeForbidden, Message: "manage web plugins from a local terminal"}
	}
	if s.deps.ManagePlugins == nil {
		if p.Action == "" {
			return api.PluginStatus{Plugins: []api.WebPlugin{}}, nil
		}
		return api.PluginStatus{}, api.Disabled("web plugins")
	}
	return s.deps.ManagePlugins(p)
}
