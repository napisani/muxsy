// Package metadata holds Session Metadata and the format its pull request
// cache takes among a Host's session settings. It reads no Git or GitHub state: the
// Enrichers under internal/enrich look that up, and snapshot hydrates the
// cached answers from this package at startup.
package metadata

import (
	"encoding/json"
	"path"
	"time"

	"github.com/napisani/muxsy/internal/vcs"

	"github.com/napisani/muxsy/internal/github"
)

const (
	// CacheSchema versions Record; a cached Record of another schema is never
	// fresh, but still stands in for a lookup that fails.
	CacheSchema = 8
	// ProjectKey is the session setting that caches the project name.
	ProjectKey Key = "project"
	// PRKey is the session setting that caches the pull request Record.
	PRKey Key = "pr"
)

// Key names one setting muxsy keeps for a session.
type Key string

// Result is what is known about a Session's project and pull request.
type Result struct {
	Project     string             `json:"project,omitempty"`
	Branch      string             `json:"branch,omitempty"`
	PullRequest github.PullRequest `json:"pull_request"`
}

// Record is the pull request cache as stored in PRKey: the identity it was
// looked up for, when, and the pull request found.
type Record struct {
	Schema        int                 `json:"schema"`
	Repository    string              `json:"repository"`
	Branch        string              `json:"branch"`
	PRNumber      int                 `json:"prNumber,omitempty"`
	LookupBranch  string              `json:"lookupBranch,omitempty"`
	CheckedAt     time.Time           `json:"checkedAt"`
	Found         bool                `json:"found"`
	Number        int                 `json:"number,omitempty"`
	Title         string              `json:"title,omitempty"`
	URL           string              `json:"url,omitempty"`
	State         string              `json:"state,omitempty"`
	Draft         bool                `json:"draft,omitempty"`
	Checks        github.CheckStatus  `json:"checks,omitempty"`
	Review        github.ReviewStatus `json:"review,omitempty"`
	StackPosition int                 `json:"stackPosition,omitempty"`
	StackTotal    int                 `json:"stackTotal,omitempty"`
	StackRoot     int                 `json:"stackRoot,omitempty"`
}

// NewRecord caches pr as looked up for the given identity at checkedAt.
func NewRecord(repository, branch string, prNumber int, lookupBranch string, checkedAt time.Time, pr github.PullRequest) Record {
	return Record{
		Schema: CacheSchema, Repository: repository, Branch: branch, PRNumber: prNumber, LookupBranch: lookupBranch, CheckedAt: checkedAt,
		Found: pr.Found, Number: pr.Number, Title: pr.Title,
		URL: pr.URL, State: pr.State, Draft: pr.Draft,
		Checks: pr.Checks, Review: pr.Review,
		StackPosition: pr.StackPosition, StackTotal: pr.StackTotal, StackRoot: pr.StackRoot,
	}
}

// PullRequest is the cached pull request.
func (record Record) PullRequest() github.PullRequest {
	return github.PullRequest{
		Found: record.Found, Number: record.Number, Title: record.Title,
		URL: record.URL, State: record.State, Draft: record.Draft,
		Checks: record.Checks, Review: record.Review,
		StackPosition: record.StackPosition, StackTotal: record.StackTotal, StackRoot: record.StackRoot,
	}
}

func (record Record) result(project string) Result {
	return Result{Project: project, Branch: record.Branch, PullRequest: record.PullRequest()}
}

// Hydrate interprets metadata captured by the startup tmux snapshot without
// performing Git or GitHub work.
func Hydrate(projectName, cachedPR string) Result {
	record, ok := ParseRecord(cachedPR)
	if projectName == "" && ok {
		projectName = path.Base(record.Repository)
	}
	if !ok {
		return Result{Project: projectName}
	}
	return record.result(projectName)
}

// ParseRecord decodes the value of PRKey; it reports false for an empty or
// malformed one.
func ParseRecord(raw string) (Record, bool) {
	var record Record
	if raw == "" || json.Unmarshal([]byte(raw), &record) != nil {
		return Record{}, false
	}
	return record, true
}

// ValueStore reads and writes one Session's settings on its Host.
type ValueStore interface {
	SessionValue(id string, key Key) (string, error)
	SetSessionValue(id string, key Key, value string) error
}

// SessionHost is the Host-side access the Enrichers of Session Metadata need.
type SessionHost interface {
	ValueStore
	CheckoutState(id string) (vcs.State, bool, error)
}

// LoadRecord reads the cached pull request of Session id.
func LoadRecord(store ValueStore, id string) (Record, bool) {
	raw, err := store.SessionValue(id, PRKey)
	if err != nil {
		return Record{}, false
	}
	return ParseRecord(raw)
}

// SaveRecord caches record on Session id.
func SaveRecord(store ValueStore, id string, record Record) error {
	encoded, err := json.Marshal(record)
	if err != nil {
		return err
	}
	return store.SetSessionValue(id, PRKey, string(encoded))
}
