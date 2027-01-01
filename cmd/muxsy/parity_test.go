package main

import (
	"bytes"
	"context"
	"slices"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
	"github.com/napisani/muxsy/internal/ui/cli"
	"github.com/napisani/muxsy/internal/ui/mcp"
)

// surface is how one daemon method reaches people or agents: the commands or
// tools that call it, or why none does.
type surface struct {
	names   []string
	omitted string
}

func on(names ...string) surface { return surface{names: names} }

func omit(why string) surface { return surface{omitted: why} }

// parity is every daemon method, with the CLI commands and MCP tools that
// call it. A method one of them leaves out says why, so a gap is a choice
// someone made rather than drift.
var parity = []struct {
	method   string
	cli, mcp surface
}{
	{api.MethodConfigShow, on("config path", "config show"), on("config_show")},
	{api.MethodConfigValidate, on("config validate"), on("config_validate")},
	{api.MethodConfigReload, on("config reload"), on("config_reload")},
	{api.MethodConfigTypes, omit("config types generates the same declarations offline"), on("config_types")},
	{api.MethodDocsList, on("docs"), on("docs_list")},
	{api.MethodDocsRead, on("docs", "plugins"), on("docs_read")},
	{api.MethodSessionList, on("session list", "agent list"), on("session_list", "agent_list")},
	{api.MethodSessionSwitch, omit("the picker moves a person's terminal"), omit("an agent never moves a person's terminal")},
	{api.MethodSessionCreate, omit("sessions come from tmux, agent spawn or worktree create"), omit("agent_spawn makes an agent's session")},
	{api.MethodSessionRemove, on("session kill"), on("session_kill")},
	{api.MethodSessionSet, on("session set"), on("session_set")},
	{api.MethodSessionEnrich, omit("the picker's project and pull request lookups"), omit("the picker's project and pull request lookups")},
	{api.MethodRefreshMetadata, omit("interactive metadata refresh"), omit("interactive metadata refresh")},
	{api.MethodSessionRecover, omit("Sessions offers interactive recovery"), omit("only a person recovers failed launches")},
	{api.MethodSessionPreview, omit("the picker's preview; agent read shows an agent's screen"), omit("agent_read shows an agent's screen")},
	{api.MethodSessionFiles, omit("browser file explorer"), omit("browser file explorer")},
	{api.MethodSessionFile, omit("browser file explorer"), omit("browser file explorer")},
	{api.MethodSessionSearch, omit("browser file explorer"), omit("browser file explorer")},
	{api.MethodSessionCancelSearch, omit("browser file explorer"), omit("browser file explorer")},
	{api.MethodSessionChanges, omit("browser renders patch data"), omit("browser renders patch data")},
	{api.MethodSessionDiff, omit("the local picker opens the configured viewer"), omit("only the person's local picker needs the live conversation")},
	{api.MethodSubscribe, omit("a stream for long-lived clients: the picker and other hosts' daemons"), omit("a stream for long-lived clients")},
	{api.MethodWebPlugins, on("plugins"), on("plugin_list")},
	{api.MethodPluginNew, on("plugins"), on("plugin_new")},
	{api.MethodPluginCall, on("plugins"), omit("plugins expose agent-facing actions separately with plugin.tool")},
	{api.MethodPluginTools, omit("internal MCP inventory"), omit("discovers the live tools at connection and reload")},
	{api.MethodPluginTool, omit("plugins expose CLI operations separately"), omit("each registered tool has its own dynamic name")},
	{api.MethodPluginReport, omit("a browser reports what a plugin hit"), omit("a browser reports what a plugin hit")},
	{api.MethodWidgetOpen, on("widget"), on("widget_open")},
	{api.MethodWidgetUse, omit("paired browser decision"), omit("paired browser decision")},
	{api.MethodWidgetRead, on("widget"), on("widget_read")},
	{api.MethodWidgetReport, omit("a browser reports what a widget hit"), omit("a browser reports what a widget hit")},
	{api.MethodWidgetTemplates, on("widget"), on("widget_templates")},
	{api.MethodWidgetList, omit("browser widget view"), omit("browser widget view")},
	{api.MethodWidgetSave, omit("paired browser decision"), omit("paired browser decision")},
	{api.MethodWidgetRemove, omit("paired browser decision"), omit("paired browser decision")},
	{api.MethodWidgetLibraryRemove, omit("paired browser decision"), omit("paired browser decision")},
	{api.MethodWidgetState, omit("browser widget state"), omit("browser widget state")},
	{api.MethodWidgetMerge, omit("an agent changes a widget's state over MCP; a person uses the widget"), on("widget_state")},
	{api.MethodWidgetFrames, omit("an agent checks its widget over MCP"), on("widget_frames")},
	{api.MethodWidgetRun, omit("an agent checks its widget over MCP"), on("widget_run")},
	{api.MethodWidgetAttend, omit("a browser holds this for each frame it shows"), omit("a browser holds this for each frame it shows")},
	{api.MethodWidgetAnswer, omit("a browser answers the code a frame ran"), omit("a browser answers the code a frame ran")},
	{api.MethodWidgetPin, omit("paired browser decision"), omit("paired browser decision")},
	{api.MethodWidgetPinned, omit("the browser's Home page"), omit("the browser's Home page")},
	{api.MethodWidgetUnpin, omit("paired browser decision"), omit("paired browser decision")},
	{api.MethodUIFeedback, omit("developer feedback from paired browsers only"), omit("developer feedback from paired browsers only")},
	{api.MethodUIConfig, omit("read directly by UI clients"), omit("read directly by UI clients")},
	{api.MethodUIGet, omit("a client's own settings, kept for it"), omit("a client's own settings, kept for it")},
	{api.MethodUISet, omit("a client's own settings, kept for it"), omit("a client's own settings, kept for it")},
	{api.MethodPairCreate, on("host pair", "web"), omit("pairing a host or a browser is a person's decision")},
	{api.MethodPairList, on("host pairings"), on("host_pairings")},
	{api.MethodPairRevoke, on("host revoke"), omit("pairing a host is a person's decision")},
	{api.MethodSessionCheckout, omit("serves other hosts' daemons"), omit("serves other hosts' daemons")},
	{api.MethodSessionCache, omit("serves other hosts' daemons"), omit("serves other hosts' daemons")},
	{api.MethodClientRegister, omit("muxsy internal attach-client calls it for a host window"), omit("host windows only")},
	{api.MethodClientSwitch, omit("one daemon asks another"), omit("one daemon asks another")},
	{api.MethodSend, on("agent send"), on("agent_send")},
	{api.MethodSendStatus, omit("agent wait --timeout 0 says where a send stands"), on("agent_send_status")},
	{api.MethodQueue, on("agent queue"), on("agent_queue")},
	{api.MethodUnsend, on("agent unsend"), omit("only a person removes a queued message")},
	{api.MethodWait, on("agent wait"), on("agent_wait")},
	{api.MethodRead, on("agent read"), on("agent_read")},
	{api.MethodHistory, omit("the picker's preview and the page draw a conversation; agent read has the last reply"), omit("agent_read has the last reply")},
	{api.MethodInput, on("agent input"), omit("a person answers an agent's dialogs; agents may not (ADR 0020)")},
	{api.MethodMark, on("agent mark"), omit("a person's triage of their inbox: an agent never marks its user's agents (ADR 0027)")},
	{api.MethodSpawn, on("agent spawn"), on("agent_spawn")},
	{api.MethodFork, on("agent fork"), on("agent_fork")},
	{api.MethodStopped, on("agent stopped"), on("agent_stopped")},
	{api.MethodResume, on("agent resume"), on("agent_resume")},
	{api.MethodRestart, omit("the local picker restarts an agent in its pane"), omit("only a person can restart a running agent")},
	{api.MethodAgentKinds, omit("agent spawn takes the kind; the picker offers the list"), on("agent_kinds")},
	{api.MethodAgentModels, on("agent models"), on("agent_models")},
	{api.MethodAgentSkills, omit("catalog for prompt completion"), on("agent_skills")},
	{api.MethodAuditQuery, on("agent log"), on("agent_log")},
	{api.MethodFeedbackSubmit, on("feedback"), on("send_feedback")},
	{api.MethodFeedbackIntent, omit("intent is agent-supplied MCP telemetry"), omit("the adapter records optional intent for every tool, not a standalone tool")},
	{api.MethodRepoList, on("repo list"), on("repo_list")},
	{api.MethodRepoStatus, on("repo status"), on("repo_status")},
	{api.MethodRepoTrust, on("repo trust"), omit("trusting a repo's code is a person's decision")},
	{api.MethodRepoOpen, omit("the New forms open a separate session with a checkout fallback"), omit("agents request an explicit worktree with agent_spawn")},
	{api.MethodWorktreeList, on("worktree list"), on("worktree_list")},
	{api.MethodWorktreeCreate, on("worktree create"), on("worktree_create")},
	{api.MethodWorktreeRemove, on("worktree remove"), on("worktree_remove")},
	{api.MethodWorktreeMerge, on("worktree merge"), on("worktree_merge")},
	{api.MethodWorktreeAdopt, on("worktree adopt"), on("worktree_adopt")},
	{api.MethodWorktreePrune, on("worktree prune"), on("worktree_prune")},
	{api.MethodWorktreeSetup, omit("muxsy worktree setup, in cmd/muxsy, runs it in this terminal"), omit("interactive retries require a terminal and can attest review of fork code")},
	{api.MethodWorktreeSetupDone, omit("muxsy internal worktree-setup reports it"), omit("setup runs in the worktree's own pane")},
	{api.MethodAutomationAdd, on("automation add"), on("automation_add")},
	{api.MethodAutomationUpdate, on("automation update"), on("automation_update")},
	{api.MethodAutomationReport, on("automation report"), on("automation_report")},
	{api.MethodAutomationRemove, on("automation remove"), on("automation_remove")},
	{api.MethodAutomationSet, on("automation pause", "automation resume"), on("automation_pause", "automation_resume")},
	{api.MethodAutomationRun, on("automation run"), on("automation_run")},
	{api.MethodAutomationList, on("automation list"), on("automation_list")},
	{api.MethodAutomationRuns, on("automation runs"), on("automation_runs")},
	{api.MethodRestoreRun, on("restore"), omit("rebuilding a host's sessions is a person's decision, and an agent runs in a pane the restore would not have made")},
	{api.MethodRestoreDiscard, on("restore"), omit("a person decides which saved layout to keep")},
	{api.MethodMeshStatus, omit("mesh status also runs before daemon startup, using the same SSH checks"), on("mesh_status")},
	{api.MethodHostCheck, on("doctor"), on("doctor")},
}

