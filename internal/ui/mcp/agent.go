package mcp

import (
	"context"
	"path/filepath"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
	"github.com/napisani/muxsy/internal/ui/present"
)

// addAgentTools registers the agent tools, as muxsy agent's commands.
func addAgentTools(defs *[]toolRegistration, t tools) {
	addTool(defs, api.MethodSessionList, &sdk.Tool{Name: "agent_list", Description: "List the coding agents running in every host's sessions: each one's id, kind, session and state (working, awaiting_approval, awaiting_input, blocked, settled, unknown, exited; blocked is a dialog on its screen that no report named), with the outcome of its last turn when settled, its last reported model and reasoning effort when known, its identity (g3, the conversation it keeps across runs), who started it (initiator) and its labels. labels and initiator keep only the agents they name: initiator g4 lists the agents identity g4 started, so pass your own identity to find your workers."}, t.agentList)
	addTool(defs, api.MethodRead, &sdk.Tool{Name: "agent_read", Description: "Read an agent's screen as text, or with last_reply its latest answer. agent is an id from agent_list, its pane, or a session with one agent; host/id for another host's."}, t.agentRead)
	addTool(defs, api.MethodSend, &sdk.Tool{Name: "agent_send", Description: "Queue a message for an agent: a run (a3) or an identity (g3), whose running agent gets it; a stopped identity is refused unless wake, which resumes it with the message as its first prompt. It returns a send id and its state, not the agent's reply: the message is typed into the agent's prompt only between turns, when nothing is half-typed there, and is never typed twice. States: queued, held (the agent cannot take it yet: busy, waiting on a person, a draft or starting, as reason says; it goes once that clears, and never answers a dialog), submitting, submitted (typed, and the agent began its turn), indeterminate (typed but no turn began: it may or may not have arrived; never retried, so read the agent's screen before sending again), dropped (the agent is gone). Your message carries an envelope naming you; the receiver answers in its reply. Follow it with agent_wait, then agent_read with last_reply."}, t.agentSend)
	addTool(defs, api.MethodSendStatus, &sdk.Tool{Name: "agent_send_status", Description: "Where a send stands now: its state, and while held the reason."}, t.agentSendStatus)
	addTool(defs, api.MethodWait, &sdk.Tool{Name: "agent_wait", Description: "Wait for the turn a send started (send), or an agent's turn by its own id (agent and turn). result is reached (the turn ended; agent_read its last_reply), needs_input (the agent waits on an approval, a question or a dialog, which only a person answers; tell the user which agent waits), exited (its process or pane is gone), timed_out, or pending: each call returns within about 25 seconds, so call again with the wait_id it gave while the result is pending. timeout_seconds bounds the whole wait, 600 by default. A wait on an indeterminate send is an error: no turn is known to be its."}, t.agentWait)
	addTool(defs, api.MethodAgentModels, &sdk.Tool{Name: "agent_models", Description: "List the launch models and efforts an agent kind exposes. Choose a kind from agent_kinds on the target host. Pass a listed model and effort to agent_spawn."}, t.agentModels)
	addTool(defs, api.MethodSpawn, &sdk.Tool{Name: "agent_spawn", Description: "Start an agent in a new session, or a window of an existing one (in), in dir (this server's directory by default). Choose a kind from agent_kinds on the target host. worktree puts it in a worktree of dir's repo instead: create makes one (start sets exactly one of new {line, from}, existing {line}, remote {remote, line} or pull_request {number}) and opens its session laid out by the repo, with the agent in its agent pane; existing names one (repo/name, a name, or a path). prompt is its first message, held until the agent is ready, and until the worktree's setup is done; agent_wait on the returned send. host starts it on another linked host, with that host's paths (~ is its home). An untrusted repo is error 1012: ask the user to run muxsy repo trust."}, t.agentSpawn)
	addTool(defs, api.MethodStopped, &sdk.Tool{Name: "agent_stopped", Description: "List a host's agents that no longer run and reported in the last 7 days, newest first, at most 50: each one's identity (g3), kind, directory, last session, who started it and its labels. labels and initiator keep only the agents they name. agent_resume or agent_send with wake starts one again."}, t.agentStopped)
	addTool(defs, api.MethodResume, &sdk.Tool{Name: "agent_resume", Description: "Start a stopped agent again on its conversation, by its identity (g3, or host/g3 for another host's): in a new window of its last session, or a new session of that name when the session is gone. Refused while the agent still runs. It keeps its labels and initiator. agent_wait on its id for its next turn, or give it work with agent_send."}, t.agentResume)
	addTool(defs, api.MethodFork, &sdk.Tool{Name: "agent_fork", Description: "Start a new agent of an agent's kind on a copy of its conversation, leaving that agent as it is, on its host. By default the copy gets a new worktree called name, branched from the line the agent has checked out, and that worktree's session; here starts it in a new session in the agent's own directory instead. name defaults to the agent's session's with -fork, or the next free -N; a name the repo already has as a branch is refused. prompt is its first message, held until it is ready; agent_wait on the returned send. Fails when the agent has reported no conversation yet."}, t.agentFork)
}

