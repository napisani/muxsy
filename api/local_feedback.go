package api

const (
	// MaxFeedbackBytes limits local CLI reports, MCP reports and tool intent.
	MaxFeedbackBytes = 500

	// These audit actions identify records from the original 3.36 writer.
	AuditFeedbackUser  = "feedback.user"
	AuditFeedbackAgent = "feedback.agent"
	AuditToolIntent    = "feedback.intent"
)

// FeedbackParams holds a person's or an agent's report. The daemon assigns
// its source from the connection, not from the payload.
type FeedbackParams struct {
	Text string `json:"text"`
	Tool string `json:"tool,omitempty"`
}

// ToolIntentParams is the MCP adapter's record of a handled tool call.
type ToolIntentParams struct {
	Tool   string `json:"tool"`
	Intent string `json:"intent"`
	Failed bool   `json:"failed,omitempty"`
}
