package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	// The driver registers itself as "sqlite".
	_ "modernc.org/sqlite"

	"github.com/napisani/muxsy/internal/private"
)

// applicationID marks a file as muxsy's: "muxs".
const applicationID = 0x6d757873

// minVersion is the oldest SQLite muxsy runs on: 3.51.3 fixes the WAL-reset
// bug, which could corrupt a database that a write and a checkpoint raced on.
var minVersion = [3]int{3, 51, 3}

// busyTimeout is how long a connection waits for a lock another holds.
const busyTimeout = 5000

// maxReaders bounds the reader pool; a daemon's reads are short.
const maxReaders = 8

// DB is the daemon's database.
type DB struct {
	path        string
	read, write *sql.DB
}

// ErrNotMuxsy reports a file that is a database of another application.
var ErrNotMuxsy = errors.New("the file is not a muxsy database")

// Open opens the database at path, creating it, with its directory, when
// there is none, and migrating it to this build's schema. A file that is not
// a muxsy database, is damaged, or is from a newer muxsy is an error naming
// it and is left as it is.
func Open(ctx context.Context, path string) (*DB, error) {
	if err := private.Dir(filepath.Dir(path)); err != nil {
		return nil, err
	}
	if err := private.File(path); err != nil {
		return nil, err
	}
	_, statErr := os.Stat(path)
	existed := statErr == nil
	if existed {
		// The writer's pragmas change a file's header, so a file that is not
		// ours is looked at read-only first.
		if err := checkOwner(ctx, path); err != nil {
			return nil, fmt.Errorf("open %s: %w", path, err)
		}
	}
	write, err := sql.Open("sqlite", dsn(path, true))
	if err != nil {
		return nil, err
	}
	// One writer: SQLite admits one, so writers queue on this pool rather
	// than collide in the library.
	write.SetMaxOpenConns(1)
	db := &DB{path: path, write: write}
	if err := db.prepare(ctx, existed); err != nil {
		_ = write.Close()
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	// The file exists now; its WAL and shared-memory files take its mode.
	if err := os.Chmod(path, 0o600); err != nil {
		_ = write.Close()
		return nil, err
	}
	read, err := sql.Open("sqlite", dsn(path, false))
	if err != nil {
		_ = write.Close()
		return nil, err
	}
	read.SetMaxOpenConns(maxReaders)
	db.read = read
	return db, nil
}

// Close closes both pools.
func (db *DB) Close() error {
	return errors.Join(db.read.Close(), db.write.Close())
}

// Path is the database file.
func (db *DB) Path() string { return db.path }

// dsn is path as a driver URI. The driver runs each _pragma on every
// connection it opens, which is the only way to set one for a whole pool.
func dsn(path string, writer bool) string {
	values := url.Values{}
	values.Add("_pragma", fmt.Sprintf("busy_timeout(%d)", busyTimeout))
	values.Add("_pragma", "foreign_keys(1)")
	if writer {
		values.Add("_pragma", "journal_mode(WAL)")
		values.Add("_pragma", "synchronous(NORMAL)")
		values.Add("_txlock", "immediate")
	} else {
		values.Add("_pragma", "query_only(1)")
	}
	return (&url.URL{Scheme: "file", Path: path, RawQuery: values.Encode()}).String()
}

// prepare checks the library and the file, then brings the schema up to date.
func (db *DB) prepare(ctx context.Context, existed bool) error {
	if err := db.checkVersion(ctx); err != nil {
		return err
	}
	id, tables, err := ownership(ctx, db.write)
	if err != nil {
		return err
	}
	switch {
	case id == applicationID:
	case id == 0 && tables == 0:
		if _, err := db.write.ExecContext(ctx, fmt.Sprintf("PRAGMA application_id = %d", applicationID)); err != nil {
			return err
		}
	default:
		return ErrNotMuxsy
	}
	if existed && tables > 0 {
		if err := db.checkIntegrity(ctx); err != nil {
			return err
		}
	}
	return db.migrate(ctx)
}

// checkOwner refuses an existing file that holds another application's data.
func checkOwner(ctx context.Context, path string) error {
	values := url.Values{"mode": {"ro"}}
	probe, err := sql.Open("sqlite", (&url.URL{Scheme: "file", Path: path, RawQuery: values.Encode()}).String())
	if err != nil {
		return err
	}
	defer probe.Close()
	id, tables, err := ownership(ctx, probe)
	if err != nil {
		return fmt.Errorf("read the file: %w", err)
	}
	if id != applicationID && (id != 0 || tables > 0) {
		return ErrNotMuxsy
	}
	return nil
}

// ownership is a database's application id and how many tables and indexes
// it holds.
func ownership(ctx context.Context, db *sql.DB) (id, tables int, err error) {
	if err := db.QueryRowContext(ctx, "PRAGMA application_id").Scan(&id); err != nil {
		return 0, 0, err
	}
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master").Scan(&tables); err != nil {
		return 0, 0, fmt.Errorf("read the file: %w", err)
	}
	return id, tables, nil
}

