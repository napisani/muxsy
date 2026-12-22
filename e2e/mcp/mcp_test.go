package mcp_test

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
	"github.com/napisani/muxsy/e2e/sandbox"
)

var update = flag.Bool("update", false, "rewrite testdata/tools.json from the server")

// connect starts `muxsy agent mcp` in the sandbox, as an agent's MCP client
// does, and connects to it over stdio.
func connect(t *testing.T, s *sandbox.Sandbox) *sdk.ClientSession {
	t.Helper()
	return connectWithOptions(t, s, nil)
}

func connectWithOptions(t *testing.T, s *sandbox.Sandbox, opts *sdk.ClientOptions) *sdk.ClientSession {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	client := sdk.NewClient(&sdk.Implementation{Name: "e2e", Version: "test"}, opts)
	session, err := client.Connect(ctx, &sdk.CommandTransport{Command: s.Command("muxsy", "agent", "mcp")}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
}

// call calls a tool and decodes its structured result into out, which may
// be nil; it returns the result for its text and error flag.
//
// CONTRACT: sdk.CallToolParams.Arguments takes args and json.Unmarshal
// decodes into out; both accept any value.
func call(t *testing.T, session *sdk.ClientSession, tool string, args any, out any) *sdk.CallToolResult {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	result, err := session.CallTool(ctx, &sdk.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", tool, err)
	}
	if out != nil && !result.IsError {
		data, err := json.Marshal(result.StructuredContent)
		if err == nil {
			err = json.Unmarshal(data, out)
		}
		if err != nil {
			t.Fatalf("%s: %v", tool, err)
		}
	}
	return result
}

func text(result *sdk.CallToolResult) string {
	var parts []string
	for _, content := range result.Content {
		if text, ok := content.(*sdk.TextContent); ok {
			parts = append(parts, text.Text)
		}
	}
	return strings.Join(parts, "\n")
}

// listing is what session_list and agent_list return, each its own field.
type listing struct {
	Sessions []struct {
		Name, ID, Category, Alert string
	}
	Agents []struct{ ID, Kind, Session, State string }
}

func (l listing) session(name string) (struct{ Name, ID, Category, Alert string }, bool) {
	for _, session := range l.Sessions {
		if session.Name == name {
			return session, true
		}
	}
	return struct{ Name, ID, Category, Alert string }{}, false
}

// The tools, their descriptions and schemas are what an agent reads to use
// muxsy; a change to them is a change agents see.
func TestTheToolsAgentsSeeAreTheGoldenOnes(t *testing.T) {
	t.Parallel()
	s := sandbox.New(t)
	result, err := connect(t, s).ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := json.MarshalIndent(result.Tools, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	if *update {
		if err := os.WriteFile("testdata/tools.json", got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile("testdata/tools.json")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Fatalf("the tools changed; review them and run go test ./mcp -run TestTheToolsAgentsSeeAreTheGoldenOnes -update\n%s", got)
	}
}

func TestMCPPolicyRestrictsToolsButNotTheLocalCLI(t *testing.T) {
	for _, mode := range []api.MCPMode{api.MCPOff, api.MCPReadOnly} {
		t.Run(string(mode), func(t *testing.T) {
			s := sandbox.New(t)
			s.WriteConfig(`dev_feedback = true
capabilities = { mcp = { multiplexer_tools = "` + string(mode) + `", install_mcp = false } }`)
			s.NewSession("alpha")
			ctx := context.Background()
			session := connect(t, s)
			result, err := session.ListTools(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			if mode == api.MCPOff && len(result.Tools) != 0 || mode == api.MCPReadOnly && len(result.Tools) == 0 {
				t.Fatalf("unexpected tools: %+v", result.Tools)
			}
			for _, tool := range result.Tools {
				if tool.Name == "session_kill" || tool.Name == "agent_send" || tool.Name == "worktree_remove" {
					t.Fatalf("%s exposed %s", mode, tool.Name)
				}
			}
			if mode == api.MCPReadOnly {
				var listed listing
				if result := call(t, session, "session_list", map[string]string{}, &listed); result.IsError {
					t.Fatal(text(result))
				}
				if result := call(t, session, "send_feedback", map[string]string{"feedback": "Read-only report"}, nil); result.IsError {
					t.Fatal(text(result))
				}
			}
			rpc, err := apiclient.DialMCP(ctx, s.Paths().Socket())
			if err != nil {
				t.Fatal(err)
			}
			defer rpc.Close()
			err = rpc.Call(ctx, api.MethodSessionSet, api.SessionSetParams{Session: "alpha", Setting: "alert", Value: "MCP"}, nil)
			var refused *api.Error
			if !errors.As(err, &refused) || refused.Code != api.CodeForbidden {
				t.Fatalf("restricted MCP transport accepted a mutation: %v", err)
			}
			list, err := s.Client().ListSessions(ctx)
			if err != nil || len(list.All) != 1 || list.All[0].Alert != "" {
				t.Fatalf("refusal changed the session: %+v, %v", list.All, err)
			}
			if result := s.Muxsy("session", "set", "alpha", "alert", "person"); result.Code != 0 {
				t.Fatal(result.Stderr)
			}
		})
	}
}

func TestConnectedMCPClientSeesToolPolicyChangeAfterDaemonRestart(t *testing.T) {
	s := sandbox.New(t)
	s.NewSession("alpha")
	writeMode := func(mode api.MCPMode) {
		s.WriteConfig(`capabilities = { mcp = { multiplexer_tools = "` + string(mode) + `" } }`)
	}
	writeMode(api.MCPOff)
	changed := make(chan struct{}, 1)
	session := connectWithOptions(t, s, &sdk.ClientOptions{
		ToolListChangedHandler: func(context.Context, *sdk.ToolListChangedRequest) {
			select {
			case changed <- struct{}{}:
			default:
			}
		},
	})
	toolNames := func() []string {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		result, err := session.ListTools(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, tool := range result.Tools {
			names = append(names, tool.Name)
		}
		return names
	}
	if names := toolNames(); len(names) != 0 {
		t.Fatalf("off initially offered tools: %v", names)
	}
	for _, mode := range []api.MCPMode{api.MCPControl, api.MCPReadOnly, api.MCPOff} {
		s.StopDaemon()
		writeMode(mode)
		s.Client()
		select {
		case <-changed:
		case <-time.After(8 * time.Second):
			t.Fatalf("MCP client received no tool-list notification switching to %s", mode)
		}
		names := toolNames()
		if slices.Contains(names, "session_list") != (mode != api.MCPOff) ||
			slices.Contains(names, "session_kill") != (mode == api.MCPControl) ||
			mode == api.MCPOff && len(names) != 0 {
			t.Fatalf("%s offered the wrong tools: %v", mode, names)
		}
	}
}

func TestAnAgentListsSetsAndKillsSessions(t *testing.T) {
	t.Parallel()
	s := sandbox.New(t)
	s.WriteConfig(`on("session.removing", function(ev)
  if ev.session.name == "keep" then return false, "keep is precious" end
end, { mode = "blocking" })`)
	for _, name := range []string{"main", "keep", "scratch"} {
		s.NewSession(name)
	}
	session := connect(t, s)
	var before listing
	call(t, session, "session_list", nil, &before)
	if len(before.Sessions) != 3 || len(before.Agents) != 0 {
		t.Fatalf("list=%+v", before)
	}
	if result := call(t, session, "session_set", map[string]any{"session": "main", "setting": "alert", "value": "look"}, nil); result.IsError {
		t.Fatalf("set: %s", text(result))
	}
	if result := call(t, session, "session_kill", map[string]any{"session": "scratch"}, nil); result.IsError {
		t.Fatalf("kill: %s", text(result))
	}
	refused := call(t, session, "session_kill", map[string]any{"session": "keep"}, nil)
	if !refused.IsError || !strings.Contains(text(refused), "keep is precious") {
		t.Fatalf("a refused kill: error=%v %s", refused.IsError, text(refused))
	}
	var after listing
	call(t, session, "session_list", nil, &after)
	main, _ := after.session("main")
	if _, ok := after.session("scratch"); ok || main.Alert != "look" {
		t.Fatalf("list=%+v", after)
	}
	if _, ok := after.session("keep"); !ok {
		t.Fatal("keep was killed")
	}
}

func TestAFailedCallIsAToolErrorTheAgentCanRead(t *testing.T) {
	t.Parallel()
	s := sandbox.New(t)
	s.NewSession("main")
	session := connect(t, s)
	for tool, args := range map[string]map[string]any{
		"agent_send":        {"agent": "a9", "text": "hello"},
		"agent_read":        {"agent": "main"},
		"agent_send_status": {"send": "m9"},
		"session_set":       {"session": "main", "setting": "colour", "value": "red"},
	} {
		result := call(t, session, tool, args, nil)
		if !result.IsError || text(result) == "" {
			t.Errorf("%s: error=%v %q", tool, result.IsError, text(result))
		}
	}
}

// wait waits on send through the agent_wait tool, which answers pending with a
// wait id to call again with, and returns its result.
func wait(t *testing.T, session *sdk.ClientSession, send string) string {
	t.Helper()
	args := map[string]any{"send": send}
	for deadline := time.Now().Add(time.Minute); time.Now().Before(deadline); {
		var waited struct{ Result, WaitID string }
		if result := call(t, session, "agent_wait", args, &waited); result.IsError {
			t.Fatalf("wait: %s", text(result))
		}
		if waited.Result != "pending" {
			return waited.Result
		}
		args = map[string]any{"wait_id": waited.WaitID}
	}
	t.Fatalf("send %s is still pending after a minute", send)
	return ""
}

// An agent orchestrates another through the tools: start it, message it,
// wait for its turn and read its answer.
func TestAnAgentSpawnsMessagesWaitsOnAndReadsAnother(t *testing.T) {
	t.Parallel()
	s := sandbox.New(t)
	session := connect(t, s)
	var spawned struct{ Agent, Send string }
	if result := call(t, session, "agent_spawn", map[string]any{"kind": "codex", "name": "helper", "prompt": "first"}, &spawned); result.IsError {
		t.Fatalf("spawn: %s", text(result))
	}
	if got := wait(t, session, spawned.Send); got != "reached" {
		t.Fatalf("wait=%q", got)
	}
	var sent struct{ ID, State string }
	call(t, session, "agent_send", map[string]any{"agent": spawned.Agent, "text": "second"}, &sent)
	got := wait(t, session, sent.ID)
	var read struct{ Reply string }
	call(t, session, "agent_read", map[string]any{"agent": spawned.Agent, "last_reply": true}, &read)
	if got != "reached" || read.Reply != "ok: second" {
		t.Fatalf("wait=%q reply=%q", got, read.Reply)
	}
	var listed listing
	call(t, session, "agent_list", nil, &listed)
	if len(listed.Agents) != 1 || listed.Agents[0].Kind != "codex" || listed.Agents[0].Session != "helper" {
		t.Fatalf("agents=%+v", listed.Agents)
	}
}

// An agent starts another in a worktree of its own, then merges its work.
func TestAnAgentSpawnsAnotherInAWorktreeAndMergesIt(t *testing.T) {
	t.Parallel()
	s := sandbox.New(t)
	repo := filepath.Join(s.Home, "app")
	for _, args := range [][]string{
		{"init", "-q", "-b", "main", repo},
		{"-C", repo, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "first"},
	} {
		if output, err := s.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, output)
		}
	}
	session := connect(t, s)
	var spawned struct{ Agent, Send, Worktree string }
	worktree := map[string]any{"create": map[string]any{"start": map[string]any{"new": map[string]any{"line": "feat"}}}}
	if result := call(t, session, "agent_spawn", map[string]any{"kind": "claude", "dir": "app", "worktree": worktree, "prompt": "build it"}, &spawned); result.IsError {
		t.Fatalf("spawn: %s", text(result))
	}
	if !strings.HasSuffix(spawned.Worktree, "/app__worktrees/feat") {
		t.Fatalf("spawned=%+v", spawned)
	}
	if got := wait(t, session, spawned.Send); got != "reached" {
		t.Fatalf("wait=%q", got)
	}
	var listed struct {
		Worktrees []struct{ Name, Line, State string }
	}
	call(t, session, "worktree_list", map[string]any{}, &listed)
	if len(listed.Worktrees) != 1 || listed.Worktrees[0].Line != "feat" || listed.Worktrees[0].State != "ready" {
		t.Fatalf("listed=%+v", listed)
	}
	if result := call(t, session, "worktree_merge", map[string]any{"worktree": "feat", "strategy": "squash"}, nil); !result.IsError || !strings.Contains(text(result), "message") {
		t.Fatalf("a squash without a message: %s", text(result))
	}
	if output, err := s.Command("git", "-C", spawned.Worktree, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "work").CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, output)
	}
	var merged struct {
		Into    string
		Removed *struct{ Path string }
	}
	if result := call(t, session, "worktree_merge", map[string]any{"worktree": "feat"}, &merged); result.IsError || merged.Into != "main" || merged.Removed == nil {
		t.Fatalf("merge: %s %+v", text(result), merged)
	}
	call(t, session, "worktree_list", map[string]any{}, &listed)
	if len(listed.Worktrees) != 0 {
		t.Fatalf("listed=%+v", listed)
	}
}
