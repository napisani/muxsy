package sqlite

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/napisani/muxsy/internal/store"
)

func TestAMigrationOfADatabaseWithDataBacksItUpFirstAndAFailingOneChangesNothing(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "muxsy.db")
	db := openAt(t, path)
	if err := db.Peers().Put(ctx, "work", store.Peer{Token: "t", Target: "x"}); err != nil {
		t.Fatal(err)
	}
	scripts, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	next := migration{version: len(scripts) + 1, name: "9999_broken.sql", script: "CREATE TABLE extra (a TEXT); INSERT INTO no_such_table VALUES (1);"}
	if err := db.apply(ctx, append(scripts, next)); err == nil {
		t.Fatal("a failing migration was accepted")
	}
	var version int
	if err := db.write.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil || version != len(scripts) {
		t.Fatalf("version=%d err=%v", version, err)
	}
	var tables int
	if err := db.write.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master WHERE name = 'extra'").Scan(&tables); err != nil || tables != 0 {
		t.Fatalf("a failed migration left its first statement behind: %d tables, err=%v", tables, err)
	}
	backup := path + ".v" + strconv.Itoa(len(scripts)) + ".bak"
	if _, err := os.Stat(backup); err != nil {
		t.Fatalf("no backup before migrating a database with data: %v", err)
	}
	copied := openAt(t, backup)
	if peer, ok, err := copied.Peers().Get(ctx, "work"); err != nil || !ok || peer.Token != "t" {
		t.Fatalf("the backup lacks the data: %+v ok=%v err=%v", peer, ok, err)
	}

	good := migration{version: len(scripts) + 1, name: "9999_good.sql", script: "CREATE TABLE extra (a TEXT) STRICT;"}
	if err := db.apply(ctx, append(scripts, good)); err != nil {
		t.Fatal(err)
	}
	if err := db.write.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil || version != len(scripts)+1 {
		t.Fatalf("version=%d err=%v", version, err)
	}
}