// Agents is what agent_list returns.
type Agents struct {
	Agents []Agent `json:"agents"`
}

// Agent is one listed agent.
type Agent struct {
	ID             string             `json:"id" jsonschema:"what agent_send, agent_read and agent_wait take; host/id for another host's"`
	Identity       string             `json:"identity,omitempty" jsonschema:"the conversation it keeps across runs, which agent_send and agent_resume also take"`
	Kind           string             `json:"kind"`
	Session        string             `json:"session,omitempty" jsonschema:"the session it runs in, host/name for another host's"`
	State          string             `json:"state"`
	Outcome        string             `json:"outcome,omitempty"`
	Model          string             `json:"model,omitempty" jsonschema:"last model reported by this run; not a launch default"`
	Effort         string             `json:"effort,omitempty" jsonschema:"last reasoning effort reported for this selection"`
	Since          time.Time          `json:"since" jsonschema:"when the current state began, including a wait for input"`
	Restored       bool               `json:"restored,omitempty"`
	Features       *api.AgentFeatures `json:"features,omitempty" jsonschema:"supported facts and tuning on saved conversations; supported but absent facts are unknown"`
	Resources      api.AgentResources `json:"resources,omitzero" jsonschema:"native observations; context is estimated and usage and duration cover only the last observed response"`
	Activity       api.AgentActivity  `json:"activity,omitzero" jsonschema:"observed turn and activity timestamps; queued_since is the oldest waiting send"`
	SelectionSince *time.Time         `json:"selection_since,omitempty" jsonschema:"when the host first observed this combination"`
	Initiator      string             `json:"initiator,omitempty" jsonschema:"who started it: an agent's identity, an automation's address, a host, or person"`
	Labels         map[string]string  `json:"labels,omitempty"`
}

// ListIn is agent_list's input.
type ListIn struct {
	Labels    map[string]string `json:"labels,omitempty" jsonschema:"keep only agents with every one of these labels"`
	Initiator string            `json:"initiator,omitempty" jsonschema:"keep only agents this one started: an identity such as g4, an automation such as mac/nightly, or person"`
}

func (t tools) agentList(ctx context.Context, _ *sdk.CallToolRequest, in ListIn) (*sdk.CallToolResult, Agents, error) {
	return call(ctx, t, func(client *apiclient.Client) (Agents, error) {
		list, err := client.ListSessions(ctx)
		if err != nil {
			return Agents{}, err
		}
		if selector := (api.Selector{Labels: in.Labels, Initiator: in.Initiator}); !selector.Empty() {
			list.Agents = present.Selected(list.Agents, selector)
		}
		return agentsOf(list), nil
	})
}

// initiatorOf is who started an agent, by its id, else its kind.
func initiatorOf(initiator *api.Initiator) string {
	if initiator == nil {
		return ""
	}
	if initiator.ID != "" {
		return initiator.ID
	}
	return initiator.Kind
}

