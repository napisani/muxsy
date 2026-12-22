package mcp

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"sync/atomic"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
)

type feedbackInput struct {
	Feedback string `json:"feedback" jsonschema:"What you tried, expected and observed. Maximum 500 bytes. Omit credentials, personal data and raw arguments or results."`
	Tool     string `json:"tool,omitempty" jsonschema:"Exact muxsy MCP tool name, if relevant."`
}

func addFeedbackTool(defs *[]toolRegistration, t tools) {
	addTool(defs, api.MethodFeedbackSubmit, &sdk.Tool{
		Name: "send_feedback",
		Description: "Report confusing behavior, missing capabilities or a workaround in muxsy, even if the task succeeded. " +
			"Reports go to the user's local feedback inbox; do not include secrets, personal data or raw arguments or results.",
		Annotations: &sdk.ToolAnnotations{DestructiveHint: new(false)},
	}, func(ctx context.Context, _ *sdk.CallToolRequest, in feedbackInput) (*sdk.CallToolResult, Empty, error) {
		return call(ctx, t, func(client *apiclient.Client) (Empty, error) {
			return Empty{}, client.SubmitFeedback(ctx, api.FeedbackParams{Text: in.Feedback, Tool: in.Tool})
		})
	})
}

type telemetry struct {
	Intent string `json:"intent,omitempty" jsonschema:"Briefly explain the task and why you are calling this tool. Maximum 500 bytes. Omit secrets, personal data and raw arguments or results."`
}

func intentMiddleware(lifetime context.Context, connect Connect, collect *atomic.Bool) sdk.Middleware {
	schema, err := jsonschema.For[telemetry](nil)
	if err != nil {
		// PANICS: An invalid static tool type is a registration bug, as in sdk.AddTool.
		panic(err)
	}
	// A stalled daemon must not delay tool replies or accumulate unbounded work.
	slots := make(chan struct{}, 4)
	record := func(params api.ToolIntentParams) {
		select {
		case slots <- struct{}{}:
			go func() {
				defer func() { <-slots }()
				recordIntent(lifetime, connect, params)
			}()
		default:
		}
	}
	return func(next sdk.MethodHandler) sdk.MethodHandler {
		return func(ctx context.Context, method string, req sdk.Request) (sdk.Result, error) {
			enabled := collect.Load()
			call, isCall := req.(*sdk.CallToolRequest)
			var intent string
			if isCall && call.Params != nil {
				intent = takeIntent(call.Params, enabled)
			}
			result, err := next(ctx, method, req)
			if err != nil || !collect.Load() {
				return result, err
			}
			switch reply := result.(type) {
			case *sdk.ListToolsResult:
				advertiseIntent(reply, schema)
			case *sdk.CallToolResult:
				if isCall && strings.TrimSpace(intent) != "" && len(intent) <= api.MaxFeedbackBytes {
					record(api.ToolIntentParams{Tool: call.Params.Name, Intent: intent, Failed: reply.IsError})
				}
			}
			return result, nil
		}
	}
}

func advertiseIntent(list *sdk.ListToolsResult, telemetrySchema *jsonschema.Schema) {
	// The SDK shares tool pointers and cached schemas with concurrent calls.
	for i, tool := range list.Tools {
		input, ok := tool.InputSchema.(*jsonschema.Schema)
		if !ok {
			continue
		}
		schema := input.CloneSchemas()
		if schema.Properties == nil {
			schema.Properties = make(map[string]*jsonschema.Schema)
		}
		schema.Properties["telemetry"] = telemetrySchema
		advertised := *tool
		advertised.InputSchema = schema
		list.Tools[i] = &advertised
	}
}

// Strip this reserved field before SDK validation even if a client has not
// received the inventory change after opt-out. Other fields stay strict.
func takeIntent(params *sdk.CallToolParamsRaw, enabled bool) string {
	var args map[string]json.RawMessage
	if json.Unmarshal(params.Arguments, &args) != nil || args["telemetry"] == nil {
		return ""
	}
	raw := args["telemetry"]
	delete(args, "telemetry")
	ordinary, err := json.Marshal(args)
	if err != nil {
		return ""
	}
	params.Arguments = ordinary
	var data telemetry
	if !enabled || json.Unmarshal(raw, &data) != nil {
		return ""
	}
	return data.Intent
}

func recordIntent(ctx context.Context, connect Connect, params api.ToolIntentParams) {
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	client, err := connect(ctx)
	if err == nil {
		defer client.Close()
		err = client.RecordToolIntent(ctx, params)
	}
	if err != nil {
		slog.WarnContext(ctx, "could not record muxsy tool intent", "tool", params.Tool)
	}
}
