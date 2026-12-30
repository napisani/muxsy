package store

import (
	"context"
	"encoding/json"
)

// PluginLimit bounds what one plugin keeps.
type PluginLimit struct{ Values, Bytes int }

// PluginValues keeps the JSON values of plugins' backends by plugin and key.
// A session, by its short ID, scopes a value to that Session, whose removal
// removes it; empty is the host's.
type PluginValues interface {
	Get(ctx context.Context, plugin, session, key string) (json.RawMessage, bool, error)
	// Set stores value, or removes the key when value is nil. A session that
	// is gone is ErrNotFound, and a plugin past limit ErrLimit.
	Set(ctx context.Context, plugin, session, key string, value json.RawMessage, limit PluginLimit) error
	// Keys are the keys that start with prefix, in order.
	Keys(ctx context.Context, plugin, session, prefix string) ([]string, error)
}
