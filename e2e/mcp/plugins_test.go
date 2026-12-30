package mcp_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/e2e/sandbox"
)

func TestAPluginPublishesToolsAndScheduleUntilDisabled(t *testing.T) {
	t.Parallel()
	s := sandbox.New(t)
	src := t.TempDir()
	config := func(enabled bool) {
		s.WriteConfig(fmt.Sprintf(`capabilities={web=true}
 web={default_web_ui=true,plugin_source=%q}
 plugins={["acme.live"]={tools=%t,settings={team="ops"}}}`, src, enabled))
	}
	config(true)
	s.NewSession("main")
	client := connect(t, s)
	const name = "acme__live__check"
	waitFor := func(want bool) {
		t.Helper()
		s.Eventually(8*time.Second, func() (bool, string) {
			list, err := client.ListTools(t.Context(), nil)
			if err != nil {
				return false, err.Error()
			}
			for _, tool := range list.Tools {
				if tool.Name == name {
					return want, "still offered"
				}
			}
			return !want, "missing " + name
		})
	}
	waitFor(false)
	dir := filepath.Join(src, "acme.live")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	write := func(file, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, file), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("plugin.json", `{"id":"acme.live","sdk":1,"backend":"backend.lua"}`)
	if err := os.Mkdir(filepath.Join(dir, "docs"), 0700); err != nil {
		t.Fatal(err)
	}
	write("docs/usage.md", "# Check\n\n## Options\nCheck a team.\n## Other\nOther.")
	write("README.md", "# Live\n\nUse check to see the team.")
	const source = `local p=...
 p.instructions("Check the active team.")
 p.tool("check",{description="Check team.",input={type="object",required={"team"},properties={team={type="string"}}}},function(input,who)
   assert(who.kind=="agent")
   p.muxsy.call("session.set",{session="main",setting="alert",value=input.team})
   return p.settings.team..":"..input.team
 end)
 p.schedule("refresh",{every="5m"},function(occ) p.store.set("ran",occ.trigger) end)
 p.operation("last",{},function() return p.store.get("ran") end)
 p.operation("forbidden",{},function() return p.muxsy.call("agent.mark",{}) end)
 p.on("session.created",function(ev) p.store.set("heard",ev.event) end)
 p.operation("heard",{},function() return p.store.get("heard") end)`
	write("backend.lua", source)
	waitFor(true)
	if !strings.Contains(connect(t, s).InitializeResult().Instructions, "Check the active team.") {
		t.Fatal("missing plugin instructions")
	}
	var guide api.Doc
	if got := call(t, client, "docs_read", api.DocsReadParams{Doc: "acme.live"}, &guide); got.IsError || !strings.Contains(guide.Text, "Use check") {
		t.Fatal(text(got))
	}
	if got := call(t, client, "docs_read", api.DocsReadParams{Doc: "acme.live/usage", Section: "options"}, &guide); got.IsError || guide.Text != "## Options\nCheck a team.\n" {
		t.Fatal(text(got))
	}
	if got := call(t, client, name, nil, nil); !got.IsError {
		t.Fatalf("schema ignored: %s", text(got))
	}
	if got := call(t, client, name, map[string]string{"team": "blue"}, nil); got.IsError || text(got) != `"ops:blue"` {
		t.Fatal(text(got))
	}
	apiClient := s.Client()
	entries, err := apiClient.AuditQuery(t.Context(), api.AuditFilter{Agent: "acme.live"})
	if err != nil || !slices.ContainsFunc(entries, func(e api.AuditEntry) bool { return e.Action == api.MethodSessionSet && e.Kind == "plugin" }) {
		t.Fatalf("audit: %+v %v", entries, err)
	}
	if got := s.Muxsy("plugins", "call", "acme.live", "forbidden"); got.Code == 0 || !strings.Contains(got.Stderr, "person") {
		t.Fatalf("agent.mark: %+v", got)
	}
	if got := s.Muxsy("automation", "run", "acme.live.refresh"); got.Code != 0 {
		t.Fatalf("run: %+v", got)
	}
	s.Eventually(5*time.Second, func() (bool, string) {
		got := s.Muxsy("plugins", "call", "acme.live", "last")
		return got.Code == 0 && strings.Contains(got.Stdout, "manual"), fmt.Sprintf("%+v", got)
	})
	if _, err := apiClient.CreateSession(t.Context(), api.SessionCreateParams{Name: "another"}); err != nil {
		t.Fatal(err)
	}
	s.Eventually(5*time.Second, func() (bool, string) {
		got := s.Muxsy("plugins", "call", "acme.live", "heard")
		return got.Code == 0 && strings.Contains(got.Stdout, "session.created"), fmt.Sprintf("%+v", got)
	})
	config(false)
	if got := s.Muxsy("config", "reload"); got.Code != 0 {
		t.Fatalf("reload: %+v", got)
	}
	waitFor(false)
	config(true)
	if got := s.Muxsy("config", "reload"); got.Code != 0 {
		t.Fatalf("reload: %+v", got)
	}
	waitFor(true)
	write("backend.lua", "error('failed candidate')")
	s.Eventually(6*time.Second, func() (bool, string) {
		var status api.PluginStatus
		got := call(t, client, "plugin_list", nil, &status)
		return !got.IsError && len(status.Plugins) == 1 && strings.Contains(status.Plugins[0].Problem, "failed candidate") && status.Backends["acme.live"].Generation == status.Plugins[0].Active, text(got)
	})
	if got := s.Muxsy("plugins", "disable", "acme.live"); got.Code != 0 {
		t.Fatalf("disable: %+v", got)
	}
	waitFor(false)
	if _, err := apiClient.CallPluginTool(t.Context(), api.PluginToolParams{Tool: name, Input: json.RawMessage(`{"team":"blue"}`)}); err == nil {
		t.Fatal("disabled plugin still answers")
	}
}
