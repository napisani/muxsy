package apiclient

import (
	"context"

	"github.com/napisani/muxsy/api"
)

func (c *Client) Plugins(ctx context.Context) (api.PluginStatus, error) {
	var out api.PluginStatus
	err := c.Call(ctx, api.MethodWebPlugins, api.PluginParams{}, &out)
	return out, err
}

func (c *Client) NewPlugin(ctx context.Context, p api.PluginNewParams) (api.PluginNew, error) {
	var out api.PluginNew
	err := c.Call(ctx, api.MethodPluginNew, p, &out)
	return out, err
}

func (c *Client) CallPlugin(ctx context.Context, p api.PluginCallParams) (api.PluginAnswer, error) {
	var out api.PluginAnswer
	err := c.Call(ctx, api.MethodPluginCall, p, &out)
	return out, err
}

func (c *Client) PluginTools(ctx context.Context) (api.PluginTools, error) {
	var out api.PluginTools
	err := c.Call(ctx, api.MethodPluginTools, nil, &out)
	return out, err
}

func (c *Client) CallPluginTool(ctx context.Context, p api.PluginToolParams) (api.PluginAnswer, error) {
	var out api.PluginAnswer
	err := c.Call(ctx, api.MethodPluginTool, p, &out)
	return out, err
}
