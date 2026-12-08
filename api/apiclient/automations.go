package apiclient

import (
	"context"

	"github.com/napisani/muxsy/api"
)

// AutomationAdd is automation.add.
func (c *Client) AutomationAdd(ctx context.Context, params api.AutomationAddParams) (api.Automation, error) {
	var result api.Automation
	err := c.Call(ctx, api.MethodAutomationAdd, params, &result)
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
	err := c.Call(ctx, api.MethodAutomationRuns, params, &result)
	return result, err
}
