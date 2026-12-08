// Package sqlitetest opens a database for a test.
package sqlitetest

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/napisani/muxsy/internal/store/sqlite"
)

// Open is a new database in the test's temporary directory, closed when the
// test ends.
func Open(t testing.TB) *sqlite.DB {
	t.Helper()
	db, err := sqlite.Open(context.Background(), filepath.Join(t.TempDir(), "muxsy.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}
