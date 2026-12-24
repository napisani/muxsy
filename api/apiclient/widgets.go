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
