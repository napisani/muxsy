package api

// SessionChangesParams names a pane in a session and optionally filters changed
// files by a smart-case regular expression over their current text.
type SessionChangesParams struct {
	Host        string `json:"host,omitempty"`
	Session     string `json:"session"`
	Pane        string `json:"pane"`
	Contains    string `json:"contains,omitempty"`
	Path        string `json:"path,omitempty"`
	FullContext bool   `json:"full_context,omitempty"`
}

func (p SessionChangesParams) RequiredProtocol() Protocol {
	if p.FullContext {
		return Protocol{Major: 3, Minor: 24}
	}
	return Protocol{Major: 3, Minor: 18}
}

type SessionChanges struct {
	FullContext bool          `json:"full_context,omitempty"`
	Root        string        `json:"root"`
	Files       []ChangedFile `json:"files"`
	Unsearched  int           `json:"unsearched"`
}

// SessionDiffParams names the pane for a local picker's external diff viewer.
// Agent, if supplied, is the run selected in the Inbox.
type SessionDiffParams struct {
	Session string `json:"session"`
	Pane    string `json:"pane"`
	Agent   string `json:"agent,omitempty"`
}

// SessionDiffContext contains only the checkout and optional live conversation identity.
type SessionDiffContext struct {
	Root         string `json:"root"`
	AgentKind    string `json:"agent_kind,omitempty"`
	Conversation string `json:"conversation,omitempty"`
}

type ChangedFile struct {
	Path         string `json:"path"`
	PreviousPath string `json:"previous_path,omitempty"`
	Status       string `json:"status"`
	Patch        string `json:"patch"`
	Problem      string `json:"problem,omitempty"`
	Deferred     bool   `json:"deferred,omitempty"`
}
