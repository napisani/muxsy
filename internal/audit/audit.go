// Package audit is the record of what agents did through muxsy: one entry
// per action. An agent has its user's rights over every session, so this
// record is how the user sees what it did. The daemon's database keeps it
// (store/sqlite); this package says what an entry and a query are.
package audit

import (
	"context"
	"time"
	"unicode/utf8"
)

// Entry is one action an agent took.
type Entry struct {
	Time time.Time `json:"time"`
	// Agent is the acting agent's id, Kind its program and Pane where it runs.
	Agent string `json:"agent"`
	Kind  string `json:"kind"`
	Pane  string `json:"pane"`
	// Action is the method called, such as send or session.remove.
	Action string `json:"action"`
	Target string `json:"target,omitempty"`
	Detail string `json:"detail,omitempty"`
	// Error is why the action failed, empty when it succeeded.
	Error string `json:"error,omitempty"`
}

// MaxDetail bounds what an entry repeats of an action's text.
const MaxDetail = 500

// Bounded is entry with its detail cut to MaxDetail.
func (e Entry) Bounded() Entry {
	if len(e.Detail) > MaxDetail {
		end := MaxDetail
		for end > 0 && !utf8.RuneStart(e.Detail[end]) {
			end--
		}
		e.Detail = e.Detail[:end] + "…"
	}
	return e
}

// Filter picks entries; zero fields match anything.
type Filter struct {
	Agent string `json:"agent,omitempty"`
	// Action matches an action, or the actions beneath it: "session" picks
	// "session.remove".
	Action string    `json:"action,omitempty"`
	Since  time.Time `json:"since,omitzero"`
	// Limit keeps the newest entries; zero keeps all.
	Limit           int `json:"limit,omitempty"`
	ExcludeFeedback bool
}

// Log keeps entries.
type Log interface {
	Append(ctx context.Context, entry Entry) error
	// Query is the entries filter picks, oldest first.
	Query(ctx context.Context, filter Filter) ([]Entry, error)
}
