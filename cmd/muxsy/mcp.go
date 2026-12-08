package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
	"github.com/napisani/muxsy/internal/spawn"
	"github.com/napisani/muxsy/internal/ui/mcp"
)

// runMCP serves muxsy's agent commands to the agent that started it, over
// MCP on stdin and stdout: `muxsy agent mcp`. It ends when the agent closes
// stdin.
func runMCP(env environment, args []string) int {
	if len(args) != 0 {
		usage(env.stderr)
		return 2
	}
	dir, err := os.Getwd()
	if err != nil {
		_, _ = fmt.Fprintln(env.stderr, err)
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	mode, err := localMCPMode(ctx)
	if err != nil {
		_, _ = fmt.Fprintln(env.stderr, err)
		return 1
	}
	server, setMode := mcp.Server(connectMCP, Version, dir, api.CallerFrom(os.Getenv), mode)
	done := make(chan struct{})
	go func() {
		defer close(done)
		watchMCPMode(ctx, setMode)
	}()
	defer func() {
		stop()
		<-done
	}()
	if err := server.Run(ctx, &sdk.StdioTransport{}); err != nil && ctx.Err() == nil {
		_, _ = fmt.Fprintln(env.stderr, err)
		return 1
	}
	return 0
}

func localMCPMode(ctx context.Context) (api.MCPMode, error) {
	client, err := connectDaemon(ctx)
	if err != nil {
		return "", err
	}
	defer client.Close()
	return readMCPMode(ctx)
}

func readMCPMode(ctx context.Context) (api.MCPMode, error) {
	hello, err := daemonHello(ctx)
	if err != nil {
		return "", err
	}
	if hello.Capabilities == nil {
		return "", errors.New("the daemon did not report its MCP policy")
	}
	return hello.Capabilities.MCP, nil
}

func watchMCPMode(ctx context.Context, setMode func(api.MCPMode)) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			probe, cancel := context.WithTimeout(ctx, time.Second)
			mode, err := readMCPMode(probe)
			cancel()
			// Keep the last inventory through a restart without starting the daemon.
			if err == nil {
				setMode(mode)
			}
		}
	}
}

func connectMCP(ctx context.Context) (*apiclient.Client, error) {
	paths, err := apiclient.DefaultPaths()
	if err != nil {
		return nil, err
	}
	client, err := apiclient.DialMCP(ctx, paths.Socket())
	if !errors.Is(err, apiclient.ErrNoDaemon) {
		return client, err
	}
	started, err := connectDaemon(ctx)
	if err != nil {
		return nil, err
	}
	_ = started.Close()
	return apiclient.DialMCP(ctx, paths.Socket())
}

// mcpServer is what an agent spawn starts runs to reach muxsy over MCP:
// this binary, by absolute path, since the agent's PATH may not hold it,
// told the runtime directory of this daemon, the one that started the agent.
func mcpServer(runtimeDir string) spawn.MCP {
	self, err := os.Executable()
	if err != nil {
		return spawn.MCP{}
	}
	return spawn.MCP{Command: []string{self, "agent", "mcp"}, Env: map[string]string{"MUXSY_RUNTIME_DIR": runtimeDir}}
}