// agentsOf lists list's agents, each named with the session its pane is in.
func agentsOf(list api.SessionList) Agents {
	placement := present.Place(list.Visible())
	listed := Agents{Agents: []Agent{}}
	for _, agent := range list.Agents {
		var session string
		if shown := placement.SessionOf(agent); shown != nil {
			session = present.Qualified(shown.Host, shown.Name)
		}
		var identity string
		if agent.Identity != "" {
			identity = present.Qualified(agent.Host, agent.Identity)
		}
		var since *time.Time
		if !agent.SelectionSince.IsZero() {
			since = &agent.SelectionSince
		}
		listed.Agents = append(listed.Agents, Agent{
			Model: agent.Model, Effort: agent.Effort, SelectionSince: since,
			Since: agent.Since, Restored: agent.Restored, Activity: agent.Activity, Resources: agent.Resources, Features: agent.Features,
			ID: present.Qualified(agent.Host, agent.ID), Identity: identity, Kind: agent.Kind, Session: session,
			State: string(agent.State), Outcome: string(agent.Outcome), Initiator: initiatorOf(agent.Initiator), Labels: agent.Labels,
		})
	}
	return listed
}

// ReadIn is agent_read's input.
type ReadIn struct {
	Agent     string `json:"agent"`
	Lines     int    `json:"lines,omitempty" jsonschema:"also this much scrollback"`
	LastReply bool   `json:"last_reply,omitempty" jsonschema:"the agent's latest answer instead of its screen"`
}

func (t tools) agentRead(ctx context.Context, _ *sdk.CallToolRequest, in ReadIn) (*sdk.CallToolResult, api.ReadResult, error) {
	return call(ctx, t, func(client *apiclient.Client) (api.ReadResult, error) {
		result, err := client.Read(ctx, api.ReadParams{Agent: in.Agent, Lines: in.Lines, LastReply: in.LastReply})
		result.Screen, result.Reply = present.Printable(result.Screen), present.Printable(result.Reply)
		return result, err
	})
}

// SendIn is agent_send's input.
type SendIn struct {
	Agent string `json:"agent"`
	Text  string `json:"text"`
	Wake  bool   `json:"wake,omitempty" jsonschema:"when agent is a stopped identity, resume it with text as its first prompt"`
}

// Sent is where a send stands.
type Sent struct {
	Created time.Time `json:"created"`
	ID      string    `json:"id" jsonschema:"the send id agent_wait and agent_send_status take"`
	Agent   string    `json:"agent"`
	State   string    `json:"state"`
	Reason  string    `json:"reason,omitempty"`
}

func sent(send api.Send) Sent {
	return Sent{Created: send.Created, ID: send.ID, Agent: send.Agent, State: send.State, Reason: send.Reason}
}

func (t tools) agentSend(ctx context.Context, _ *sdk.CallToolRequest, in SendIn) (*sdk.CallToolResult, Sent, error) {
	return call(ctx, t, func(client *apiclient.Client) (Sent, error) {
		send, err := client.Send(ctx, api.SendParams{Agent: in.Agent, Text: in.Text, Wake: in.Wake})
		return sent(send), err
	})
}

// SendStatusIn is agent_send_status's input.
type SendStatusIn struct {
	Send string `json:"send"`
}

func (t tools) agentSendStatus(ctx context.Context, _ *sdk.CallToolRequest, in SendStatusIn) (*sdk.CallToolResult, Sent, error) {
	return call(ctx, t, func(client *apiclient.Client) (Sent, error) {
		send, err := client.SendStatus(ctx, api.SendStatusParams{Send: in.Send})
		return sent(send), err
	})
}

// WaitIn is agent_wait's input: a send, an agent's turn, or a wait to go on with.
type WaitIn struct {
	Send           string   `json:"send,omitempty"`
	Agent          string   `json:"agent,omitempty"`
	Turn           string   `json:"turn,omitempty" jsonschema:"the agent's own id for its turn, with agent"`
	WaitID         string   `json:"wait_id,omitempty" jsonschema:"a pending wait to go on with"`
	TimeoutSeconds *float64 `json:"timeout_seconds,omitempty"`
}

