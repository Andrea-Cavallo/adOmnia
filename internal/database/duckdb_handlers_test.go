package database

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The DuckDB handler tests below are tag-independent: every validation branch
// runs without the duckdb build tag, and the few branches that need the driver
// (a successful create or backup) assert through the duckdbAvailable flag so
// the same test passes in both build configurations.

// TestDuckDBCreateLocalHandlerValidation walks the create-local endpoint:
// method, JSON, path validation and the name rule, none of which need the driver.
func TestDuckDBCreateLocalHandlerValidation(t *testing.T) {
	dir := t.TempDir()
	existing := filepath.Join(dir, "existing.duckdb")
	if err := os.WriteFile(existing, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	blocker := filepath.Join(dir, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name   string
		method string
		body   any
		status int
		want   string
	}{
		{"GET", http.MethodGet, nil, http.StatusMethodNotAllowed, "POST required"},
		{"bad JSON", http.MethodPost, "{", http.StatusBadRequest, "invalid json"},
		{"relative path", http.MethodPost, map[string]any{"path": "relative.duckdb"}, http.StatusBadRequest, "absolute"},
		{"memory path", http.MethodPost, map[string]any{"path": ":memory:"}, http.StatusBadRequest, "absolute file path"},
		{"wrong extension", http.MethodPost, map[string]any{"path": filepath.Join(dir, "file.txt")}, http.StatusBadRequest, ".duckdb"},
		{"existing file", http.MethodPost, map[string]any{"path": existing}, http.StatusBadRequest, "already exists"},
		{"directory blocked by a file", http.MethodPost, map[string]any{"path": filepath.Join(blocker, "sub", "x.duckdb")}, http.StatusBadRequest, "create database directory"},
		// The name rule is enforced (createLocalDuckDB refuses it); the handler
		// answers with the generic safe message, like the SQLite create-local one.
		{"invalid name", http.MethodPost, map[string]any{"name": "bad name!"}, http.StatusBadRequest, "Database operation failed"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := serveDatabase(t, c.method, "/database/duckdb/create-local", c.body)
			if w.Code != c.status || !strings.Contains(w.Body.String(), c.want) {
				t.Fatalf("HTTP %d %q, want %d containing %q", w.Code, w.Body.String(), c.status, c.want)
			}
		})
	}

	// A valid new path needs the driver: without it the create fails cleanly,
	// with it the file appears at the requested path.
	fresh := filepath.Join(dir, "fresh.duckdb")
	w := serveDatabase(t, http.MethodPost, "/database/duckdb/create-local", map[string]any{"path": fresh})
	if duckdbAvailable {
		if w.Code != http.StatusOK {
			t.Fatalf("create with driver: HTTP %d %s", w.Code, w.Body.String())
		}
		if _, err := os.Stat(fresh); err != nil {
			t.Fatalf("created file missing: %v", err)
		}
	} else if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "not included in this build") {
		t.Fatalf("create without driver: HTTP %d %s", w.Code, w.Body.String())
	}
}

// TestDuckDBCreateLocalHandlerWithoutConfigDir verifies the endpoint answers
// cleanly when the OS cannot resolve the application data directory.
func TestDuckDBCreateLocalHandlerWithoutConfigDir(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Setenv("AppData", "")
	} else {
		t.Setenv("XDG_CONFIG_HOME", "")
		t.Setenv("HOME", "")
	}
	if _, err := os.UserConfigDir(); err == nil {
		t.Skip("os.UserConfigDir still resolves on this platform")
	}
	w := serveDatabase(t, http.MethodPost, "/database/duckdb/create-local", map[string]any{"name": "ok_name"})
	if w.Code != http.StatusInternalServerError || !strings.Contains(w.Body.String(), "application data directory") {
		t.Fatalf("HTTP %d %s", w.Code, w.Body.String())
	}
}

// TestCreateLocalDuckDBValidation covers the named-database helper directly:
// the name rule, the default name, an uncreatable directory and the driver gate.
func TestCreateLocalDuckDBValidation(t *testing.T) {
	if _, err := createLocalDuckDB(t.TempDir(), "bad name!"); err == nil || !strings.Contains(err.Error(), "letters, numbers") {
		t.Fatalf("invalid name = %v", err)
	}

	blocker := filepath.Join(t.TempDir(), "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := createLocalDuckDB(filepath.Join(blocker, "sub"), "ok"); err == nil || !strings.Contains(err.Error(), "create database directory") {
		t.Fatalf("blocked directory = %v", err)
	}

	// The empty name defaults to adomnia-local; the create itself needs the driver.
	dir := t.TempDir()
	path, err := createLocalDuckDB(dir, "  ")
	if duckdbAvailable {
		if err != nil {
			t.Fatalf("create with driver: %v", err)
		}
		if filepath.Base(path) != "adomnia-local.duckdb" {
			t.Fatalf("default name path = %q", path)
		}
	} else if err == nil || !strings.Contains(err.Error(), "not included in this build") {
		t.Fatalf("create without driver = %q, %v", path, err)
	}
}

