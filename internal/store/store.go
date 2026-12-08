// Package store is what the daemon keeps that its multiplexer does not: the
// models, and the repository interfaces its packages depend on. The SQLite
// implementation is in store/sqlite (ADR 0024); nothing here knows SQL.
package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

// ErrNotFound reports a record that is not there.
var ErrNotFound = errors.New("not found")

// ErrLimit reports a write refused because its owner holds as many records
// as it may.
var ErrLimit = errors.New("the limit is reached")

// DefaultDir is MUXSY_STATE_DIR, else a directory derived from HOME alone, so
// a daemon started by the login service and one started from a shell share it.
func DefaultDir() (string, error) {
	if dir := os.Getenv("MUXSY_STATE_DIR"); dir != "" {
		return filepath.Abs(dir)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("no directory for the daemon's state: %w", err)
	}
	if runtime.GOOS == "darwin" {
		return filepath.Join(home, "Library", "Application Support", "muxsy"), nil
	}
	return filepath.Join(home, ".local", "state", "muxsy"), nil
}

// DatabasePath is the database in dir.
func DatabasePath(dir string) string { return filepath.Join(dir, "muxsy.db") }
