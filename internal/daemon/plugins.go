package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"sync"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/plugins"
	"github.com/napisani/muxsy/internal/snapshot"
	"github.com/napisani/muxsy/internal/webui"
)

// pluginReports are the errors browsers reported of each plugin's active
// build. They are not saved: a page that still shows the build hits them
// again.
type pluginReports struct {
	mu      sync.Mutex
	builds  map[string]pluginBuild
	layouts map[layoutKey]api.PluginLayout
}

type layoutKey struct{ id, active, tab string }

var layoutTab = regexp.MustCompile(`^[a-f0-9]{24}$`)

func (r *pluginReports) prune(now time.Time) {
	for key, layout := range r.layouts {
		if now.Sub(layout.At) > 15*time.Second {
			delete(r.layouts, key)
		}
	}
}

func (r *pluginReports) sample(p api.PluginReportParams) error {
	layout := *p.Layout
	if !layoutTab.MatchString(layout.Tab) || len(layout.Mounts) > 32 || p.Active == "" || p.Loaded != p.Active || !plugins.ID.MatchString(p.ID) {
		return invalidParams(errors.New("invalid plugin layout"))
	}
	for _, m := range layout.Mounts {
		switch m.Surface {
		case "view", "page", "tile", "row", "rowAction", "selection", "action", "answer", "card", "fence", "composer", "composerMenu", "suggestions", "replacement",
			"muxsy.sessions/row", "muxsy.inbox/row", "muxsy.session/header", "muxsy.conversation/header", "muxsy.home/header",
			"muxsy.files/reader", "muxsy.files/explorer", "muxsy.changes/reader", "muxsy.changes/review", "muxsy.changes/tree":
		default:
			return invalidParams(errors.New("unknown plugin surface"))
		}
		if min(m.Width, m.Height, m.Buttons, m.Links, m.Inputs, layout.Width, layout.Height) < 0 {
			return invalidParams(errors.New("negative measurement"))
		}
	}
	layout.At = time.Now()
	r.prune(layout.At)
	if r.layouts == nil {
		r.layouts = make(map[layoutKey]api.PluginLayout)
	}
	key := layoutKey{p.ID, p.Active, layout.Tab}
	if len(layout.Mounts) == 0 {
		delete(r.layouts, key)
	} else if _, ok := r.layouts[key]; ok || len(r.layouts) < 128 {
		r.layouts[key] = layout
	}
	return nil
}

type pluginBuild struct {
	active string
	loaded string
	errors []string
}

// managePlugins answers the plugins' builds to a person, a paired browser
// or an agent. Only a local person changes which build is selected: that is
// how a person recovers from a plugin an agent broke.
func (s *Server) managePlugins(ctx context.Context, p api.PluginParams) (api.PluginStatus, error) {
	caller := s.callerOf(ctx, nil)
	reads := p.Action == "" && (caller.pairing == api.PairBrowser || caller.isAgent)
	if !caller.localPerson() && !reads {
		return api.PluginStatus{}, &api.Error{Code: api.CodeForbidden, Message: "manage web plugins from a local terminal"}
	}
	if s.deps.ManagePlugins == nil {
		if p.Action == "" {
			return api.PluginStatus{Plugins: []api.WebPlugin{}}, nil
		}
		return api.PluginStatus{}, api.Disabled("web plugins")
	}
	status, err := s.deps.ManagePlugins(p)
	if err != nil {
		return status, err
	}
	if caller.pairing == api.PairBrowser && s.deps.UIConfig != nil {
		config, _ := plugins.Setting.Get(s.deps.UIConfig)
		status.Settings = make(map[string]json.RawMessage)
		for _, entry := range status.Plugins {
			if settings := config[entry.ID].Settings; !entry.Disabled && len(settings) > 0 {
				status.Settings[entry.ID] = json.RawMessage(settings)
			}
		}
	}
	if s.plugins != nil {
		for id, backend := range s.plugins.Status() {
			if status.Backends == nil {
				status.Backends = map[string]api.PluginBackend{}
			}
			status.Backends[id] = wirePluginBackend(backend)
		}
	}
	s.pluginErrors.mu.Lock()
	defer s.pluginErrors.mu.Unlock()
	s.pluginErrors.prune(time.Now())
	for _, plugin := range status.Plugins {
		if !plugin.Disabled && caller.pairing != api.PairBrowser {
			for key, layout := range s.pluginErrors.layouts {
				if key.id == plugin.ID && key.active == plugin.Active {
					if status.Layouts == nil {
						status.Layouts = map[string][]api.PluginLayout{}
					}
					status.Layouts[plugin.ID] = append(status.Layouts[plugin.ID], layout)
				}
			}
		}
		build, ok := s.pluginErrors.builds[plugin.ID]
		if !ok || build.active != plugin.Active || plugin.Disabled {
			continue
		}
		if build.loaded != "" {
			if status.Loaded == nil {
				status.Loaded = map[string]string{}
			}
			status.Loaded[plugin.ID] = build.loaded
		}
		if len(build.errors) > 0 {
			if status.Errors == nil {
				status.Errors = map[string][]string{}
			}
			status.Errors[plugin.ID] = slices.Clone(build.errors)
		}
	}
	return status, nil
}

// reportPlugin keeps an error a browser hit in a plugin's build, for whoever
// wrote the plugin to read.
func (s *Server) reportPlugin(ctx context.Context, p api.PluginReportParams) error {
	if ctx.Value(pairingKindKey{}) != api.PairBrowser {
		return &api.Error{Code: api.CodeForbidden, Message: "a browser reports what a plugin hit"}
	}
	text := snapshot.Printable(p.Error)
	if text == "" && p.Loaded == "" || len(p.Loaded) > 64 || len(text) > 1000 || p.ID == "" || len(p.ID) > 200 || len(p.Active) > 64 {
		return invalidParams(errors.New("report a plugin's id, its build and an error of up to 1000 bytes"))
	}
	s.pluginErrors.mu.Lock()
	defer s.pluginErrors.mu.Unlock()
	if p.Layout != nil {
		return s.pluginErrors.sample(p)
	}
	if s.pluginErrors.builds == nil {
		s.pluginErrors.builds = map[string]pluginBuild{}
	}
	build := s.pluginErrors.builds[p.ID]
	if build.active != p.Active {
		build = pluginBuild{active: p.Active}
	}
	if p.Loaded != "" {
		build.loaded = p.Loaded
	}
	if text != "" && len(build.errors) < 20 && !slices.Contains(build.errors, text) {
		build.errors = append(build.errors, text)
	}
	if len(s.pluginErrors.builds) < 256 || build.active == s.pluginErrors.builds[p.ID].active {
		s.pluginErrors.builds[p.ID] = build
	}
	return nil
}

// newPlugin writes a plugin's starting files into the trusted source
// directory, which the daemon then builds like any other edit there.
func (s *Server) newPlugin(ctx context.Context, p api.PluginNewParams) (api.PluginNew, error) {
	if caller := s.callerOf(ctx, nil); !caller.localPerson() && !caller.isAgent {
		return api.PluginNew{}, &api.Error{Code: api.CodeForbidden, Message: "start a plugin from this host: a terminal or an agent"}
	}
	if s.deps.PluginSource == "" {
		return api.PluginNew{}, invalidParams(errors.New("this host has no web.plugin_source; set one in init.lua and restart the daemon"))
	}
	dir, files, err := webui.NewPlugin(s.deps.PluginSource, p.ID, p.Title)
	if err != nil {
		return api.PluginNew{}, invalidParams(err)
	}
	return api.PluginNew{Dir: dir, Files: files}, nil
}
