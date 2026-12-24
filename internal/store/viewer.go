package store

import (
	"time"

	"github.com/napisani/muxsy/internal/mux"
)

// Viewer is the multiplexer client a host window attached through.
type Viewer struct {
	// PID is the client's process.
	PID int
	// Session is where muxsy last put the client.
	Session mux.SessionID
	// Registered is when the client attached; Missing is since when no
	// client has had its pid, zero while one does.
	Registered time.Time
	Missing    time.Time
}
