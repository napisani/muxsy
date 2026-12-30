package apiclient

import (
	"context"

	"github.com/napisani/muxsy/api"
)

func (c *Client) Docs(ctx context.Context) (api.Docs, error) {
	var out api.Docs
	err := c.Call(ctx, api.MethodDocsList, nil, &out)
	return out, err
}

func (c *Client) ReadDoc(ctx context.Context, p api.DocsReadParams) (api.Doc, error) {
	var out api.Doc
	err := c.Call(ctx, api.MethodDocsRead, p, &out)
	return out, err
}
