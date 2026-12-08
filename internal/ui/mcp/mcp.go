// Package mcp serves muxsy's agent commands to coding agents as MCP tools,
// each one call to the local daemon. The daemon tells which agent is calling
// from the process tree, so the server says nothing about who it serves.
package mcp

import (
	"context"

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
func Server(connect Connect, version, dir string, caller api.Caller, initial api.MCPMode) (*sdk.Server, func(api.MCPMode)) {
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
	var mode api.MCPMode
	setMode := func(next api.MCPMode) {
		if next == mode {
			return
		}
		var revoked []string
		for _, def := range defs {
			if mode.Allows(def.method) && !next.Allows(def.method) {
				revoked = append(revoked, def.name)
			}
		}
		server.RemoveTools(revoked...)
		for _, def := range defs {
			if next.Allows(def.method) && !mode.Allows(def.method) {
				def.register(server)
			}
		}
		mode = next
	}
	setMode(initial)
	return server, setMode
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
