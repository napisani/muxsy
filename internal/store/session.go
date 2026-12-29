package store

import "github.com/napisani/muxsy/internal/mux"

// Session is one multiplexer session the daemon minted a short id for, and
// its settings.
type Session struct {
	// ShortID is "s" and a number in base 36, never reused on a host.
	ShortID  string
	Instance mux.InstanceID
	MuxID    mux.SessionID
	// Created is the multiplexer's creation time, which tells a session from
	// a later one that reuses its id.
	Created       string
	Category      string
	Alert         string
	RemoveBlocked string
	// Project, Review and Work are the latest lookups' answers, as
	// metadata.Hydrate reads them.
	Project string
	Review  string
	Work    string
	// Labels is a JSON object of the person's labels, empty without any.
	Labels string
}

// SessionField names one setting of a Session.
type SessionField string

const (
	SessionCategory      SessionField = "category"
	SessionAlert         SessionField = "alert"
	SessionRemoveBlocked SessionField = "remove_blocked"
	SessionProject       SessionField = "project"
	SessionReview        SessionField = "review"
	SessionWork          SessionField = "work"
	SessionLabels        SessionField = "labels"
)
