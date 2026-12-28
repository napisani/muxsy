package api

import "time"

// The restore methods rebuild a host's sessions from the layout muxsy pinned
// when its multiplexer last restarted (3.9). They run on the one host they
// name; an empty Host is the daemon's own.
const (
	MethodRestoreRun     = "restore.run"
	MethodRestoreDiscard = "restore.discard"
)

// RestoreProtocol is the protocol a peer needs to take restore calls.
var RestoreProtocol = Protocol{Major: 3, Minor: 9}

// RestoreRunParams restores Host's sessions; with DryRun it changes nothing
// and reports what it would do. The result is a RestoreReport.
type RestoreRunParams struct {
	Host       string  `json:"host,omitempty"`
	DryRun     bool    `json:"dry_run,omitempty"`
	LayoutOnly bool    `json:"layout_only,omitempty"`
	From       *Sender `json:"from,omitempty"`
}

// RequiredProtocol prevents a host ignoring LayoutOnly from launching programs.
func (p RestoreRunParams) RequiredProtocol() Protocol {
	if p.LayoutOnly {
		return Protocol{Major: 3, Minor: 23}
	}
	return RestoreProtocol
}

// RestoreReport is what a restore did, or with a dry run would do. A session
// whose name is live is Skipped and left alone.
type RestoreReport struct {
	// Source is when the layout it used was taken.
	Source    time.Time         `json:"source"`
	Restored  []string          `json:"restored"`
	Skipped   []string          `json:"skipped"`
	Started   []RestoreStarted  `json:"started"`
	Fallbacks []RestoreFallback `json:"fallbacks"`
	Failed    []RestoreFailure  `json:"failed"`
	Warnings  []string          `json:"warnings"`
}

// RestoreStarted is a program or agent started again; Agent is the new
// agent's id, empty for a program and for a dry run.
type RestoreStarted struct {
	Session string `json:"session"`
	Program string `json:"program"`
	Agent   string `json:"agent,omitempty"`
}

// RestoreFallback is a pane left as a shell though its program was listed,
// and why.
type RestoreFallback struct {
	Session string `json:"session"`
	Window  string `json:"window"`
	Program string `json:"program"`
	Reason  string `json:"reason"`
}

// RestoreFailure is a session restore could not make.
type RestoreFailure struct {
	Session string `json:"session"`
	Error   string `json:"error"`
}

// RestoreDiscardParams removes Host's pinned layout.
type RestoreDiscardParams struct {
	Host string  `json:"host,omitempty"`
	From *Sender `json:"from,omitempty"`
}
