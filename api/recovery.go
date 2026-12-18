package api

// LaunchFailure is a managed run still occupying an exited pane (3.30).
type LaunchFailure struct {
	Run     string `json:"run"`
	Kind    string `json:"kind"`
	Startup bool   `json:"startup,omitempty"`
	Retry   bool   `json:"retry,omitempty"`
	Resend  bool   `json:"resend,omitempty"`
}

type RecoverParams struct {
	// Last confirms dismissal may remove the entire session.
	Last    bool    `json:"last,omitempty"`
	Host    string  `json:"host,omitempty"`
	Session string  `json:"session"`
	Pane    string  `json:"pane"`
	Run     string  `json:"run"`
	Action  string  `json:"action"`
	Resend  bool    `json:"resend,omitempty"`
	From    *Sender `json:"from,omitempty"`
}

type Recovered struct {
	Run      string   `json:"run,omitempty"`
	Send     string   `json:"send,omitempty"`
	Warnings []string `json:"warnings,omitempty"`
}