func (t tools) agentWait(ctx context.Context, _ *sdk.CallToolRequest, in WaitIn) (*sdk.CallToolResult, api.WaitResult, error) {
	params := api.WaitParams{Send: in.Send, Agent: in.Agent, Turn: in.Turn, WaitID: in.WaitID, TimeoutSeconds: in.TimeoutSeconds}
	// MCP clients time tool calls out, Codex after a minute by default, so a
	// call holds at most once: a new wait answers at once with its id, and
	// one resumed call holds for up to the daemon's 25 seconds.
	return call(ctx, t, func(client *apiclient.Client) (api.WaitResult, error) {
		result, err := client.Wait(ctx, params)
		if err == nil && result.Result == api.WaitPending && params.WaitID == "" {
			result, err = client.Wait(ctx, api.WaitParams{WaitID: result.WaitID})
		}
		return result, err
	})
}

// ModelsIn is agent_models's input.
type ModelsIn struct {
	Host string `json:"host,omitempty" jsonschema:"a linked host to ask; this one by default"`
	Kind string `json:"kind" jsonschema:"agent kind from agent_kinds on the target host"`
}

func (t tools) agentModels(ctx context.Context, _ *sdk.CallToolRequest, in ModelsIn) (*sdk.CallToolResult, api.AgentModels, error) {
	return call(ctx, t, func(client *apiclient.Client) (api.AgentModels, error) {
		return client.AgentModels(ctx, api.AgentModelsParams{Host: in.Host, Kind: in.Kind})
	})
}

// SpawnIn is agent_spawn's input.
type SpawnIn struct {
	Host     string              `json:"host,omitempty" jsonschema:"a linked host to act on; this one by default"`
	Kind     string              `json:"kind" jsonschema:"agent kind from agent_kinds on the target host"`
	Model    string              `json:"model,omitempty" jsonschema:"the model to start on, as the agent's own --model takes it; the host's default for the kind when empty"`
	Effort   string              `json:"effort,omitempty" jsonschema:"how hard it reasons, in the agent's own word; agent_models lists each model's"`
	Name     string              `json:"name,omitempty" jsonschema:"the new session's name"`
	In       string              `json:"in,omitempty" jsonschema:"a session to add a window to, instead of a new session"`
	Dir      string              `json:"dir,omitempty"`
	Worktree *api.WorktreeTarget `json:"worktree,omitempty" jsonschema:"a worktree to create, or an existing one"`
	Prompt   string              `json:"prompt,omitempty"`
	Labels   map[string]string   `json:"labels,omitempty" jsonschema:"labels the new agent keeps across runs, such as job; it also takes your own labels, its own winning on the same key"`
}

func (t tools) agentSpawn(ctx context.Context, _ *sdk.CallToolRequest, in SpawnIn) (*sdk.CallToolResult, api.Spawned, error) {
	return call(ctx, t, func(client *apiclient.Client) (api.Spawned, error) {
		target := in.Host
		if target == "" {
			var err error
			if target, err = client.HostOf(ctx, in.In); err != nil {
				return api.Spawned{}, err
			}
		}
		return client.Spawn(ctx, api.SpawnParams{
			Host: in.Host, Kind: in.Kind, AgentTuning: api.AgentTuning{Model: in.Model, Effort: in.Effort}, Name: in.Name, In: in.In, Dir: t.within(target, in.Dir), Worktree: in.Worktree, Prompt: in.Prompt,
			Labels: in.Labels,
		})
	})
}

// ForkIn is agent_fork's input.
type ForkIn struct {
	api.AgentTuning
	Agent  string            `json:"agent" jsonschema:"the agent whose conversation to copy, as agent_list names it"`
	Name   string            `json:"name,omitempty" jsonschema:"the new worktree's and session's name; the agent's session's with -fork by default"`
	Here   bool              `json:"here,omitempty" jsonschema:"start in a new session in the agent's own directory instead of a new worktree"`
	Prompt string            `json:"prompt,omitempty"`
	Labels map[string]string `json:"labels,omitempty" jsonschema:"labels the new agent keeps across runs; it also takes your own labels"`
}

