package database

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestSQLiteCreateOpenAndReadOnly(t *testing.T) {
	dir := t.TempDir()
	for _, ext := range []string{".db", ".sqlite", ".sqlite3"} {
		if _, err := createSQLiteFile(filepath.Join(dir, "app"+ext)); err != nil {
			t.Fatalf("create %s: %v", ext, err)
		}
	}
	if _, err := createSQLiteFile(filepath.Join(dir, "app.txt")); err == nil {
		t.Fatal("non-SQLite extension accepted")
	}
	if _, err := createSQLiteFile(filepath.Join(dir, "app.db")); err == nil {
		t.Fatal("existing file overwritten")
	}
	if _, err := openSQLite(dbConnectionRequest{SQLitePath: filepath.Join(dir, "typo.db")}); err == nil {
		t.Fatal("a missing file must not be created silently")
	}

	path := filepath.Join(dir, "with space ü.db") // spaces and non-ASCII survive the file: URI
	if _, err := createSQLiteFile(path); err != nil {
		t.Fatal(err)
	}
	rw, err := openSQLite(dbConnectionRequest{SQLitePath: path})
	if err != nil {
		t.Fatal(err)
	}
	defer rw.Close()
	mustExec(t, rw, `CREATE TABLE parent (id INTEGER PRIMARY KEY); CREATE TABLE child (id INTEGER, parent_id INTEGER REFERENCES parent(id));
		CREATE VIEW v AS SELECT * FROM parent; CREATE INDEX child_parent ON child(parent_id);
		CREATE TRIGGER tr AFTER INSERT ON parent BEGIN SELECT 1; END; INSERT INTO parent VALUES (1)`)
	if _, err := rw.Exec(`INSERT INTO child VALUES (1, 99)`); err == nil {
		t.Fatal("foreign keys are not enforced")
	}

	ro, err := openSQLite(dbConnectionRequest{SQLitePath: path, ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	defer ro.Close()
	var n int
	if err := ro.QueryRow(`SELECT COUNT(*) FROM v`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("read-only read: %d %v", n, err)
	}
	if _, err := ro.Exec(`INSERT INTO parent VALUES (2)`); err == nil {
		t.Fatal("read-only connection wrote the file")
	}

	mem, err := openSQLite(dbConnectionRequest{SQLitePath: ":memory:"})
	if err != nil {
		t.Fatal(err)
	}
	defer mem.Close()
	mustExec(t, mem, `CREATE TABLE m (x)`)
	if err := mem.QueryRow(`SELECT COUNT(*) FROM m`).Scan(&n); err != nil {
		t.Fatalf(":memory: lost its table across pooled connections: %v", err)
	}
}

// Concurrent writers wait on busy_timeout instead of failing with SQLITE_BUSY,
// and a backup taken while they write is a consistent, openable database.
func TestSQLiteConcurrencyAndConsistentBackupOfLargeFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "large.sqlite")
	if _, err := createSQLiteFile(path); err != nil {
		t.Fatal(err)
	}
	cfg := dbConnectionRequest{Driver: "sqlite", SQLitePath: path}
	db, err := openSQLite(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(4)
	mustExec(t, db, `PRAGMA journal_mode=WAL; CREATE TABLE events (id INTEGER PRIMARY KEY, payload TEXT)`)
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	const rows = 200_000
	stmt, err := tx.Prepare(`INSERT INTO events (payload) VALUES (?)`)
	if err != nil {
		t.Fatal(err)
	}
	for i := range rows {
		if _, err := stmt.Exec(fmt.Sprintf("event-%d-%040d", i, i)); err != nil {
			t.Fatal(err)
		}
	}
	_ = stmt.Close()
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for w := range 4 {
		wg.Go(func() {
			for i := range 25 {
				if _, err := db.Exec(`INSERT INTO events (payload) VALUES (?)`, fmt.Sprintf("w%d-%d", w, i)); err != nil {
					errs <- err
					return
				}
			}
		})
	}
	backup, backupErr := backupSQLite(cfg, "")
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent write failed: %v", err)
	}
	if backupErr != nil {
		t.Fatal(backupErr)
	}
	copyDB, err := openSQLite(dbConnectionRequest{SQLitePath: backup, ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	defer copyDB.Close()
	var n int
	var check string
	if err := copyDB.QueryRow(`SELECT COUNT(*) FROM events`).Scan(&n); err != nil || n < rows || n > rows+100 {
		t.Fatalf("backup rows = %d, %v", n, err)
	}
	if err := copyDB.QueryRow(`PRAGMA integrity_check`).Scan(&check); err != nil || check != "ok" {
		t.Fatalf("backup integrity = %q, %v", check, err)
	}
	if _, err := backupSQLite(cfg, backup); err == nil {
		t.Fatal("backup overwrote an existing file")
	}

	// The console caps a large table at the row limit.
	resp, err := runSQLQuery(context.Background(), dbQueryRequest{Connection: cfg, Query: "SELECT * FROM events", Limit: 500})
	if err != nil || len(resp.Rows) != 500 || !resp.Limited {
		t.Fatalf("limited select: %d rows, %v", len(resp.Rows), err)
	}
	if info, err := os.Stat(backup); err != nil || info.Size() == 0 {
		t.Fatalf("backup file: %v", err)
	}
}

func mustExec(t *testing.T, db *sql.DB, query string) {
	t.Helper()
	if _, err := db.Exec(query); err != nil {
		t.Fatal(err)
	}
}
