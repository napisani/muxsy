package api

type FileTarget struct {
	Host    string `json:"host,omitempty"`
	Session string `json:"session"`
	Pane    string `json:"pane"`
}

type SessionFilesParams struct {
	FileTarget
	Directory  *string  `json:"directory,omitempty"`
	Find       *string  `json:"find,omitempty"`
	Offset     int      `json:"offset,omitempty"`
	Expected   string   `json:"expected,omitempty"`
	Kinds      []string `json:"kinds,omitzero"`
	CountKinds bool     `json:"count_kinds,omitempty"`
}

type SessionFiles struct {
	Checkout    string         `json:"checkout"`
	Paths       []string       `json:"paths"`
	Directories []string       `json:"directories,omitempty"`
	Next        int            `json:"next,omitempty"`
	KindCounts  map[string]int `json:"kind_counts,omitempty"`
}

type SessionFileParams struct {
	FileTarget
	Checkout string `json:"checkout"`
	Path     string `json:"path"`
}

type SessionFile struct {
	Text        string `json:"text"`
	Fingerprint string `json:"fingerprint"`
}

type SessionSearchParams struct {
	FileTarget
	Kinds         []string `json:"kinds,omitzero"`
	Checkout      string   `json:"checkout"`
	SearchID      string   `json:"search_id,omitempty"`
	Query         string   `json:"query"`
	Regex         bool     `json:"regex,omitempty"`
	CaseSensitive bool     `json:"case_sensitive,omitempty"`
	Include       string   `json:"include,omitempty"`
	Exclude       string   `json:"exclude,omitempty"`
}

type SessionCancelSearchParams struct {
	Host     string `json:"host,omitempty"`
	SearchID string `json:"search_id"`
}

type SessionSearch struct {
	Matches   []FileMatch `json:"matches"`
	Skipped   int         `json:"skipped"`
	Truncated bool        `json:"truncated"`
}

type FileMatch struct {
	Path string `json:"path"`
	Line int    `json:"line"`
	Text string `json:"text"`
}
