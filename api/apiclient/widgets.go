package apiclient

import (
	"context"

	"github.com/napisani/muxsy/api"
)

func (c *Client) OpenWidget(ctx context.Context, p api.WidgetOpenParams) (api.WidgetRef, error) {
	var out api.WidgetRef
	err := c.Call(ctx, api.MethodWidgetOpen, p, &out)
	return out, err
}

func (c *Client) ReadWidgets(ctx context.Context, p api.WidgetReadParams) (api.WidgetList, error) {
	var out api.WidgetList
	err := c.Call(ctx, api.MethodWidgetRead, p, &out)
	return out, err
}

func (c *Client) WidgetTemplates(ctx context.Context) (api.WidgetTemplates, error) {
	var out api.WidgetTemplates
	err := c.Call(ctx, api.MethodWidgetTemplates, nil, &out)
	return out, err
}

func (c *Client) MergeWidgetState(ctx context.Context, p api.WidgetMergeParams) (api.WidgetState, error) {
	var out api.WidgetState
	err := c.Call(ctx, api.MethodWidgetMerge, p, &out)
	return out, err
}

func (c *Client) WidgetFrames(ctx context.Context, p api.WidgetFramesParams) (api.WidgetFrames, error) {
	var out api.WidgetFrames
	err := c.Call(ctx, api.MethodWidgetFrames, p, &out)
	return out, err
}

func (c *Client) RunInWidget(ctx context.Context, p api.WidgetRunParams) (api.WidgetRan, error) {
	var out api.WidgetRan
	err := c.Call(ctx, api.MethodWidgetRun, p, &out)
	return out, err
}
