package daemon

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/agents"
)

func TestAnAgentStartsAndReadsPluginsButOnlyAPersonSelectsABuild(t *testing.T) {
	t.Parallel()
	_, s, _, _ := linked(api.Current)
	s.deps.PluginSource = t.TempDir()
	s.deps.Agents = agents.NewTracker(nil, map[string]agents.Agent{"a1": {PID: 42, Pane: "%1"}}, 1, time.Now)
	active := "abc"
	s.deps.ManagePlugins = func(p api.PluginParams) (api.PluginStatus, error) {
		return api.PluginStatus{Plugins: []api.WebPlugin{{ID: "acme.deploys", Active: active}}}, nil
	}
	agent := context.WithValue(t.Context(), peerKey{}, []int{42})
	browser := context.WithValue(t.Context(), pairingKindKey{}, api.PairBrowser)

	made, err := s.newPlugin(agent, api.PluginNewParams{ID: "acme.deploys", Title: "Deploys"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(made.Dir, "plugin.json")); err != nil || !slices.Contains(made.Files, "index.ts") {
		t.Fatalf("the agent's new plugin: %+v %v", made, err)
	}
	if _, err := s.newPlugin(browser, api.PluginNewParams{ID: "acme.other", Title: "Other"}); err == nil {
		t.Fatal("a paired browser wrote trusted code")
	}
	if _, err := s.managePlugins(agent, api.PluginParams{Action: "rollback", ID: "acme.deploys", Expected: active}); err == nil {
		t.Fatal("an agent rolled a build back; that is how a person recovers")
	}
	if s.reportPlugin(agent, api.PluginReportParams{ID: "acme.deploys", Active: active, Error: "x"}) == nil {
		t.Fatal("an agent reported an error as a browser")
	}
	for _, text := range []string{"View threw: deploys broke", "View threw: deploys broke", "Load failed."} {
		if err := s.reportPlugin(browser, api.PluginReportParams{ID: "acme.deploys", Active: active, Error: text}); err != nil {
			t.Fatal(err)
		}
	}
	status, err := s.managePlugins(agent, api.PluginParams{})
	if err != nil || !slices.Equal(status.Errors["acme.deploys"], []string{"View threw: deploys broke", "Load failed."}) {
		t.Fatalf("what the agent reads of its build: %+v %v", status, err)
	}
	layout := api.PluginLayout{Tab: "0123456789abcdef01234567", Width: 390, Height: 844, Preview: true, Mounts: []api.PluginMount{{Surface: "tile", Buttons: 1}}}
	report := api.PluginReportParams{ID: "acme.deploys", Active: active, Loaded: active, Layout: &layout}
	if err := s.reportPlugin(browser, report); err != nil {
		t.Fatal(err)
	}
	if status, err := s.managePlugins(agent, api.PluginParams{}); err != nil || len(status.Layouts[report.ID]) != 1 {
		t.Fatalf("preview not reported: %+v %v", status, err)
	}
	if status, err := s.managePlugins(browser, api.PluginParams{}); err != nil || len(status.Layouts) != 0 {
		t.Fatalf("shared layouts between paired tabs: %+v %v", status, err)
	}
	layout.Mounts = []api.PluginMount{{Surface: "text from the page"}}
	if err := s.reportPlugin(browser, report); err == nil {
		t.Fatal("accepted an unknown surface")
	}
	// A new build has hit nothing yet.
	active = "def"
	if status, err := s.managePlugins(agent, api.PluginParams{}); err != nil || len(status.Errors) != 0 || len(status.Layouts) != 0 {
		t.Fatalf("errors of the build before: %+v %v", status, err)
	}
	s.pluginErrors.prune(time.Now().Add(time.Minute))
	if len(s.pluginErrors.layouts) != 0 {
		t.Fatal("retained stale samples")
	}
	s.deps.PluginSource = ""
	if _, err := s.newPlugin(agent, api.PluginNewParams{ID: "acme.none", Title: "None"}); err == nil {
		t.Fatal("started a plugin on a host with no plugin directory")
	}
}
