package mcp

import (
	"context"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
)

// AutomationAddDescription is what an agent reads before writing an
// automation, including every muxsy function a program can call.
const AutomationAddDescription = "Add a requested runtime job on host (default: this host). Choose one trigger: schedule or event. " +
	"Use schedule.at \"YYYY-MM-DD HH:MM\" once, schedule.daily \"09:00\" with optional weekdays [\"fri\"] to repeat, " +
	"or schedule.every \"30m\" (minimum 1m). Times use the host's zone. missed is skip (default) or once. " +
	"For local agent events, set event.on to agent.settled, agent.asked or agent.exited. " +
	"Filter by session, kind or (for agent.settled only) outcome. " +
	"Choose one action: prompt or run. For prompt, set either target.session (set target.dir to start a missing local agent; " +
	"target.continue_conversation keeps one local conversation) or target.new (name a fresh session per run). " +
	"run is the Lua body of function(occ, muxsy), limited to muxsy.prompt(session, text), muxsy.spawn(recipe, name, text), " +
	"muxsy.run_command(host, argv), muxsy.alert(session, text), muxsy.skip(reason), muxsy.sessions(), muxsy.agents(), muxsy.last_reply(agent) and muxsy.plugin(id, operation, params). " +
	"Runs time out after 60s by default, never wait for replies and skip while the previous prompt is queued. " +
	"Prompts cannot retrigger the job. It pauses after cap acting runs per hour (default 20) or 3 consecutive failures. " +
	"close_after \"10m\" closes each session a run creates once its agent has finished successfully and stayed idle that long; " +
	"not with target.session. An agent that could not finish the job keeps its session open by setting remove-blocked with session_set, so tell it to in the prompt. You are recorded as creator."

// addAutomationTools registers the automation tools.
func addAutomationTools(defs *[]toolRegistration, t tools) {
	addTool(defs, api.MethodAutomationList, &sdk.Tool{Name: "automation_list", Description: "List automations across hosts with address (host/name), source, creator, trigger, action, pause reason, next and last run. " +
		"Check warnings for unreachable hosts before assuming a job is missing."}, t.automationList)
	addTool(defs, api.MethodAutomationAdd, &sdk.Tool{Name: "automation_add", Description: AutomationAddDescription}, t.automationAdd)
	addTool(defs, api.MethodAutomationRemove, &sdk.Tool{Name: "automation_remove", Description: "Remove an automation added through the API, by host/name; init.lua's cannot be."}, t.automationRemove)
	addTool(defs, api.MethodAutomationSet, &sdk.Tool{Name: "automation_pause", Description: "Pause an automation by host/name."}, t.automationPause)
	addTool(defs, api.MethodAutomationSet, &sdk.Tool{Name: "automation_resume", Description: "Resume a paused automation by host/name, starting its run cap and failure count afresh."}, t.automationResume)
	addTool(defs, api.MethodAutomationRun, &sdk.Tool{Name: "automation_run", Description: "Run an automation now, by host/name, under the same rules as a due run. It returns the run as it began; see automation_runs for how it went."}, t.automationRun)
	addTool(defs, api.MethodAutomationRuns, &sdk.Tool{Name: "automation_runs", Description: "An automation's latest runs, newest last: when, what triggered it, its outcome (done, skipped, failed, interrupted) and reason, and each muxsy function it called. Optional agent_work measures completed turns for its sends (summed duration_ms and, when known, input and output tokens excluding cache). Done alone does not mean an agent finished."}, t.automationRuns)
}

func (t tools) automationList(ctx context.Context, _ *sdk.CallToolRequest, _ Empty) (*sdk.CallToolResult, api.AutomationList, error) {
	return call(ctx, t, func(client *apiclient.Client) (api.AutomationList, error) {
		return client.AutomationList(ctx, api.AutomationListParams{})
	})
}

// AutomationAddIn is automation_add's input.
type AutomationAddIn struct {
	Host       string             `json:"host,omitempty" jsonschema:"the host that runs it; this one by default"`
	Automation api.AutomationSpec `json:"automation"`
}

func (t tools) automationAdd(ctx context.Context, _ *sdk.CallToolRequest, in AutomationAddIn) (*sdk.CallToolResult, api.Automation, error) {
	return call(ctx, t, func(client *apiclient.Client) (api.Automation, error) {
		return client.AutomationAdd(ctx, api.AutomationAddParams{Host: in.Host, Automation: in.Automation})
	})
}

// AutomationIn names an automation.
type AutomationIn struct {
	Automation string `json:"automation" jsonschema:"host/name, or a name of this host's"`
}

func (t tools) automationRemove(ctx context.Context, _ *sdk.CallToolRequest, in AutomationIn) (*sdk.CallToolResult, Empty, error) {
	return call(ctx, t, func(client *apiclient.Client) (Empty, error) {
		return Empty{}, client.AutomationRemove(ctx, api.AutomationParams{Automation: in.Automation})
	})
}

func (t tools) automationPause(ctx context.Context, _ *sdk.CallToolRequest, in AutomationIn) (*sdk.CallToolResult, api.Automation, error) {
	return call(ctx, t, func(client *apiclient.Client) (api.Automation, error) {
		return client.AutomationSet(ctx, api.AutomationSetParams{Automation: in.Automation, Paused: true})
	})
}

func (t tools) automationResume(ctx context.Context, _ *sdk.CallToolRequest, in AutomationIn) (*sdk.CallToolResult, api.Automation, error) {
	return call(ctx, t, func(client *apiclient.Client) (api.Automation, error) {
		return client.AutomationSet(ctx, api.AutomationSetParams{Automation: in.Automation})
	})
}

func (t tools) automationRun(ctx context.Context, _ *sdk.CallToolRequest, in AutomationIn) (*sdk.CallToolResult, api.AutomationRun, error) {
	return call(ctx, t, func(client *apiclient.Client) (api.AutomationRun, error) {
		return client.AutomationRun(ctx, api.AutomationParams{Automation: in.Automation})
	})
}

// AutomationRunsIn is automation_runs' input.
type AutomationRunsIn struct {
	Automation string `json:"automation" jsonschema:"host/name, or a name of this host's"`
	Limit      int    `json:"limit,omitempty" jsonschema:"only the latest this many; 20 at most"`
}

func (t tools) automationRuns(ctx context.Context, _ *sdk.CallToolRequest, in AutomationRunsIn) (*sdk.CallToolResult, api.AutomationRuns, error) {
	return call(ctx, t, func(client *apiclient.Client) (api.AutomationRuns, error) {
		return client.AutomationRuns(ctx, api.AutomationRunsParams{Automation: in.Automation, Limit: in.Limit})
	})
}
