package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func openAt(t *testing.T, path string) *DB {
	t.Helper()
	db, err := Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestANewDatabaseIsPrivateMigratedAndMarkedAsMuxsys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "muxsy.db")
	db := openAt(t, path)
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("mode=%v err=%v", info.Mode(), err)
	}
	var version, id int
	if err := db.read.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if err := db.read.QueryRow("PRAGMA application_id").Scan(&id); err != nil {
		t.Fatal(err)
	}
	scripts, err := loadMigrations()
	if err != nil || version != len(scripts) || id != applicationID {
		t.Fatalf("version=%d of %d id=%x err=%v", version, len(scripts), id, err)
	}
}

func TestTheBundledSQLiteHasTheWALResetFix(t *testing.T) {
	db := openAt(t, filepath.Join(t.TempDir(), "muxsy.db"))
	if err := db.checkVersion(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestEveryPooledConnectionHasThePragmas(t *testing.T) {
	db := openAt(t, filepath.Join(t.TempDir(), "muxsy.db"))
	ctx := context.Background()
	// Hold several reader connections at once, so the pool opens more than one.
	var held []*sql.Conn
	for range 4 {
		conn, err := db.read.Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		held = append(held, conn)
	}
	t.Cleanup(func() {
		for _, conn := range held {
			_ = conn.Close()
		}
	})
	for index, conn := range held {
		for pragma, want := range map[string]int{"foreign_keys": 1, "busy_timeout": busyTimeout, "query_only": 1} {
			var got int
			if err := conn.QueryRowContext(ctx, "PRAGMA "+pragma).Scan(&got); err != nil || got != want {
				t.Errorf("reader %d: %s = %d, %v; want %d", index, pragma, got, err, want)
			}
		}
	}
	var mode string
	if err := db.write.QueryRow("PRAGMA journal_mode").Scan(&mode); err != nil || mode != "wal" {
		t.Fatalf("journal_mode=%q err=%v", mode, err)
	}
}

func TestAReadersConnectionCannotWrite(t *testing.T) {
	db := openAt(t, filepath.Join(t.TempDir(), "muxsy.db"))
	if _, err := db.read.Exec("INSERT INTO peers (host, token, target) VALUES ('h', 't', 'x')"); err == nil {
		t.Fatal("a reader wrote")
	}
}

func TestWritersFromManyGoroutinesQueueInsteadOfFailing(t *testing.T) {
	db := openAt(t, filepath.Join(t.TempDir(), "muxsy.db"))
	ctx := context.Background()
	var group sync.WaitGroup
	errs := make(chan error, 40)
	for worker := range 8 {
		group.Add(1)
		go func() {
			defer group.Done()
			for range 5 {
				err := db.inTx(ctx, func(tx *sql.Tx) error {
					_, err := tx.ExecContext(ctx, "INSERT INTO counters (name, value) VALUES ('c', 1) ON CONFLICT (name) DO UPDATE SET value = value + 1")
					return err
				})
				errs <- err
			}
			_ = worker
		}()
	}
	group.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	var value int
	if err := db.read.QueryRow("SELECT value FROM counters WHERE name = 'c'").Scan(&value); err != nil || value != 40 {
		t.Fatalf("value=%d err=%v", value, err)
	}
}

func TestADatabaseOfAnotherApplicationIsRefusedAndLeftAlone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "other.db")
	other, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := other.Exec("CREATE TABLE notes (text TEXT); PRAGMA application_id = 12345"); err != nil {
		t.Fatal(err)
	}
	_ = other.Close()
	before, _ := os.ReadFile(path)
	if _, err := Open(context.Background(), path); !errors.Is(err, ErrNotMuxsy) {
		t.Fatalf("err=%v", err)
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Fatal("the file was changed")
	}
}

func TestADatabaseFromANewerMuxsyIsRefused(t *testing.T) {
	path := filepath.Join(t.TempDir(), "muxsy.db")
	db := openAt(t, path)
	if _, err := db.write.Exec("PRAGMA user_version = 999"); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	if _, err := Open(context.Background(), path); !errors.Is(err, ErrNewer) {
		t.Fatalf("err=%v", err)
	}
}

func TestADamagedFileIsRefusedAndLeftAlone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "muxsy.db")
	if err := os.WriteFile(path, []byte("this is not a database, it is a line of text for the test"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(context.Background(), path); err == nil {
		t.Fatal("a text file opened as a database")
	}
	if data, _ := os.ReadFile(path); string(data) != "this is not a database, it is a line of text for the test" {
		t.Fatal("the file was changed")
	}
}

func TestReopeningRunsNoMigrationAgainAndKeepsTheData(t *testing.T) {
	path := filepath.Join(t.TempDir(), "muxsy.db")
	db := openAt(t, path)
	if _, err := db.write.Exec("INSERT INTO peers (host, token, target) VALUES ('h', 't', 'x')"); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	again := openAt(t, path)
	var count int
	if err := again.read.QueryRow("SELECT count(*) FROM peers").Scan(&count); err != nil || count != 1 {
		t.Fatalf("count=%d err=%v", count, err)
	}
	if _, err := os.Stat(path + ".v1.bak"); !os.IsNotExist(err) {
		t.Fatalf("a backup was made though nothing migrated: %v", err)
	}
}

func TestTypedPairingUpgradeKeepsUnrelatedState(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "muxsy.db")
	writer, err := sql.Open("sqlite", dsn(path, true))
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	scripts, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Exec(fmt.Sprintf("PRAGMA application_id = %d", applicationID)); err != nil {
		t.Fatal(err)
	}
	legacy := &DB{path: path, write: writer}
	if err := legacy.apply(ctx, scripts[:3]); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Exec(`
		INSERT INTO pairings (label, token_hash, created) VALUES ('legacy', 'hash', 1);
		INSERT INTO sessions (instance, mux_id, created) VALUES ('tmux', '$1', 'then');
		INSERT INTO worktrees (path, repo, repo_root, name, origin, state) VALUES ('/app/wt', 'app', '/app', 'wt', 'made', 'ready');
		INSERT INTO sends (id, body) VALUES ('send1', '{}');
		INSERT INTO automation_states (key, body) VALUES ('history', '{}');
	`); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	upgraded := openAt(t, path)
	countRows := func(query string, want int) {
		t.Helper()
		var count int
		if err := upgraded.read.QueryRow(query).Scan(&count); err != nil || count != want {
			t.Errorf("%s: count=%d, err=%v; want %d", query, count, err, want)
		}
	}
	countRows("SELECT count(*) FROM pairings", 0)
	countRows("SELECT count(*) FROM sessions WHERE mux_id = '$1'", 1)
	countRows("SELECT count(*) FROM worktrees WHERE path = '/app/wt'", 1)
	countRows("SELECT count(*) FROM sends WHERE id = 'send1'", 1)
	countRows("SELECT count(*) FROM automation_states WHERE key = 'history'", 1)
}

func TestTheMigrationsAreNumberedFromOneWithoutGaps(t *testing.T) {
	scripts, err := loadMigrations()
	if err != nil || len(scripts) == 0 {
		t.Fatalf("scripts=%d err=%v", len(scripts), err)
	}
}