func TestEveryMethodCommandAndToolIsInTheParityTable(t *testing.T) {
	commands := make(map[string]bool)
	for _, command := range cli.Commands {
		commands[command.Name()] = true
	}
	tools := mcpTools(t)
	covered := map[string]map[string]bool{"command": {}, "tool": {}}
	methods := make(map[string]bool)
	for _, row := range parity {
		if methods[row.method] {
			t.Errorf("%s has two rows", row.method)
		}
		methods[row.method] = true
		if len(row.cli.names) > 0 && len(row.mcp.names) == 0 {
			switch row.method {
			case api.MethodInput, api.MethodMark, api.MethodUnsend, api.MethodWebPlugins, api.MethodPluginCall,
				api.MethodPairCreate, api.MethodPairRevoke, api.MethodRepoTrust,
				api.MethodRestoreRun, api.MethodRestoreDiscard:
			default:
				t.Errorf("%s needs an MCP workflow or an explicit human-only decision", row.method)
			}
		}
		if len(row.mcp.names) > 0 && !api.MCPControl.Allows(row.method) {
			t.Errorf("%s tools cannot reach the daemon", row.method)
		}
		for kind, side := range map[string]surface{"command": row.cli, "tool": row.mcp} {
			exists := commands
			if kind == "tool" {
				exists = tools
			}
			switch {
			case len(side.names) == 0 && side.omitted == "":
				t.Errorf("%s names no %s and says no reason", row.method, kind)
			case len(side.names) > 0 && side.omitted != "":
				t.Errorf("%s names a %s and also omits one", row.method, kind)
			}
			for _, name := range side.names {
				if !exists[name] {
					t.Errorf("%s names the %s %q, which does not exist", row.method, kind, name)
				}
				covered[kind][name] = true
			}
		}
	}
	for _, method := range api.Methods {
		if !methods[method] {
			t.Errorf("the daemon method %s has no row: add one, with the command and tool that call it or why none does", method)
		}
	}
	for method := range methods {
		if !slices.Contains(api.Methods, method) {
			t.Errorf("the row for %s names no daemon method", method)
		}
	}
	for command := range commands {
		if !covered["command"][command] {
			t.Errorf("the command `muxsy %s` is in no row: name it beside the method it calls", command)
		}
	}
	for tool := range tools {
		if !covered["tool"][tool] {
			t.Errorf("the MCP tool %s is in no row: name it beside the method it calls", tool)
		}
	}
}

