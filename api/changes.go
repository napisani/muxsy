package api

const (
	CompareWorktree   = "worktree"
	ComparePublished  = "published"
	CompareEverything = "everything"
)

// SessionChangesParams names a pane in a session and optionally filters changed
// files by a smart-case regular expression over their current text.
type SessionChangesParams struct {
	Host        string `json:"host,omitempty"`
	Session     string `json:"session"`
	Pane        string `json:"pane"`
	Comparison  string `json:"comparison,omitempty"`
	Handle      string `json:"handle,omitempty"`
	Contains    string `json:"contains,omitempty"`
	Path        string `json:"path,omitempty"`
	FullContext bool   `json:"full_context,omitempty"`
}

func (p SessionChangesParams) RequiredProtocol() Protocol {
	if p.Comparison != "" && p.Comparison != CompareWorktree {
		return Protocol{Major: 3, Minor: 28}
	}
	if p.Comparison != "" || p.Handle != "" {
		return Protocol{Major: 3, Minor: 27}
	}
	if p.FullContext {
		return Protocol{Major: 3, Minor: 24}
	}
	return Protocol{Major: 3, Minor: 18}
}

// Review identifies an open comparison. Handle is temporary and scoped to
// the original session, pane and checkout. Key is stable across opens.
type Review struct {
	Handle     string     `json:"handle"`
	Key        string     `json:"key"`
	Comparison string     `json:"comparison"`
	Before     string     `json:"before"`
	After      string     `json:"after,omitempty"`
	Live       bool       `json:"live"`
	Published  *Published `json:"published,omitempty"`
}

// Published describes the versions a line's review has published, not the
// computed point where they parted.
type Published struct {
	ID             string `json:"id"`
	Label          string `json:"label"`
	Noun           string `json:"noun"`
	Repository     string `json:"repository"`
	HeadRepository string `json:"head_repository"`
	BaseLine       string `json:"base_line"`
	HeadLine       string `json:"head_line"`
	Base           string `json:"base"`
	Head           string `json:"head"`
}

type SessionChanges struct {
	Review      *Review       `json:"review,omitempty"`
	FullContext bool          `json:"full_context,omitempty"`
	Root        string        `json:"root"`
	Files       []ChangedFile `json:"files"`
	Unsearched  int           `json:"unsearched"`
}

// SessionDiffParams names the pane for a local picker's external diff viewer.
// Agent, if supplied, is the run selected in the Inbox.
type SessionDiffParams struct {
	Session    string `json:"session"`
	Pane       string `json:"pane"`
	Agent      string `json:"agent,omitempty"`
	Comparison string `json:"comparison,omitempty"`
}

// SessionDiffContext gives the local viewer resolved versions, not a read handle.
type SessionDiffContext struct {
	Root         string `json:"root"`
	Comparison   string `json:"comparison,omitempty"`
	Before       string `json:"before,omitempty"`
	After        string `json:"after,omitempty"`
	Live         bool   `json:"live,omitempty"`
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
