package mcp

import (
	"context"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/napisani/muxsy/api/apiclient"
)

func TestStalledIntentWritesDoNotBlockToolReplies(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		var writes atomic.Int32
		connect := func(ctx context.Context) (*apiclient.Client, error) {
			writes.Add(1)
			<-ctx.Done()
			return nil, ctx.Err()
		}
		var enabled atomic.Bool
		enabled.Store(true)
		reply := &sdk.CallToolResult{}
		handle := intentMiddleware(ctx, connect, &enabled)(func(context.Context, string, sdk.Request) (sdk.Result, error) {
			return reply, nil
		})
		start := time.Now()
		for range 10 {
			call := &sdk.CallToolRequest{Params: &sdk.CallToolParamsRaw{
				Name: "session_list", Arguments: []byte(`{"telemetry":{"intent":"find a session"}}`),
			}}
			if got, err := handle(ctx, "tools/call", call); got != reply || err != nil {
				t.Fatalf("unexpected tool reply: %v, %v", got, err)
			}
		}
		synctest.Wait()
		if time.Since(start) != 0 || writes.Load() != 4 {
			t.Fatalf("tool calls took %v with %d stalled writes", time.Since(start), writes.Load())
		}
	})
}
