package webui

import (
	"fmt"
	"maps"
	"path/filepath"
	"regexp"
	"slices"

	"github.com/napisani/muxsy/internal/hook"
	"github.com/napisani/muxsy/internal/host"
)

const bundledName = "bundled"

var appName = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// Config selects the browser builds hosted by this daemon.
type Config struct {
	DefaultWebUI bool              `lua:"default_web_ui,optional"`
	PluginSource string            `lua:"plugin_source,optional"`
	WidgetSource string            `lua:"widget_source,optional"`
	Apps         map[string]string `lua:"apps,optional"`
}

var Setting = hook.NewSetting("web", func(config Config) (Config, error) {
	if config.PluginSource != "" {
		path, err := host.Path(config.PluginSource)
		if err != nil {
			return Config{}, fmt.Errorf("web.plugin_source: %w", err)
		}
		config.PluginSource = path
	}
	if config.WidgetSource != "" {
		path, err := host.Path(config.WidgetSource)
		if err != nil {
			return Config{}, fmt.Errorf("web.widget_source: %w", err)
		}
		config.WidgetSource = path
		if plugins := config.PluginSource; plugins != "" {
			rel, err := filepath.Rel(plugins, path)
			back, backErr := filepath.Rel(path, plugins)
			if err != nil || backErr != nil || filepath.IsLocal(rel) || filepath.IsLocal(back) {
				return Config{}, fmt.Errorf("web.widget_source and web.plugin_source must use separate directories")
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(config.Apps)) {
		if name == bundledName || !appName.MatchString(name) {
			return Config{}, fmt.Errorf("web.apps: %q must be a lowercase URL name other than %q", name, bundledName)
		}
		dir := config.Apps[name]
		if dir == "" {
			return Config{}, fmt.Errorf("web.apps.%s: set the build directory", name)
		}
		path, err := host.Path(dir)
		if err != nil {
			return Config{}, fmt.Errorf("web.apps.%s: %w", name, err)
		}
		config.Apps[name] = path
	}
	return config, nil
})

// Equal compares where the daemon would serve builds, not their contents.
func (c Config) Equal(other Config) bool {
	return c.DefaultWebUI == other.DefaultWebUI && c.PluginSource == other.PluginSource && c.WidgetSource == other.WidgetSource && maps.Equal(c.Apps, other.Apps)
}
