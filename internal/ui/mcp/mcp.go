// Package mcp serves muxsy's agent commands to coding agents as MCP tools,
// with a separate best-effort RPC for optional intent. The daemon identifies
// the calling agent from the process tree.
package mcp

import (
	"context"
	"sync/atomic"

	"github.com/google/jsonschema-go/jsonschema"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
)

// Connect reaches the local daemon. Each tool call connects afresh, so the
// server outlives a daemon restart.
type Connect func(context.Context) (*apiclient.Client, error)

// Server is the MCP server for the daemon connect reaches. dir is where spawn
// starts an agent when the call names no directory; caller is the terminal
// the server runs in, which a session removal moves off the session first.
// The returned updater applies effective policy changes; call it serially.
func Server(ctx context.Context, connect Connect, version, dir string, caller api.Caller, initial api.Capabilities) (*sdk.Server, func(api.Capabilities)) {
	server := sdk.NewServer(&sdk.Implementation{Name: "muxsy", Version: version}, &sdk.ServerOptions{
		Instructions: Instructions,
		Capabilities: &sdk.ServerCapabilities{
			Logging: &sdk.LoggingCapabilities{},
			Tools:   &sdk.ToolCapabilities{ListChanged: true},
		},
	})
	t := tools{connect: connect, dir: dir, caller: caller}
	var defs []toolRegistration
	addSessionTools(&defs, t)
	addHostTools(&defs, t)
	addAgentTools(&defs, t)
	addWorktreeTools(&defs, t)
	addAutomationTools(&defs, t)
	addFeedbackTool(&defs, t)
	widget, err := jsonschema.For[api.WidgetOpenParams](nil)
	if err != nil {
		// PANICS: An invalid static tool type is a registration bug, as in sdk.AddTool.
		panic(err)
	}
	// RawMessage carries JSON itself, not the byte array inferred by the SDK.
	widget.Properties["data"] = &jsonschema.Schema{Description: "JSON input available as snapshot.data."}
	delete(widget.Properties, "run")
	widgets, err := jsonschema.For[api.WidgetList](nil)
	if err != nil {
		// PANICS: An invalid static tool type is a registration bug, as in sdk.AddTool.
		panic(err)
	}
	for _, name := range []string{"data", "state"} {
		widgets.Properties["widgets"].Items.Properties[name] = &jsonschema.Schema{}
	}
	addTool(&defs, api.MethodWidgetOpen, &sdk.Tool{InputSchema: widget, Name: "widget_open", Description: "Show a sandboxed widget beside your chat. Supply title and html or template, plus optional JSON data. Include id to update a widget; what you leave out stays, so new data alone is enough, and edits change parts of its HTML. A person's click in it can message you."}, func(ctx context.Context, _ *sdk.CallToolRequest, in api.WidgetOpenParams) (*sdk.CallToolResult, api.WidgetRef, error) {
		return call(ctx, t, func(client *apiclient.Client) (api.WidgetRef, error) { return client.OpenWidget(ctx, in) })
	})
	addTool(&defs, api.MethodWidgetRead, &sdk.Tool{OutputSchema: widgets, Name: "widget_read", Description: "List your Session's widgets, or with id read one: its HTML, data, state, and the errors it hit where a person has it open."}, func(ctx context.Context, _ *sdk.CallToolRequest, in WidgetIn) (*sdk.CallToolResult, api.WidgetList, error) {
		return call(ctx, t, func(client *apiclient.Client) (api.WidgetList, error) {
			return client.ReadWidgets(ctx, api.WidgetReadParams{ID: in.ID})
		})
	})
	addTool(&defs, api.MethodWidgetTemplates, &sdk.Tool{Name: "widget_templates", Description: "List reusable widget template IDs and titles on this host."}, func(ctx context.Context, _ *sdk.CallToolRequest, _ Empty) (*sdk.CallToolResult, api.WidgetTemplates, error) {
		return call(ctx, t, func(client *apiclient.Client) (api.WidgetTemplates, error) { return client.WidgetTemplates(ctx) })
	})
	var collect atomic.Bool
	server.AddReceivingMiddleware(intentMiddleware(ctx, connect, &collect))
	var current api.Capabilities
	setPolicy := func(next api.Capabilities) {
		if next.MCP == current.MCP && next.FeedbackCollection == current.FeedbackCollection {
			return
		}
		collect.Store(next.FeedbackCollection)
		var revoked []string
		for _, def := range defs {
			if def.allowed(current) && !def.allowed(next) {
				revoked = append(revoked, def.name)
			}
		}
		server.RemoveTools(revoked...)
		for _, def := range defs {
			if def.allowed(next) && !def.allowed(current) {
				def.register(server)
			}
		}
		current = next
	}
	setPolicy(initial)
	return server, setPolicy
}

// tools are the handlers of every tool, grouped by noun as the CLI's
// commands are: session_*, agent_*, worktree_*, automation_*.
type tools struct {
	connect Connect
	dir     string
	caller  api.Caller
}

type toolRegistration struct {
	method, name string
	register     func(*sdk.Server)
}

func (d toolRegistration) allowed(policy api.Capabilities) bool {
	return policy.MCP.Allows(d.method) && (d.method != api.MethodFeedbackSubmit || policy.FeedbackCollection)
}

func addTool[In, Out any](defs *[]toolRegistration, method string, tool *sdk.Tool, handler sdk.ToolHandlerFor[In, Out]) {
	*defs = append(*defs, toolRegistration{
		method: method, name: tool.Name,
		register: func(server *sdk.Server) { sdk.AddTool(server, tool, handler) },
	})
}

// call runs do on a connection of its own.
func call[Out any](ctx context.Context, t tools, do func(*apiclient.Client) (Out, error)) (*sdk.CallToolResult, Out, error) {
	client, err := t.connect(ctx)
	if err != nil {
		var zero Out
		return nil, zero, err
	}
	defer client.Close()
	out, err := do(client)
	return nil, out, err
}

// WidgetIn is widget_read's input.
type WidgetIn struct {
	ID string `json:"id,omitempty" jsonschema:"a widget of your Session; leave out to list them"`
}

// Empty is a tool's input or output with no fields.
type Empty struct{}
