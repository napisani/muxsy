package daemon

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"time"

	"github.com/napisani/muxsy/api"
)

func (s *Server) submitFeedback(ctx context.Context, p api.FeedbackParams) error {
	if ctx.Value(pairingKey{}) != nil {
		return feedbackForbidden("feedback is accepted only on the local unix socket")
	}
	return s.saveLocalFeedback(ctx, localFeedback{tool: p.Tool, text: p.Text})
}

func (s *Server) recordToolIntent(ctx context.Context, p api.ToolIntentParams) error {
	if ctx.Value(mcpCaller{}) == nil {
		return feedbackForbidden("tool intent is accepted only from the MCP adapter")
	}
	if p.Tool == "" {
		return &api.Error{Code: api.CodeInvalidParams, Message: "a tool name is required"}
	}
	outcome := "succeeded"
	if p.Failed {
		outcome = "failed"
	}
	return s.saveLocalFeedback(ctx, localFeedback{
		tool: p.Tool, text: p.Intent, outcome: outcome, intent: true,
	})
}

var feedbackToolName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

type localFeedback struct {
	tool, text, outcome string
	intent              bool
}

func (s *Server) saveLocalFeedback(ctx context.Context, report localFeedback) error {
	if !s.feedbackEnabled() {
		return api.Disabled("developer feedback")
	}
	message := feedbackMessage(report.text)
	if len(message) == 0 || len(report.text) > api.MaxFeedbackBytes {
		return &api.Error{
			Code: api.CodeInvalidParams, Message: fmt.Sprintf("feedback or intent must be 1–%d bytes", api.MaxFeedbackBytes),
		}
	}
	if report.tool != "" && !feedbackToolName.MatchString(report.tool) {
		return &api.Error{Code: api.CodeInvalidParams, Message: "feedback tool must be a muxsy MCP tool name"}
	}
	details := map[string]string{"captured_at": time.Now().UTC().Format(time.RFC3339)}
	if report.tool != "" {
		details["tool"] = report.tool
	}
	agent, tracked := s.callerAgent(ctx)
	title := "MCP feedback"
	if report.intent {
		title = "MCP intent"
	} else if ctx.Value(mcpCaller{}) == nil {
		title = "CLI feedback"
		if tracked || s.ranByDaemon(ctx) {
			return feedbackForbidden("agents report through send_feedback, not muxsy feedback")
		}
		ancestry, _ := ctx.Value(peerKey{}).([]int)
		if len(ancestry) == 0 || s.deps.Agents == nil {
			details["caller"] = "unverified"
		}
	}
	if tracked {
		details["agent"], details["kind"], details["pane"] = agent.ID, string(agent.Kind), string(agent.Pane)
	}
	if report.outcome != "" {
		details["outcome"] = report.outcome
	}
	metadata, err := json.MarshalIndent(details, "    ", "  ")
	if err != nil {
		return err
	}
	var id [16]byte
	rand.Read(id[:])
	return s.saveFeedback(ctx, hex.EncodeToString(id[:]), feedbackNote{
		title: title, message: message, metadata: string(metadata), intent: report.intent,
	})
}

func feedbackForbidden(message string) *api.Error {
	return &api.Error{Code: api.CodeForbidden, Message: message}
}