// checkVersion refuses a library older than minVersion.
func (db *DB) checkVersion(ctx context.Context) error {
	var version string
	if err := db.write.QueryRowContext(ctx, "SELECT sqlite_version()").Scan(&version); err != nil {
		return err
	}
	var found [3]int
	for index, part := range strings.SplitN(version, ".", 3) {
		if index > 2 {
			break
		}
		number, err := strconv.Atoi(part)
		if err != nil {
			return fmt.Errorf("SQLite version %q is not major.minor.patch", version)
		}
		found[index] = number
	}
	for index := range found {
		switch {
		case found[index] > minVersion[index]:
			return nil
		case found[index] < minVersion[index]:
			return fmt.Errorf("SQLite %s is older than %d.%d.%d, which has the WAL-reset fix", version, minVersion[0], minVersion[1], minVersion[2])
		}
	}
	return nil
}

// checkIntegrity runs SQLite's own check of a database made by an earlier run.
func (db *DB) checkIntegrity(ctx context.Context) error {
	rows, err := db.write.QueryContext(ctx, "PRAGMA integrity_check")
	if err != nil {
		return err
	}
	defer rows.Close()
	var problems []string
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			return err
		}
		if line != "ok" {
			problems = append(problems, line)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if len(problems) > 0 {
		return fmt.Errorf("the database is damaged: %s", strings.Join(problems[:min(len(problems), 3)], "; "))
	}
	return nil
}

// inTx runs change in a write transaction, committing it unless change fails.
func (db *DB) inTx(ctx context.Context, change func(*sql.Tx) error) error {
	tx, err := db.write.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := change(tx); err != nil {
		return errors.Join(err, rollback(tx))
	}
	return tx.Commit()
}

// inReadTx runs read on one snapshot of the database, for reads that must
// agree with each other.
func (db *DB) inReadTx(ctx context.Context, read func(*sql.Tx) error) error {
	tx, err := db.read.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	return errors.Join(read(tx), rollback(tx))
}

// rollback undoes tx, and reports a failure other than the transaction
// being over already.
func rollback(tx *sql.Tx) error {
	if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
		return err
	}
	return nil
}

// Reset moves the database at path, with its write-ahead log and shared
// memory, aside under a name with the time in it, so the next daemon starts
// from an empty one, and returns where the database went; with none there is
// nothing to do. It never replaces an earlier backup.
func Reset(path string, now time.Time) (string, error) {
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	stamp := now.UTC().Format("20060102T150405Z")
	for attempt := 1; ; attempt++ {
		suffix := fmt.Sprintf(".%s.bak", stamp)
		if attempt > 1 {
			suffix = fmt.Sprintf(".%s-%d.bak", stamp, attempt)
		}
		// A link fails when the backup exists, where a rename would replace it.
		err := os.Link(path, path+suffix)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		if err := os.Remove(path); err != nil {
			return "", err
		}
		for _, side := range []string{"-wal", "-shm"} {
			if err := os.Rename(path+side, path+suffix+side); err != nil && !errors.Is(err, os.ErrNotExist) {
				return "", err
			}
		}
		return path + suffix, nil
	}
}