// TestDuckDBBackupHandlerValidation walks the backup endpoint: method, JSON,
// saved-connection lookup, the DuckDB-only rule and the target validation.
// recordOperation writes the audit log, so the store is open in a temp dir.
func TestDuckDBBackupHandlerValidation(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "source.duckdb")
	if err := os.WriteFile(source, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	existingTarget := filepath.Join(dir, "existing.duckdb")
	if err := os.WriteFile(existingTarget, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	openSavedConnections(t)

	cases := []struct {
		name   string
		method string
		body   any
		status int
		want   string
	}{
		{"GET", http.MethodGet, nil, http.StatusMethodNotAllowed, "POST required"},
		{"bad JSON", http.MethodPost, "{", http.StatusBadRequest, "invalid json"},
		{"unknown saved connection", http.MethodPost, map[string]any{"connectionId": "missing"}, http.StatusBadRequest, "saved connection not found"},
		{"not a DuckDB connection", http.MethodPost, map[string]any{"connection": dbConnectionRequest{Driver: "sqlite", SQLitePath: source}}, http.StatusBadRequest, "available for DuckDB"},
		{"no source file", http.MethodPost, map[string]any{"connection": dbConnectionRequest{Driver: "duckdb"}}, http.StatusBadRequest, "absolute path"},
		{"memory target", http.MethodPost, map[string]any{"connection": dbConnectionRequest{Driver: "duckdb", SQLitePath: source}, "target": ":memory:"}, http.StatusBadRequest, "absolute path"},
		{"wrong target extension", http.MethodPost, map[string]any{"connection": dbConnectionRequest{Driver: "duckdb", SQLitePath: source}, "target": filepath.Join(dir, "t.txt")}, http.StatusBadRequest, ".duckdb"},
		{"existing target", http.MethodPost, map[string]any{"connection": dbConnectionRequest{Driver: "duckdb", SQLitePath: source}, "target": existingTarget}, http.StatusBadRequest, "already exists"},
		{"missing source file", http.MethodPost, map[string]any{"connection": dbConnectionRequest{Driver: "duckdb", SQLitePath: filepath.Join(dir, "missing.duckdb")}, "target": filepath.Join(dir, "out.duckdb")}, http.StatusBadRequest, "file not found"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := serveDatabase(t, c.method, "/database/duckdb/backup", c.body)
			if w.Code != c.status || !strings.Contains(w.Body.String(), c.want) {
				t.Fatalf("HTTP %d %q, want %d containing %q", w.Code, w.Body.String(), c.status, c.want)
			}
		})
	}

	// A real copy needs the driver: without it the backup fails at the open,
	// with it the target appears next to the source.
	target := filepath.Join(dir, "copy.duckdb")
	w := serveDatabase(t, http.MethodPost, "/database/duckdb/backup", map[string]any{
		"connection": dbConnectionRequest{Driver: "duckdb", SQLitePath: source},
		"target":     target,
	})
	// The source is not a real DuckDB file, so the copy must fail cleanly
	// both with and without the driver, without leaving a partial target.
	if w.Code != http.StatusBadRequest {
		t.Fatalf("invalid source backup: HTTP %d %s", w.Code, w.Body.String())
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("partial backup target remains: %v", err)
	}
}

