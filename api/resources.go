package api

import "time"

// AgentFeatures is absent on peers that do not advertise adapter support.
type AgentFeatures struct {
	Model              bool `json:"model,omitempty"`
	Effort             bool `json:"effort,omitempty"`
	Context            bool `json:"context,omitempty"`
	Usage              bool `json:"usage,omitempty"`
	Duration           bool `json:"duration,omitempty"`
	Compaction         bool `json:"compaction,omitempty"`
	Failure            bool `json:"failure,omitempty"`
	ConversationTuning bool `json:"conversation_tuning,omitempty"`
}

// AgentResources holds last-known native observations, not cumulative costs.
type AgentResources struct {
	Context     *ContextEstimate `json:"context,omitempty"`
	Request     *RequestSample   `json:"request,omitempty"`
	CompactedAt time.Time        `json:"compacted_at,omitzero"`
	Failure     string           `json:"failure,omitempty"`
}

type ContextEstimate struct {
	At     time.Time `json:"at"`
	Used   int64     `json:"used"`
	Window int64     `json:"window"`
}

type RequestSample struct {
	At         time.Time   `json:"at"`
	Usage      *TokenUsage `json:"usage,omitempty"`
	DurationMS *int64      `json:"duration_ms,omitempty"`
}

type TokenUsage struct {
	Input      int64 `json:"input"`
	Output     int64 `json:"output"`
	CacheRead  int64 `json:"cache_read"`
	CacheWrite int64 `json:"cache_write"`
}
