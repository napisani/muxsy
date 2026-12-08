package apiclient

import (
	"context"

	"github.com/napisani/muxsy/api"
)

// HostCheck is host.check.
func (c *Client) HostCheck(ctx context.Context, params api.HostCheckParams) (api.HostCheck, error) {
	var result api.HostCheck
	err := c.Call(ctx, api.MethodHostCheck, params, &result)
	return result, err
}
