package webui

import (
	"path/filepath"
	"testing"

	"github.com/napisani/muxsy/internal/hook"
)

func TestWidgetAndPluginSourcesStaySeparate(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	c, err := Setting.Decode(map[string]hook.Value{"widget_source": "~/widgets", "plugin_source": "~/plugins"})
	if err != nil || c.WidgetSource != filepath.Join(home, "widgets") || c.PluginSource != filepath.Join(home, "plugins") {
		t.Fatalf("sources: %+v %v", c, err)
	}
	other := c
	other.WidgetSource = filepath.Join(home, "elsewhere")
	if c.Equal(other) {
		t.Fatal("changing the library must trigger a daemon restart notice")
	}
	for _, path := range []string{"widgets", "~/plugins", "~/plugins/widgets", "~"} {
		if _, err := Setting.Decode(map[string]hook.Value{"widget_source": path, "plugin_source": "~/plugins"}); err == nil {
			t.Errorf("accepted widget_source %q", path)
		}
	}
}
