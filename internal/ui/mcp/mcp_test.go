package mcp_test

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
	"github.com/napisani/muxsy/internal/daemon/daemontest"
	"github.com/napisani/muxsy/internal/mux/muxtest"
	"github.com/napisani/muxsy/internal/ui/mcp"
)

// session is an MCP client connected to a server over a test daemon whose
// session alpha runs a settled Claude, a1.
func session(t *testing.T) (*sdk.ClientSession, *muxtest.Backend) {
	t.Helper()
	backend := muxtest.New(muxtest.Session("$1", "alpha"), muxtest.Session("$2", "beta"))
	backend.SetScreen("%$1", "────\n❯ \n────\n", 2, 1)
	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, daemontest.Deps(t, backend, nil))
	report(t, paths, `{"v":1,"agent":"claude","session":"s1","pane":"%$1","event":"SessionStart","detail":"startup"}`)
	connect := func(ctx context.Context) (*apiclient.Client, error) { return apiclient.Dial(ctx, paths.Socket()) }
	server, _ := mcp.Server(t.Context(), connect, "test", t.TempDir(), api.Caller{}, mcp.Inventory{Capabilities: api.Capabilities{MCP: api.MCPControl}})
	serverEnd, clientEnd := sdk.NewInMemoryTransports()
	ctx := context.Background()
	if _, err := server.Connect(ctx, serverEnd, nil); err != nil {
		t.Fatal(err)
	}
	client, err := sdk.NewClient(&sdk.Implementation{Name: "test"}, nil).Connect(ctx, clientEnd, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	return client, backend
}

func report(t *testing.T, paths apiclient.Paths, line string) {
	t.Helper()
	client := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		var dialer net.Dialer
		return dialer.DialContext(ctx, "unix", paths.Socket())
	}}}
	response, err := client.Post("http://muxsy"+api.AgentPath, "application/x-ndjson", strings.NewReader(line+"\n"))
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
}

// use calls a tool and decodes what it returned into out; it fails t when
// the call fails or the tool reports an error.
//
// CONTRACT: sdk.CallToolParams.Arguments takes arguments and json.Unmarshal
// decodes into out; both accept any value.
func use(t *testing.T, client *sdk.ClientSession, tool string, arguments any, out any) {
	t.Helper()
	result, err := client.CallTool(context.Background(), &sdk.CallToolParams{Name: tool, Arguments: arguments})
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError {
		t.Fatalf("%s: %s", tool, text(result))
	}
	data, _ := json.Marshal(result.StructuredContent)
	if err := json.Unmarshal(data, out); err != nil {
		t.Fatalf("%s: %v in %s", tool, err, data)
	}
}

func text(result *sdk.CallToolResult) string {
	var parts []string
	for _, content := range result.Content {
		if text, ok := content.(*sdk.TextContent); ok {
			parts = append(parts, text.Text)
		}
	}
	return strings.Join(parts, " ")
}

func TestTheToolsAreTheAgentCommands(t *testing.T) {
	client, _ := session(t)
	listed, err := client.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range listed.Tools {
		names = append(names, tool.Name)
		if tool.Description == "" {
			t.Errorf("%s has no description", tool.Name)
		}
	}
	slices.Sort(names)
	want := []string{
		"agent_fork", "agent_kinds", "agent_list", "agent_log", "agent_models", "agent_queue", "agent_read", "agent_resume", "agent_send", "agent_send_status", "agent_skills", "agent_spawn",
		"agent_stopped", "agent_wait",
		"automation_add", "automation_list", "automation_pause", "automation_remove", "automation_report", "automation_resume", "automation_run", "automation_runs", "automation_update",
		"config_reload", "config_show", "config_types", "config_validate", "docs_list", "docs_read", "doctor", "host_pairings", "mesh_status", "plugin_list", "plugin_new", "repo_list", "repo_status",
		"session_kill", "session_list", "session_set", "widget_frames", "widget_open", "widget_read", "widget_run", "widget_state", "widget_templates",
		"worktree_adopt", "worktree_create", "worktree_list", "worktree_merge", "worktree_prune", "worktree_remove",
	}
	if !slices.Equal(names, want) {
		t.Fatalf("tools=%v", names)
	}
}

