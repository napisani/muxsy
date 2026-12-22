// Package mcp serves muxsy's agent commands to coding agents as MCP tools,
// with a separate best-effort RPC for optional intent. The daemon identifies
// the calling agent from the process tree.
package mcp

import (
	"context"
	"sync/atomic"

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
	addAgentTools(&defs, t)
	addWorktreeTools(&defs, t)
	addAutomationTools(&defs, t)
	addFeedbackTool(&defs, t)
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

// Empty is a tool's input or output with no fields.
type Empty struct{}
