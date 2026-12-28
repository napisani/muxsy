package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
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

type agentContext struct {
	Pane   mux.PaneID `json:"pane"`
	Socket string     `json:"socket"`
	Run    string     `json:"run,omitempty"`
}

func callerAgentContext() (agentContext, bool) {
	pane := api.CallerFrom(os.Getenv).Pane
	if pane == "" {
		return agentContext{}, false
	}
	paths, err := apiclient.DefaultPaths()
	if err != nil {
		return agentContext{}, false
	}
	return agentContext{Pane: mux.PaneID(pane), Socket: paths.Socket(), Run: os.Getenv("MUXSY_AGENT")}, true
}

// runAgentContext gives extensions the reporting context without a daemon call.
func runAgentContext(env environment, args []string) int {
	if len(args) != 0 {
		usage(env.stderr)
		return 2
	}
	caller, ok := callerAgentContext()
	if !ok {
		return 1
	}
	if err := json.NewEncoder(env.stdout).Encode(caller); err != nil {
		return 1
	}
	return 0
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
	if len(args) != 1 || env.stdin == nil {
		return 0
	}
	caller, ok := callerAgentContext()
	if !ok {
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
	event.Run = caller.Run
	event.V, event.Agent, event.Pane, event.PID = agents.EventVersion, kind, caller.Pane, agentPID()
	ctx, cancel := context.WithTimeout(context.Background(), agentEventTimeout)
	defer cancel()
	_ = postAgentEvent(ctx, caller.Socket, event)
	return 0
}

func encodeAgentReport(event agents.Event) ([]byte, error) {
	line, err := json.Marshal(event)
	// Never lose a turn boundary to optional observations or a long reply.
	if err == nil && len(line) >= agents.MaxReportBytes {
		event.Selection = agents.Tuning{}
		event.Resources = agents.ResourceReport{}
		line, err = json.Marshal(event)
	}
	if err == nil && len(line) >= agents.MaxReportBytes {
		event.Reply = ""
		line, err = json.Marshal(event)
	}
	if err != nil {
		return nil, err
	}
	if len(line) >= agents.MaxReportBytes {
		return nil, fmt.Errorf("agent report exceeds %d bytes", agents.MaxReportBytes)
	}
	return append(line, '\n'), nil
}

func postAgentEvent(ctx context.Context, socket string, event agents.Event) error {
	body, err := encodeAgentReport(event)
	if err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://muxsy"+api.AgentPath, bytes.NewReader(body))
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
