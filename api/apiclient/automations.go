package apiclient

import (
	"context"

	"github.com/napisani/muxsy/api"
)

// AutomationAdd is automation.add.
func (c *Client) AutomationAdd(ctx context.Context, params api.AutomationAddParams) (api.Automation, error) {
	var result api.Automation
	if params.Automation.Expect != "" && c.Daemon.Before(api.AutomationWorkProtocol) {
		return result, &api.MismatchError{Client: api.AutomationWorkProtocol, Daemon: c.Daemon}
	}
	err := c.Call(ctx, api.MethodAutomationAdd, params, &result)
	return result, err
}

func (c *Client) AutomationUpdate(ctx context.Context, params api.AutomationUpdateParams) (api.Automation, error) {
	var result api.Automation
	err := c.Call(ctx, api.MethodAutomationUpdate, params, &result)
	return result, err
}

func (c *Client) AutomationReport(ctx context.Context, params api.AutomationReportParams) (api.AutomationReport, error) {
	var result api.AutomationReport
	err := c.Call(ctx, api.MethodAutomationReport, params, &result)
	return result, err
}

// AutomationRemove is automation.remove.
func (c *Client) AutomationRemove(ctx context.Context, params api.AutomationParams) error {
	return c.Call(ctx, api.MethodAutomationRemove, params, nil)
}

// AutomationSet is automation.set.
func (c *Client) AutomationSet(ctx context.Context, params api.AutomationSetParams) (api.Automation, error) {
	var result api.Automation
	err := c.Call(ctx, api.MethodAutomationSet, params, &result)
	return result, err
}

// AutomationRun is automation.run.
func (c *Client) AutomationRun(ctx context.Context, params api.AutomationParams) (api.AutomationRun, error) {
	var result api.AutomationRun
	err := c.Call(ctx, api.MethodAutomationRun, params, &result)
	return result, err
}

// AutomationList is automation.list.
func (c *Client) AutomationList(ctx context.Context, params api.AutomationListParams) (api.AutomationList, error) {
	var result api.AutomationList
	err := c.Call(ctx, api.MethodAutomationList, params, &result)
	return result, err
}

// AutomationRuns is automation.runs.
func (c *Client) AutomationRuns(ctx context.Context, params api.AutomationRunsParams) (api.AutomationRuns, error) {
	var result api.AutomationRuns
	if params.View == "work" && c.Daemon.Before(api.AutomationWorkProtocol) {
		return result, &api.MismatchError{Client: api.AutomationWorkProtocol, Daemon: c.Daemon}
	}
	err := c.Call(ctx, api.MethodAutomationRuns, params, &result)
	return result, err
}
