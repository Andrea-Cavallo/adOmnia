package database

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// backupFailWriter fails every write: it stands in for a full disk mid-backup.
type backupFailWriter struct{}

func (backupFailWriter) Write([]byte) (int, error) { return 0, errors.New("disk full") }

// TestRunBackupValidationRefusals walks the runBackup gate: destination folder,
// saved-connection lookup, tunnel setup, engine/kind compatibility and the
// cleanup left behind when the native tool for an engine does not exist.
func TestRunBackupValidationRefusals(t *testing.T) {
	ctx := context.Background()
	sqliteCfg := editFixture(t)
	dir := t.TempDir()

	// A relative destination is refused before anything is written.
	if _, err := runBackup(ctx, dbQueryRequest{Connection: sqliteCfg}, "x", backupOptions{Folder: "relative"}); err == nil || !strings.Contains(err.Error(), "absolute destination folder") {
		t.Fatalf("relative folder = %v", err)
	}

	// An uncreatable destination surfaces the filesystem error.
	blocker := filepath.Join(t.TempDir(), "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := runBackup(ctx, dbQueryRequest{Connection: sqliteCfg}, "x", backupOptions{Folder: filepath.Join(blocker, "sub")}); err == nil {
		t.Fatal("a folder under a file must fail")
	}

	// A saved connection that does not exist fails the credential lookup.
	openSavedConnections(t)
	if _, err := runBackup(ctx, dbQueryRequest{ConnectionID: "missing"}, "x", backupOptions{Folder: dir}); err == nil || !strings.Contains(err.Error(), "saved connection not found") {
		t.Fatalf("missing saved connection = %v", err)
	}

	// A tunnel that cannot be set up fails before any backup work.
	tunnelCfg := dbConnectionRequest{Driver: "mongodb", DSN: "mongodb://example", SSH: sshTunnelConfig{Enabled: true, Host: "127.0.0.1", Port: 1}}
	if _, err := runBackup(ctx, dbQueryRequest{Connection: tunnelCfg}, "x", backupOptions{Folder: dir}); err == nil {
		t.Fatal("SSH tunnel with a DSN must be refused")
	}

	// Server-side engines run their native backups on the server, not here.
	for _, driver := range []string{"sqlserver", "oracle"} {
		cfg := dbConnectionRequest{Driver: driver, Host: "127.0.0.1"}
		if _, err := runBackup(ctx, dbQueryRequest{Connection: cfg}, "x", backupOptions{Folder: dir, Kind: "native"}); err == nil || !strings.Contains(err.Error(), "native backups run on the server") {
			t.Fatalf("%s native = %v", driver, err)
		}
	}

	// Logical backups are SQL scripts: only for engines with a SQL catalog.
	redisCfg := dbConnectionRequest{Driver: "redis", Host: "127.0.0.1"}
	if _, err := runBackup(ctx, dbQueryRequest{Connection: redisCfg}, "x", backupOptions{Folder: dir, Kind: "logical"}); err == nil || !strings.Contains(err.Error(), "logical backups are SQL scripts") {
		t.Fatalf("redis logical = %v", err)
	}

	// An engine with no native tool fails the write and leaves no file behind.
	redisDir := t.TempDir()
	if _, err := runBackup(ctx, dbQueryRequest{Connection: redisCfg}, "x", backupOptions{Folder: redisDir, Kind: "native"}); err == nil || !strings.Contains(err.Error(), "native backup is not available for redis") {
		t.Fatalf("redis native = %v", err)
	}
	if entries, err := os.ReadDir(redisDir); err != nil || len(entries) != 0 {
		t.Fatalf("failed backup left files behind: %v, %v", entries, err)
	}
}

// TestRunBackupEmptyNameUsesEnginePrefix verifies the naming defaults: an empty
// connection name falls back to the engine as file prefix and an empty kind
// defaults to a native backup, here end to end on a real SQLite file.
func TestRunBackupEmptyNameUsesEnginePrefix(t *testing.T) {
	cfg := editFixture(t)
	dir := t.TempDir()
	res, err := runBackup(context.Background(), dbQueryRequest{Connection: cfg}, "", backupOptions{Folder: dir})
	if err != nil {
		t.Fatalf("backup: %v", err)
	}
	if res.Manifest.Kind != "native" || !strings.HasPrefix(filepath.Base(res.Path), "sqlite-") {
		t.Fatalf("result = %+v path = %q", res.Manifest, res.Path)
	}
	if !strings.Contains(res.Verified, "integrity_check") {
		t.Fatalf("verified = %q", res.Verified)
	}
}