// TestDuckDBOpenAndFileValidation covers the file-level helpers directly:
// path sanitizing, the not-found guard, create and backup target validation,
// and the quoting used by the backup SQL.
func TestDuckDBOpenAndFileValidation(t *testing.T) {
	dir := t.TempDir()

	if _, err := SanitizeDuckDBPath("a\x00b.duckdb"); err == nil || !strings.Contains(err.Error(), "invalid character") {
		t.Fatalf("NUL path = %v", err)
	}

	// openDuckDB refuses what cannot be opened before the driver is involved.
	if _, err := openDuckDB(dbConnectionRequest{Driver: "duckdb", SQLitePath: "relative.duckdb"}); err == nil {
		t.Fatal("relative path accepted")
	}
	if _, err := openDuckDB(dbConnectionRequest{Driver: "duckdb", SQLitePath: filepath.Join(dir, "missing.duckdb")}); err == nil || !strings.Contains(err.Error(), "file not found") {
		t.Fatalf("missing file = %v", err)
	}
	if _, err := openDuckDB(dbConnectionRequest{Driver: "duckdb", SQLitePath: dir}); err == nil || !strings.Contains(err.Error(), "file not found") {
		t.Fatalf("directory accepted = %v", err)
	}
	if _, err := openDuckDB(dbConnectionRequest{Driver: "duckdb", DSN: ":memory:"}); !duckdbAvailable && !errors.Is(err, errDuckDBUnavailable) {
		t.Fatalf("memory without driver = %v", err)
	}

	// createDuckDBFile validates the target before touching the driver.
	create := []struct {
		name string
		path string
		want string
	}{
		{"relative", "relative.duckdb", "absolute file path"},
		{"memory", ":memory:", "absolute file path"},
		{"wrong extension", filepath.Join(dir, "f.txt"), ".duckdb"},
	}
	existing := filepath.Join(dir, "existing.duckdb")
	if err := os.WriteFile(existing, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	create = append(create, struct {
		name string
		path string
		want string
	}{"existing", existing, "already exists"})
	blocker := filepath.Join(dir, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	create = append(create, struct {
		name string
		path string
		want string
	}{"blocked directory", filepath.Join(blocker, "sub", "x.duckdb"), "create database directory"})
	for _, c := range create {
		t.Run("create "+c.name, func(t *testing.T) {
			if _, err := createDuckDBFile(c.path); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("createDuckDBFile(%q) = %v, want %q", c.path, err, c.want)
			}
		})
	}
	fresh := filepath.Join(dir, "sub", "fresh.duckdb")
	if _, err := createDuckDBFile(fresh); duckdbAvailable && err != nil {
		t.Fatalf("create with driver: %v", err)
	} else if !duckdbAvailable && (err == nil || !strings.Contains(err.Error(), "not included in this build")) {
		t.Fatalf("create without driver = %v", err)
	}

	// backupDuckDB validates source and target before copying.
	backup := []struct {
		name   string
		config dbConnectionRequest
		target string
		want   string
	}{
		{"no source", dbConnectionRequest{Driver: "duckdb"}, "", "absolute path"},
		{"memory target", dbConnectionRequest{Driver: "duckdb", SQLitePath: filepath.Join(dir, "s.duckdb")}, ":memory:", "absolute path"},
		{"wrong target extension", dbConnectionRequest{Driver: "duckdb", SQLitePath: filepath.Join(dir, "s.duckdb")}, filepath.Join(dir, "t.txt"), ".duckdb"},
		{"existing target", dbConnectionRequest{Driver: "duckdb", SQLitePath: filepath.Join(dir, "s.duckdb")}, existing, "already exists"},
		{"missing source", dbConnectionRequest{Driver: "duckdb", SQLitePath: filepath.Join(dir, "missing.duckdb")}, filepath.Join(dir, "out.duckdb"), "file not found"},
	}
	for _, c := range backup {
		t.Run("backup "+c.name, func(t *testing.T) {
			if _, err := backupDuckDB(c.config, c.target); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("backupDuckDB(%q) = %v, want %q", c.target, err, c.want)
			}
		})
	}

	// copyDuckDB opens the source first: a read-only source goes through an
	// in-memory instance, a writable one through the file itself. Both fail
	// cleanly when the file or the driver is missing.
	missing := filepath.Join(dir, "missing.duckdb")
	if err := copyDuckDB(dbConnectionRequest{Driver: "duckdb", SQLitePath: missing, ReadOnly: true}, missing, filepath.Join(dir, "ro.duckdb")); err == nil {
		t.Fatal("read-only copy of a missing file must fail")
	}
	if err := copyDuckDB(dbConnectionRequest{Driver: "duckdb", SQLitePath: missing}, missing, filepath.Join(dir, "rw.duckdb")); err == nil {
		t.Fatal("copy of a missing file must fail")
	}

	// The backup SQL quotes paths as string literals.
	if got := quoteDuckDBString("it's"); got != "'it''s'" {
		t.Fatalf("quoteDuckDBString = %q", got)
	}
	if got := quoteDuckDBString("plain"); got != "'plain'" {
		t.Fatalf("quoteDuckDBString = %q", got)
	}

	// execDuckDB wraps the server error with the backup context.
	db, _, err := openDatabase(dbConnectionRequest{Driver: "sqlite", SQLitePath: ":memory:"})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := execDuckDB(db, "CREATE TABLE t (id INTEGER)"); err != nil {
		t.Fatalf("execDuckDB valid statement: %v", err)
	}
	if err := execDuckDB(db, "NOT VALID SQL"); err == nil || !strings.Contains(err.Error(), "backup DuckDB database") {
		t.Fatalf("execDuckDB error wrapping = %v", err)
	}
}