func (t tools) agentFork(ctx context.Context, _ *sdk.CallToolRequest, in ForkIn) (*sdk.CallToolResult, api.Spawned, error) {
	return call(ctx, t, func(client *apiclient.Client) (api.Spawned, error) {
		return client.Fork(ctx, api.ForkParams{AgentTuning: in.AgentTuning, Agent: in.Agent, Name: in.Name, Here: in.Here, Prompt: in.Prompt, Labels: in.Labels})
	})
}

// StoppedIn is agent_stopped's input.
type StoppedIn struct {
	Host      string            `json:"host,omitempty" jsonschema:"a linked host to ask; this one by default"`
	Labels    map[string]string `json:"labels,omitempty" jsonschema:"keep only agents with every one of these labels"`
	Initiator string            `json:"initiator,omitempty" jsonschema:"keep only agents this one started: an identity such as g4, an automation such as mac/nightly, or person"`
}

// StoppedAgents is what agent_stopped returns.
type StoppedAgents struct {
	Agents []StoppedAgent `json:"agents"`
}

// StoppedAgent is one agent with no run.
type StoppedAgent struct {
	ID        string            `json:"id" jsonschema:"its identity, which agent_resume and agent_send take; host/id for another host's"`
	Kind      string            `json:"kind"`
	Dir       string            `json:"dir,omitempty"`
	Session   string            `json:"session,omitempty" jsonschema:"the session its last run was in"`
	Seen      string            `json:"seen" jsonschema:"when it last reported"`
	Initiator string            `json:"initiator,omitempty"`
	Labels    map[string]string `json:"labels,omitempty"`
}

func (t tools) agentStopped(ctx context.Context, _ *sdk.CallToolRequest, in StoppedIn) (*sdk.CallToolResult, StoppedAgents, error) {
	params := api.StoppedParams{Host: in.Host}
	if selector := (api.Selector{Labels: in.Labels, Initiator: in.Initiator}); !selector.Empty() {
		params.Select = &selector
	}
	return call(ctx, t, func(client *apiclient.Client) (StoppedAgents, error) {
		stopped, err := client.Stopped(ctx, params)
		if err != nil {
			return StoppedAgents{}, err
		}
		listed := StoppedAgents{Agents: []StoppedAgent{}}
		for _, agent := range stopped.Agents {
			listed.Agents = append(listed.Agents, StoppedAgent{
				ID: present.Qualified(agent.Host, agent.ID), Kind: agent.Kind, Dir: agent.Dir,
				Session: qualifiedName(agent.Host, agent.SessionName), Seen: agent.Seen.Format(time.RFC3339),
				Initiator: initiatorOf(agent.Initiator), Labels: agent.Labels,
			})
		}
		return listed, nil
	})
}

// qualifiedName is name with host in front, or nothing when name is empty.
func qualifiedName(host, name string) string {
	if name == "" {
		return ""
	}
	return present.Qualified(host, name)
}

// ResumeIn is agent_resume's input.
type ResumeIn struct {
	api.AgentTuning
	Agent string `json:"agent" jsonschema:"the stopped agent's identity, such as g3, from agent_stopped or agent_list"`
}

func (t tools) agentResume(ctx context.Context, _ *sdk.CallToolRequest, in ResumeIn) (*sdk.CallToolResult, api.Spawned, error) {
	return call(ctx, t, func(client *apiclient.Client) (api.Spawned, error) {
		return client.Resume(ctx, api.ResumeParams{AgentTuning: in.AgentTuning, Agent: in.Agent})
	})
}

// within is dir taken from this server's directory, which an empty dir is.
// Another host's dir is that host's to read, its home directory when empty.
func (t tools) within(host, dir string) string {
	switch {
	case host != "":
		return dir
	case dir == "":
		return t.dir
	case !filepath.IsAbs(dir):
		return filepath.Join(t.dir, dir)
	}
	return dir
}
