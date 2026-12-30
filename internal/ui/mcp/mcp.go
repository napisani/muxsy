// Package mcp serves muxsy's agent commands to coding agents as MCP tools,
// with a separate best-effort RPC for optional intent. The daemon identifies
// the calling agent from the process tree.
package mcp

import (
	"context"
	"encoding/json"
	"sync/atomic"

	"github.com/google/jsonschema-go/jsonschema"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
)

// Connect reaches the local daemon. Each tool call connects afresh, so the
// server outlives a daemon restart.
type Connect func(context.Context) (*apiclient.Client, error)

// Inventory is the effective MCP policy and the plugin tools it permits.
type Inventory struct {
	api.Capabilities
	Version string
	Plugins api.PluginTools
}

// Server is the MCP server for the daemon connect reaches. dir is where spawn
// starts an agent when the call names no directory; caller is the terminal
// the server runs in, which a session removal moves off the session first.
// The returned updater applies effective policy changes; call it serially.
func Server(ctx context.Context, connect Connect, version, dir string, caller api.Caller, initial Inventory) (*sdk.Server, func(Inventory)) {
	instructions := Instructions
	if initial.MCP.Allows(api.MethodPluginTool) && initial.Plugins.Instructions != "" {
		instructions += "\n\n" + initial.Plugins.Instructions
	}
	server := sdk.NewServer(&sdk.Implementation{Name: "muxsy", Version: version}, &sdk.ServerOptions{
		Instructions: instructions,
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
	addTool(&defs, api.MethodWidgetOpen, &sdk.Tool{InputSchema: widget, Name: "widget_open", Description: "Show a sandboxed widget beside your chat. Read the widgets guide first (docs_read). Supply title and html or template, plus optional JSON data. Include id to update a widget; what you leave out stays, so new data alone is enough, and edits change parts of its HTML. A person's click in it can message you."}, func(ctx context.Context, _ *sdk.CallToolRequest, in api.WidgetOpenParams) (*sdk.CallToolResult, api.WidgetRef, error) {
		return call(ctx, t, func(client *apiclient.Client) (api.WidgetRef, error) { return client.OpenWidget(ctx, in) })
	})
	addTool(&defs, api.MethodWidgetRead, &sdk.Tool{OutputSchema: widgets, Name: "widget_read", Description: "List your Session's widgets, or with id read one: its HTML, data, state, the errors it hit where a person has it open, and versions, the earlier revisions whose HTML is kept. Add revision to read the HTML one of those had; open it again as html to bring it back."}, func(ctx context.Context, _ *sdk.CallToolRequest, in WidgetIn) (*sdk.CallToolResult, api.WidgetList, error) {
		return call(ctx, t, func(client *apiclient.Client) (api.WidgetList, error) {
			return client.ReadWidgets(ctx, api.WidgetReadParams{ID: in.ID, Revision: in.Revision})
		})
	})
	merge, err := jsonschema.For[api.WidgetMergeParams](nil)
	if err != nil {
		// PANICS: An invalid static tool type is a registration bug, as in sdk.AddTool.
		panic(err)
	}
	merge.Properties["patch"] = &jsonschema.Schema{Type: "object", Description: "A JSON merge patch: each key is set to its value, merged when both are objects, and removed when null."}
	delete(merge.Properties, "run")
	state, err := jsonschema.For[api.WidgetState](nil)
	if err != nil {
		// PANICS: An invalid static tool type is a registration bug, as in sdk.AddTool.
		panic(err)
	}
	state.Properties["state"] = &jsonschema.Schema{Type: "object"}
	addTool(&defs, api.MethodWidgetMerge, &sdk.Tool{InputSchema: merge, OutputSchema: state, Name: "widget_state", Description: "Change the state of a widget in your Session without revising it: tick an item, record a result, clear what a person entered. patch is merged into the state and shows at once in every browser that has the widget open. Answers the state after the change."}, func(ctx context.Context, _ *sdk.CallToolRequest, in api.WidgetMergeParams) (*sdk.CallToolResult, api.WidgetState, error) {
		return call(ctx, t, func(client *apiclient.Client) (api.WidgetState, error) { return client.MergeWidgetState(ctx, in) })
	})
	frames, err := jsonschema.For[api.WidgetFramesParams](nil)
	if err != nil {
		// PANICS: An invalid static tool type is a registration bug, as in sdk.AddTool.
		panic(err)
	}
	delete(frames.Properties, "run")
	addTool(&defs, api.MethodWidgetFrames, &sdk.Tool{InputSchema: frames, Name: "widget_frames", Description: "List the browser frames that have a widget of your Session open now: each frame's id, the revision it shows, its size, whether its tab is in front and since when. None means nobody is looking at it."}, func(ctx context.Context, _ *sdk.CallToolRequest, in api.WidgetFramesParams) (*sdk.CallToolResult, api.WidgetFrames, error) {
		return call(ctx, t, func(client *apiclient.Client) (api.WidgetFrames, error) { return client.WidgetFrames(ctx, in) })
	})
	code, err := jsonschema.For[api.WidgetRunParams](nil)
	if err != nil {
		// PANICS: An invalid static tool type is a registration bug, as in sdk.AddTool.
		panic(err)
	}
	delete(code.Properties, "run")
	ran, err := jsonschema.For[api.WidgetRan](nil)
	if err != nil {
		// PANICS: An invalid static tool type is a registration bug, as in sdk.AddTool.
		panic(err)
	}
	ran.Properties["value"] = &jsonschema.Schema{}
	addTool(&defs, api.MethodWidgetRun, &sdk.Tool{InputSchema: code, OutputSchema: ran, Name: "widget_run", Description: "Run code in one open frame of a widget of your Session, on that person's screen, to check what you built: read the DOM, measure an element, call the widget's own functions. code is the body of an async function; what it returns comes back as value. ok false says why there is none: what the code threw, a frame that closed, or no answer in time."}, func(ctx context.Context, _ *sdk.CallToolRequest, in api.WidgetRunParams) (*sdk.CallToolResult, api.WidgetRan, error) {
		return call(ctx, t, func(client *apiclient.Client) (api.WidgetRan, error) { return client.RunInWidget(ctx, in) })
	})
	addTool(&defs, api.MethodWidgetTemplates, &sdk.Tool{Name: "widget_templates", Description: "List the widgets a person saved in their library on this host, by ID and title. Open one with widget_open and its template ID in place of html, with data and a title of your own."}, func(ctx context.Context, _ *sdk.CallToolRequest, _ Empty) (*sdk.CallToolResult, api.WidgetTemplates, error) {
		return call(ctx, t, func(client *apiclient.Client) (api.WidgetTemplates, error) { return client.WidgetTemplates(ctx) })
	})
	var collect atomic.Bool
	server.AddReceivingMiddleware(intentMiddleware(ctx, connect, &collect))
	var current Inventory
	setPolicy := func(next Inventory) {
		if next.Version == current.Version && next.MCP == current.MCP && next.FeedbackCollection == current.FeedbackCollection {
			return
		}
		collect.Store(next.FeedbackCollection)
		var revoked []string
		for _, def := range defs {
			if def.allowed(current.Capabilities) && !def.allowed(next.Capabilities) {
				revoked = append(revoked, def.name)
			}
		}
		if current.Version != next.Version || current.MCP != next.MCP {
			for _, tool := range current.Plugins.Tools {
				revoked = append(revoked, tool.Name)
			}
			server.RemoveTools(revoked...)
			if next.MCP.Allows(api.MethodPluginTool) {
				for _, tool := range next.Plugins.Tools {
					t.addPluginTool(server, tool)
				}
			}
		} else {
			server.RemoveTools(revoked...)
		}
		for _, def := range defs {
			if def.allowed(next.Capabilities) && !def.allowed(current.Capabilities) {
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

func (t tools) addPluginTool(server *sdk.Server, tool api.PluginTool) {
	input := tool.Input
	if len(input) == 0 {
		input = json.RawMessage(`{"type":"object"}`)
	}
	server.AddTool(&sdk.Tool{Name: tool.Name, Description: tool.Description, InputSchema: input}, func(ctx context.Context, request *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
		_, answer, err := call(ctx, t, func(client *apiclient.Client) (api.PluginAnswer, error) {
			return client.CallPluginTool(ctx, api.PluginToolParams{Tool: tool.Name, Input: request.Params.Arguments})
		})
		result := &sdk.CallToolResult{}
		if err != nil {
			result.SetError(err)
		} else {
			result.Content = []sdk.Content{&sdk.TextContent{Text: string(answer.Result)}}
		}
		return result, nil
	})
}

// WidgetIn is widget_read's input.
type WidgetIn struct {
	ID       string `json:"id,omitempty" jsonschema:"a widget of your Session; leave out to list them"`
	Revision uint64 `json:"revision,omitempty" jsonschema:"With id: an earlier revision from versions, to read the HTML it had."`
}

// Empty is a tool's input or output with no fields.
type Empty struct{}
