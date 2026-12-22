package api

import "time"

// UIFeedbackParams describes one observation, not a request to act on it.
// ID stays the same when retrying an unacknowledged submission.
type UIFeedbackParams struct {
	ID      string          `json:"id"`
	Message string          `json:"message"`
	Target  string          `json:"target,omitempty"`
	Context FeedbackContext `json:"context"`
}

// FeedbackContext is captured before opening the report dialog.
type FeedbackContext struct {
	CapturedAt time.Time         `json:"captured_at"`
	View       string            `json:"view"`
	Layout     string            `json:"layout"`
	Width      int               `json:"width"`
	Height     int               `json:"height"`
	Details    map[string]string `json:"details"`
}
