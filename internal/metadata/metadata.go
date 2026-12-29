// Package metadata holds Session Metadata and the format its review cache takes
// among a Host's session settings. It asks no source control or forge: the
// Enrichers under internal/enrich look that up, and snapshot hydrates the
// cached answers from this package at startup.
package metadata

import (
	"encoding/json"
	"time"

	"github.com/napisani/muxsy/internal/forge"
	"github.com/napisani/muxsy/internal/vcs"
)

const (
	// CacheSchema versions Record; one of another schema is not read.
	CacheSchema = 10
	// ProjectKey is the session setting that caches the project name.
	ProjectKey Key = "project"
	// ReviewKey is the session setting that caches the review Record.
	ReviewKey Key = "review"
	// WorkKey is the session setting that keeps the work last read.
	WorkKey Key = "work"
)

// Key names one setting muxsy keeps for a session.
type Key string

// Result is what is known about a Session's project and the review of its line.
type Result struct {
	Project string
	Line    string
	Review  forge.Review
	// Work is what the checkout holds that others may not have. It is zero
	// until read, and for a checkout with nothing of its own.
	Work vcs.Standing
}

// EncodeWork is the value WorkKey keeps.
func EncodeWork(work vcs.Standing) (string, error) {
	encoded, err := json.Marshal(work)
	return string(encoded), err
}

// parseWork decodes the value of WorkKey; anything else is none.
func parseWork(raw string) vcs.Standing {
	var work vcs.Standing
	if raw == "" || json.Unmarshal([]byte(raw), &work) != nil {
		return vcs.Standing{}
	}
	return work
}

// Record is the review cache as stored in ReviewKey: the checkout it was
// looked up for, when, and the review found.
type Record struct {
	Schema    int          `json:"schema"`
	Checkout  vcs.State    `json:"checkout"`
	CheckedAt time.Time    `json:"checked_at"`
	Review    forge.Review `json:"review"`
}

// NewRecord caches review as looked up for checkout at checkedAt.
func NewRecord(checkout vcs.State, checkedAt time.Time, review forge.Review) Record {
	return Record{Schema: CacheSchema, Checkout: checkout, CheckedAt: checkedAt, Review: review}
}

// Hydrate interprets metadata captured by the startup snapshot, asking nobody.
func Hydrate(projectName, cachedReview, cachedWork string) Result {
	work := parseWork(cachedWork)
	record, ok := ParseRecord(cachedReview)
	if !ok {
		return Result{Project: projectName, Work: work}
	}
	if projectName == "" {
		projectName = vcs.RepoName(record.Checkout.RemoteURL)
	}
	return Result{Project: projectName, Line: record.Checkout.Line, Review: record.Review, Work: work}
}

// ParseRecord decodes the value of ReviewKey; it reports false for one that is
// empty, malformed or of another schema.
func ParseRecord(raw string) (Record, bool) {
	var record Record
	if raw == "" || json.Unmarshal([]byte(raw), &record) != nil || record.Schema != CacheSchema {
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

// LoadRecord reads the cached review of Session id.
func LoadRecord(store ValueStore, id string) (Record, bool) {
	raw, err := store.SessionValue(id, ReviewKey)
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
	return store.SetSessionValue(id, ReviewKey, string(encoded))
}
