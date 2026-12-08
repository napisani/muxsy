package webui

import (
	"fmt"
	"maps"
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
	Apps         map[string]string `lua:"apps,optional"`
}

var Setting = hook.NewSetting("web", func(config Config) (Config, error) {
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
	return c.DefaultWebUI == other.DefaultWebUI && maps.Equal(c.Apps, other.Apps)
}