func TestEveryCLICommandHasDiscoverableHelp(t *testing.T) {
	for _, command := range cli.Commands {
		var parent, leaf bytes.Buffer
		name := strings.Fields(command.Name())
		if !cli.PrintRequestedHelp(&parent, append(strings.Fields(command.Noun), "--help")) || !strings.Contains(parent.String(), "  "+command.Verb+" ") {
			t.Errorf("%s missing from parent help", command.Name())
		}
		if !cli.PrintRequestedHelp(&leaf, append(name, "--help")) || !strings.HasPrefix(leaf.String(), "usage: muxsy "+command.Name()) {
			t.Errorf("no help for %s", command.Name())
		}
	}
}

// mcpTools are the MCP server's tools, by name.
func mcpTools(t *testing.T) map[string]bool {
	t.Helper()
	connect := func(context.Context) (*apiclient.Client, error) { return nil, context.Canceled }
	serverEnd, clientEnd := sdk.NewInMemoryTransports()
	ctx := context.Background()
	server, _ := mcp.Server(t.Context(), connect, "test", t.TempDir(), api.Caller{}, mcp.Inventory{Capabilities: api.Capabilities{MCP: api.MCPControl, FeedbackCollection: true}})
	if _, err := server.Connect(ctx, serverEnd, nil); err != nil {
		t.Fatal(err)
	}
	client, err := sdk.NewClient(&sdk.Implementation{Name: "test"}, nil).Connect(ctx, clientEnd, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	listed, err := client.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	tools := make(map[string]bool)
	for _, tool := range listed.Tools {
		tools[tool.Name] = true
	}
	return tools
}