func TestAnAgentCanListSendWaitAndRead(t *testing.T) {
	client, backend := session(t)
	var sessions mcp.Sessions
	use(t, client, "session_list", nil, &sessions)
	if len(sessions.Sessions) != 2 {
		t.Fatalf("sessions=%+v", sessions)
	}
	for _, listed := range sessions.Sessions {
		runsClaude := slices.Equal(listed.Facets[api.FacetKind], []string{"claude"})
		if !slices.Equal(listed.Facets[api.FacetHost], []string{api.LocalHost}) || runsClaude != (listed.Name == "alpha") {
			t.Fatalf("%s's facets, with its agent's: %v", listed.Name, listed.Facets)
		}
	}
	var listed mcp.Agents
	use(t, client, "agent_list", nil, &listed)
	if len(listed.Agents) != 1 {
		t.Fatalf("agents=%+v", listed)
	}
	a := listed.Agents[0]
	if a.Since.IsZero() || a.ID != "a1" || a.Identity != "g1" || a.Kind != "claude" || a.Session != "alpha" || a.State != "settled" || a.Features == nil {
		t.Fatalf("agents=%+v", listed)
	}
	var sent mcp.Sent
	use(t, client, "agent_send", map[string]any{"agent": "a1", "text": "run the tests"}, &sent)
	if sent.ID != "m1" || sent.Agent != "a1" || sent.State != "queued" {
		t.Fatalf("sent=%+v", sent)
	}
	var status mcp.Sent
	use(t, client, "agent_send_status", map[string]any{"send": "m1"}, &status)
	if status.ID != "m1" {
		t.Fatalf("status=%+v", status)
	}
	var waited api.WaitResult
	use(t, client, "agent_wait", map[string]any{"send": "m1", "timeout_seconds": 0}, &waited)
	if waited.Result != api.WaitTimedOut || waited.WaitID == "" {
		t.Fatalf("waited=%+v", waited)
	}
	backend.SetScreen("%$1", "⏺ \x1b]52;c;eA==\x07Done.\n────\n❯ \n────\n", 2, 2)
	var read api.ReadResult
	use(t, client, "agent_read", map[string]any{"agent": "alpha"}, &read)
	if !strings.HasPrefix(read.Screen, "⏺ ") || !strings.Contains(read.Screen, "Done.") || strings.ContainsAny(read.Screen, "\x1b\x07") {
		t.Fatalf("read=%q: an agent's screen reaches the caller without control characters", read.Screen)
	}
}

func TestSettingAndKillingASession(t *testing.T) {
	client, backend := session(t)
	use(t, client, "session_set", map[string]any{"session": "beta", "setting": "category", "value": "PR"}, &struct{}{})
	var killed mcp.Killed
	use(t, client, "session_kill", map[string]any{"session": "beta"}, &killed)
	if !slices.Contains(backend.Operations, "kill $2") {
		t.Fatalf("operations=%q", backend.Operations)
	}
}

func TestASpawnStartsInTheServersDirectoryByDefault(t *testing.T) {
	client, backend := session(t)
	var started struct {
		Agent string `json:"agent"`
		Dir   string `json:"dir"`
	}
	use(t, client, "agent_spawn", map[string]any{"kind": "pi", "name": "helper"}, &started)
	if started.Agent == "" || started.Dir == "" || backend.Created[len(backend.Created)-1].Dir != started.Dir {
		t.Fatalf("started=%+v created=%+v", started, backend.Created)
	}
}

func TestAFailedCallIsAToolErrorTheAgentCanRead(t *testing.T) {
	client, _ := session(t)
	result, err := client.CallTool(context.Background(), &sdk.CallToolParams{Name: "agent_send", Arguments: map[string]any{"agent": "a9", "text": "hi"}})
	if err != nil || !result.IsError || !strings.Contains(text(result), `"a9"`) {
		t.Fatalf("result=%s err=%v", text(result), err)
	}
}

func TestADaemonOnAnotherMajorVersionIsAToolErrorThatSaysSo(t *testing.T) {
	mismatch := &api.MismatchError{Client: api.Current, Daemon: api.Protocol{Major: api.Current.Major + 1}}
	connect := func(context.Context) (*apiclient.Client, error) { return nil, mismatch }
	serverEnd, clientEnd := sdk.NewInMemoryTransports()
	ctx := context.Background()
	server, _ := mcp.Server(t.Context(), connect, "test", t.TempDir(), api.Caller{}, mcp.Inventory{Capabilities: api.Capabilities{MCP: api.MCPControl}})
	if _, err := server.Connect(ctx, serverEnd, nil); err != nil {
		t.Fatal(err)
	}
	client, err := sdk.NewClient(&sdk.Implementation{Name: "test"}, nil).Connect(ctx, clientEnd, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	result, err := client.CallTool(ctx, &sdk.CallToolParams{Name: "session_list"})
	if err != nil || !result.IsError || text(result) != mismatch.Error() {
		t.Fatalf("result=%q err=%v", text(result), err)
	}
}

func TestAnAgentIsToldHowTheToolsFitTogether(t *testing.T) {
	client, _ := session(t)
	if got := client.InitializeResult().Instructions; got != mcp.Instructions {
		t.Fatalf("instructions=%q", got)
	}
	listed, err := client.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	words := regexp.MustCompile(`[a-z_]+`).FindAllString(mcp.Instructions, -1)
	for _, tool := range listed.Tools {
		if !slices.Contains(words, tool.Name) {
			t.Errorf("no workflow for %s in MCP instructions", tool.Name)
		}
	}
}
