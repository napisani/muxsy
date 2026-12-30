package store

import (
	"context"
	"encoding/json"
	"time"
)

// WidgetVersion is the HTML a widget had until Revision was revised.
type WidgetVersion struct {
	Revision uint64
	HTML     string
}

// PinnedWidget is a widget a person pinned to a host's Home, which outlives
// the Session it was pinned from.
type PinnedWidget struct {
	ID       string          `json:"id"`
	Title    string          `json:"title"`
	HTML     string          `json:"html"`
	Data     json.RawMessage `json:"data"`
	State    json.RawMessage `json:"state"`
	Revision uint64          `json:"revision"`
	Updated  time.Time       `json:"updated"`
	Kept     []WidgetVersion `json:"kept,omitempty"`
	// Version counts the state's changes.
	Version uint64 `json:"version"`
	// Identity is the agent identity that made it, which its messages go to;
	// empty when no agent did.
	Identity string    `json:"identity,omitempty"`
	Pinned   time.Time `json:"pinned"`
}

// PinnedWidgets keeps a host's pinned widgets.
type PinnedWidgets interface {
	// List is every pinned widget, in the order they were pinned.
	List(ctx context.Context) ([]PinnedWidget, error)
	// Put stores a widget under its ID. A host keeps at most limit: one more
	// is ErrLimit.
	Put(ctx context.Context, widget PinnedWidget, limit int) error
	// Remove forgets a widget; one that is gone is ErrNotFound.
	Remove(ctx context.Context, id string) error
}
