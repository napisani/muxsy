package api

// SessionChangesParams names a pane in a session and optionally filters changed
// files by a smart-case regular expression over their current text.
type SessionChangesParams struct {
	Host     string `json:"host,omitempty"`
	Session  string `json:"session"`
	Pane     string `json:"pane"`
	Contains string `json:"contains,omitempty"`
	Path     string `json:"path,omitempty"`
}

type SessionChanges struct {
	Root       string        `json:"root"`
	Files      []ChangedFile `json:"files"`
	Unsearched int           `json:"unsearched"`
}

type ChangedFile struct {
	Path     string `json:"path"`
	Status   string `json:"status"`
	Patch    string `json:"patch"`
	Problem  string `json:"problem,omitempty"`
	Deferred bool   `json:"deferred,omitempty"`
}