// TestVerifyBackupRejectsDamagedStream verifies that a file whose manifest
// claims gzip compression but whose bytes are not a gzip stream is caught,
// even when size and checksum match.
func TestVerifyBackupRejectsDamagedStream(t *testing.T) {
	path := filepath.Join(t.TempDir(), "plain.archive")
	if err := os.WriteFile(path, []byte("not a gzip stream"), 0o600); err != nil {
		t.Fatal(err)
	}
	size, sum, err := fileDigest(path)
	if err != nil {
		t.Fatal(err)
	}
	man := backupManifest{Engine: "mongodb", Kind: "native", Compressed: true, Size: size, SHA256: sum}
	if _, err := verifyBackup(context.Background(), path, man); err == nil || !strings.Contains(err.Error(), "compressed stream is damaged") {
		t.Fatalf("damaged stream = %v", err)
	}
}

// TestVerifyBackupPgRestoreFailure verifies the engine's own check on a
// PostgreSQL dump: when pg_restore --list rejects the file, verification fails
// with the tool's output instead of passing silently.
func TestVerifyBackupPgRestoreFailure(t *testing.T) {
	dir := t.TempDir()
	binDir := t.TempDir()
	writeFakeTool(t, binDir, "pg_restore",
		"#!/bin/sh\nprintf 'corrupt dump\\n'\nexit 1\n",
		"@echo corrupt dump\r\n@exit /b 1\r\n")
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	path := filepath.Join(dir, "backup.dump")
	if err := os.WriteFile(path, []byte("FAKE-PG-DUMP\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	size, sum, err := fileDigest(path)
	if err != nil {
		t.Fatal(err)
	}
	man := backupManifest{Engine: "postgres", Kind: "native", Size: size, SHA256: sum}
	if _, err := verifyBackup(context.Background(), path, man); err == nil || !strings.Contains(err.Error(), "pg_restore --list") || !strings.Contains(err.Error(), "corrupt dump") {
		t.Fatalf("pg_restore failure = %v", err)
	}
}

// TestBackupSizeAndSpaceHelpers covers the best-effort size estimate and the
// free-space guard: unknown engines and unreachable servers estimate zero, and
// a folder the OS cannot stat is not blocked.
func TestBackupSizeAndSpaceHelpers(t *testing.T) {
	ctx := context.Background()

	// A request that cannot even open a connection estimates zero.
	badReq := dbQueryRequest{Connection: dbConnectionRequest{Driver: "informix"}}
	if n := estimateSize(ctx, badReq, badReq.Connection, "postgres"); n != 0 {
		t.Fatalf("estimateSize with broken request = %d", n)
	}

	// A reachable DSN that refuses the connection still estimates zero: the
	// query is best effort and its failure is swallowed by design.
	pgCfg := dbConnectionRequest{Driver: "postgres", Host: "127.0.0.1", Port: 1, Database: "db", User: "u", Password: "p"}
	pgReq := dbQueryRequest{Connection: pgCfg}
	if n := estimateSize(ctx, pgReq, pgCfg, "postgres"); n != 0 {
		t.Fatalf("estimateSize with refused server = %d", n)
	}

	// A SQLite file that does not exist falls through to the unknown-engine zero.
	missingCfg := dbConnectionRequest{Driver: "sqlite", SQLitePath: filepath.Join(t.TempDir(), "missing.db")}
	if n := estimateSize(ctx, dbQueryRequest{Connection: missingCfg}, missingCfg, "sqlite"); n != 0 {
		t.Fatalf("estimateSize with missing file = %d", n)
	}

	// A folder the OS cannot stat must not block the backup: the write itself
	// will fail cleanly if the space is really missing.
	folder := filepath.Join(t.TempDir(), "missing")
	if err := checkFreeSpace(ctx, folder, pgReq, pgCfg, "postgres"); err != nil {
		t.Fatalf("checkFreeSpace on unknown folder = %v", err)
	}
}

// TestLogicalDumpWriterAndConnectErrors verifies the logical dump error
// contract: an unopenable connection fails before writing, and a writer that
// fails (full disk) aborts the dump with the write error.
func TestLogicalDumpWriterAndConnectErrors(t *testing.T) {
	ctx := context.Background()

	if _, err := logicalDump(ctx, dbQueryRequest{Connection: dbConnectionRequest{Driver: "informix"}}, io.Discard); err == nil {
		t.Fatal("logicalDump with an unknown driver must fail")
	}

	cfg := editFixture(t)
	if _, err := logicalDump(ctx, dbQueryRequest{Connection: cfg}, backupFailWriter{}); err == nil || !strings.Contains(err.Error(), "disk full") {
		t.Fatalf("logicalDump with failing writer = %v", err)
	}
}

// TestDumpRowsMissingTable verifies that dumping a table that is not in the
// catalog fails with the catalog error instead of writing an empty script.
func TestDumpRowsMissingTable(t *testing.T) {
	db, _, err := openDatabase(dbConnectionRequest{Driver: "sqlite", SQLitePath: ":memory:"})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	info := tableInfo{Table: "missing", Columns: []tableColumn{{Name: "id", Type: "INTEGER"}}}
	if err := dumpRows(context.Background(), db, "sqlite", info, io.Discard); err == nil {
		t.Fatal("dumpRows on a missing table must fail")
	}
}

// TestMongoConfigFileUnwritableTempDir verifies the credential config file
// fails cleanly when the OS temp directory is unusable, and that the failure
// propagates through mongoToolArgs into the native MongoDB backup write.
func TestMongoConfigFileUnwritableTempDir(t *testing.T) {
	// All temp dirs are created before the override: afterwards os.TempDir
	// points at a directory that does not exist.
	dir := t.TempDir()
	bad := filepath.Join(dir, "no-such-dir")
	t.Setenv("TMPDIR", bad)
	t.Setenv("TMP", bad)
	t.Setenv("TEMP", bad)

	// Some platforms cache or ignore the override: nothing to test there.
	if f, err := os.CreateTemp("", "adomnia-probe-*"); err == nil {
		_ = f.Close()
		_ = os.Remove(f.Name())
		t.Skip("os.CreateTemp still works with the overridden temp dir on this platform")
	}

	cfg := dbConnectionRequest{Driver: "mongodb", Host: "db.example.com", Port: 27017, Database: "shop", User: "alice", Password: "pw123"}
	if _, err := mongoConfigFile(cfg); err == nil {
		t.Fatal("mongoConfigFile with an unusable temp dir must fail")
	}
	if _, _, err := mongoToolArgs(cfg, "--archive"); err == nil {
		t.Fatal("mongoToolArgs with an unusable temp dir must fail")
	}
	man := &backupManifest{Engine: "mongodb", Kind: "native"}
	if err := writeBackupFile(context.Background(), cfg, dbQueryRequest{}, "mongodb", filepath.Join(dir, "out.archive"), man); err == nil {
		t.Fatal("mongodb native write with an unusable temp dir must fail")
	}
}

// TestWriteCompressedAndNativeWriteErrors covers the atomic write failing
// before the first byte (uncreatable destination) and the SQLite native write
// failing when the source database does not exist.
func TestWriteCompressedAndNativeWriteErrors(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()

	// The destination directory does not exist: the atomic create fails and no
	// partial file is left behind.
	path := filepath.Join(dir, "missing-dir", "out.gz")
	err := writeCompressed(path, false, func(io.Writer) error { return nil })
	if err == nil {
		t.Fatal("writeCompressed into a missing directory must fail")
	}
	if _, statErr := os.Stat(path + ".partial"); statErr == nil {
		t.Fatal("a failed atomic write must not leave the partial file")
	}

	// A native SQLite backup of a missing source fails at the engine step.
	missingCfg := dbConnectionRequest{Driver: "sqlite", SQLitePath: filepath.Join(dir, "missing.db")}
	man := &backupManifest{Engine: "sqlite", Kind: "native"}
	if err := writeBackupFile(ctx, missingCfg, dbQueryRequest{}, "sqlite", filepath.Join(dir, "out.db"), man); err == nil {
		t.Fatal("native SQLite backup of a missing source must fail")
	}
}
