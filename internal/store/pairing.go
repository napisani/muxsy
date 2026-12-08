package store

import (
	"time"

	"github.com/napisani/muxsy/api"
)

// Pairing is one paired host's full-control token, kept only as a hash.
type Pairing struct {
	// ID is "p" and a number.
	ID        string
	Label     string
	Kind      api.PairingKind
	TokenHash string
	Created   time.Time
}

// Peer is this daemon's token for another host's daemon.
type Peer struct {
	Token string
	// Target is the ssh destination the token was paired through.
	Target string
}
