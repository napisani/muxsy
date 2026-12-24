package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/kinds"
	"github.com/napisani/muxsy/internal/command"
	"github.com/napisani/muxsy/internal/mux"
)

// runAdapter prints an agent adapter, for dotfiles or a person to install.
func runAdapter(env environment, args []string) int {
	if len(args) == 1 {
		if program, ok := kinds.All()[agents.Kind(args[0])]; ok {
			_, _ = env.stdout.Write(program.Adapter())
			return 0
		}
	}
	usage(env.stderr)
	return 2
}

// maxHookInput is the most of a hook's stdin read.
const maxHookInput = 1 << 20

// agentEventTimeout bounds a hook: the agent waits for it.
const agentEventTimeout = time.Second

// runAgentEvent reports one command hook, such as Claude Code's or Codex's,
// to the daemon. The agent waits on it and may show its output, so it prints
// nothing, always succeeds, and does nothing outside a multiplexer's pane or with
// no daemon running. A hook another program ran from kind's settings
// reports that program.
func runAgentEvent(env environment, args []string) int {
	pane := api.CallerFrom(os.Getenv).Pane
	if len(args) != 1 || pane == "" || env.stdin == nil {
		return 0
	}
	kind := agents.Kind(args[0])
	programs := kinds.All()
	if importer, ok := agents.Importer(programs, kind, os.Getenv); ok {
		kind = importer
	}
	hooks, ok := programs[kind].(agents.Hooks)
	if !ok {
		return 0
	}
	stdin, err := io.ReadAll(io.LimitReader(env.stdin, maxHookInput))
	if err != nil {
		return 0
	}
	event, ok := hooks.FromHook(stdin)
	if !ok {
		return 0
	}
	event.Run = os.Getenv("MUXSY_AGENT")
	event.V, event.Agent, event.Pane, event.PID = agents.EventVersion, kind, mux.PaneID(pane), agentPID()
	paths, err := apiclient.DefaultPaths()
	if err != nil {
		return 0
	}
	ctx, cancel := context.WithTimeout(context.Background(), agentEventTimeout)
	defer cancel()
	_ = postAgentEvents(ctx, paths.Socket(), event)
	return 0
}

func postAgentEvents(ctx context.Context, socket string, events ...agents.Event) error {
	var body bytes.Buffer
	for _, event := range events {
		line, err := json.Marshal(event)
		if err != nil {
			return err
		}
		body.Write(append(line, '\n'))
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://muxsy"+api.AgentPath, &body)
	if err != nil {
		return err
	}
	client := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		var dialer net.Dialer
		return dialer.DialContext(ctx, "unix", socket)
	}}}
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	return response.Body.Close()
}

// shells are what an agent may run a hook command through.
var shells = []string{"sh", "bash", "zsh", "dash", "fish"}

// agentPID is the agent process that ran this hook: the parent, unless that
// is a shell running the hook's command, whose parent is the agent.
func agentPID() int {
	pid := os.Getppid()
	for range 2 {
		parent, command, ok := processParent(pid)
		if !ok || !slices.Contains(shells, strings.TrimPrefix(filepath.Base(command), "-")) {
			return pid
		}
		pid = parent
	}
	return pid
}

// processParent reads a process's parent and command with ps, which every
// host muxsy runs on has.
func processParent(pid int) (int, string, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), agentEventTimeout/2)
	defer cancel()
	output, err := command.Local{}.Run(ctx, "ps", "-o", "ppid=,comm=", "-p", strconv.Itoa(pid))
	if err != nil {
		return 0, "", false
	}
	fields := strings.Fields(string(output))
	if len(fields) < 2 {
		return 0, "", false
	}
	parent, err := strconv.Atoi(fields[0])
	return parent, fields[1], err == nil
}
