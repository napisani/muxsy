package sqlite

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
)

//go:embed sql/migrations/*.sql
var migrationFiles embed.FS

// migration is one numbered script; its version is the number it begins with.
type migration struct {
	version int
	name    string
	script  string
}

// ErrNewer reports a database a newer muxsy migrated.
var ErrNewer = errors.New("the database is a newer format")

// loadMigrations are the embedded scripts, in version order. A script named
// out of order or twice is a mistake in this build, not in the data.
func loadMigrations() ([]migration, error) {
	entries, err := migrationFiles.ReadDir("sql/migrations")
	if err != nil {
		return nil, err
	}
	var found []migration
	for _, entry := range entries {
		number, _, ok := strings.Cut(entry.Name(), "_")
		version, convErr := strconv.Atoi(number)
		if !ok || convErr != nil || version < 1 {
			return nil, fmt.Errorf("migration %q does not begin with a version and an underscore", entry.Name())
		}
		script, err := migrationFiles.ReadFile(path.Join("sql/migrations", entry.Name()))
		if err != nil {
			return nil, err
		}
		found = append(found, migration{version: version, name: entry.Name(), script: string(script)})
	}
	slices.SortFunc(found, func(a, b migration) int { return a.version - b.version })
	for index, one := range found {
		if one.version != index+1 {
			return nil, fmt.Errorf("migration %q follows version %d: versions are consecutive from 1", one.name, index)
		}
	}
	return found, nil
}

// migrate runs the scripts the database has not had, each in a transaction
// that also records its version, after backing up a database that holds data.
func (db *DB) migrate(ctx context.Context) error {
	scripts, err := loadMigrations()
	if err != nil {
		return err
	}
	return db.apply(ctx, scripts)
}

func (db *DB) apply(ctx context.Context, scripts []migration) error {
	var current int
	if err := db.write.QueryRowContext(ctx, "PRAGMA user_version").Scan(&current); err != nil {
		return err
	}
	target := len(scripts)
	switch {
	case current > target:
		return fmt.Errorf("version %d, newer than this muxsy's %d; upgrade muxsy (the file is left as it is): %w", current, target, ErrNewer)
	case current == target:
		return nil
	case current > 0:
		if err := db.backUp(ctx, current); err != nil {
			return err
		}
	}
	for _, one := range scripts[current:] {
		err := db.inTx(ctx, func(tx *sql.Tx) error {
			if _, err := tx.ExecContext(ctx, one.script); err != nil {
				return err
			}
			_, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", one.version))
			return err
		})
		if err != nil {
			return fmt.Errorf("migration %s: %w", one.name, err)
		}
	}
	return nil
}

// backUp copies the database, as it is at version, to a file beside it,
// replacing the copy an earlier migration made.
func (db *DB) backUp(ctx context.Context, version int) error {
	backup := fmt.Sprintf("%s.v%d.bak", db.path, version)
	if err := os.Remove(backup); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if _, err := db.write.ExecContext(ctx, "VACUUM INTO ?", backup); err != nil {
		return fmt.Errorf("back up the database before migrating it: %w", err)
	}
	return nil
}
