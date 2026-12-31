package database

import (
	"database/sql"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// DuckDB is an embedded analytical database: the file is the database, like
// SQLite but columnar and OLAP-focused. The DSN is the file path; :memory:
// opens an ephemeral in-memory database. Read-only mode appends access_mode=read_only.

// errDuckDBUnavailable is what a build without -tags duckdb answers instead of "unknown driver".
var errDuckDBUnavailable = errors.New("DuckDB is not included in this build of adOmnia")

func openDuckDBDriver(dsn string) (*sql.DB, error) {
	if !duckdbAvailable {
		return nil, errDuckDBUnavailable
	}
	return sql.Open("duckdb", dsn)
}

var duckdbExtensions = []string{".db", ".duckdb", ".ddb"}

// duckdbDSN builds the connection string. The path goes through SanitizeDuckDBPath
// first; read-only connections append access_mode=read_only so the engine itself
// refuses writes, matching what SQLite does with mode=ro + query_only.
func duckdbDSN(path string, readOnly bool) string {
	if path == ":memory:" {
		if readOnly {
			return ":memory:?access_mode=read_only"
		}
		return ":memory:"
	}
	slashed := filepath.ToSlash(path)
	if !strings.HasPrefix(slashed, "/") {
		slashed = "/" + slashed // C:/x.duckdb → /C:/x.duckdb
	}
	u := &url.URL{Scheme: "file", Path: slashed}
	if readOnly {
		q := u.Query()
		q.Set("access_mode", "read_only")
		u.RawQuery = q.Encode()
	}
	return u.String()
}

// SanitizeDuckDBPath validates local DuckDB targets before opening a database.
// Same rules as SQLite: absolute path, no URI DSNs, no NUL bytes.
func SanitizeDuckDBPath(raw string) (string, error) {
	path := strings.TrimSpace(raw)
	if path == "" {
		return "", fmt.Errorf("DuckDB path is required")
	}
	if path == ":memory:" {
		return path, nil
	}
	if strings.ContainsRune(path, 0) {
		return "", fmt.Errorf("DuckDB path contains an invalid character")
	}
	lower := strings.ToLower(path)
	if strings.HasPrefix(lower, "file:") {
		return "", fmt.Errorf("DuckDB URI DSNs are not allowed; select or enter an absolute .duckdb file path")
	}
	cleaned := filepath.Clean(path)
	if !filepath.IsAbs(cleaned) {
		return "", fmt.Errorf("DuckDB path must be absolute")
	}
	return cleaned, nil
}

func duckdbExtension(path string) (string, error) {
	ext := strings.ToLower(filepath.Ext(path))
	if slices.Contains(duckdbExtensions, ext) {
		return ext, nil
	}
	return "", fmt.Errorf("DuckDB files must end in %s", strings.Join(duckdbExtensions, ", "))
}

func openDuckDB(c dbConnectionRequest) (*sql.DB, error) {
	path := strings.TrimSpace(c.SQLitePath) // reuse the sqlitePath field for the file path
	if path == "" {
		path = strings.TrimSpace(c.DSN)
	}
	safePath, err := SanitizeDuckDBPath(path)
	if err != nil {
		return nil, err
	}
	if safePath != ":memory:" {
		// Without this check DuckDB would silently create an empty file for a typo.
		if info, statErr := os.Stat(safePath); statErr != nil || info.IsDir() {
			return nil, errors.New("DuckDB file not found: create it first or check the path")
		}
	}
	db, err := openDuckDBDriver(duckdbDSN(safePath, c.ReadOnly))
	if err != nil {
		return nil, err
	}
	if safePath == ":memory:" {
		db.SetMaxOpenConns(1) // every connection would get its own empty in-memory database
	}
	return db, nil
}

// createDuckDBFile creates an empty database at an absolute path that does not exist yet.
func createDuckDBFile(raw string) (string, error) {
	path, err := SanitizeDuckDBPath(raw)
	if err != nil || path == ":memory:" {
		return "", errors.New("choose an absolute file path for the new database")
	}
	if _, err := duckdbExtension(path); err != nil {
		return "", err
	}
	if _, err := os.Stat(path); err == nil {
		return "", errors.New("a file already exists at this path: open it instead")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", fmt.Errorf("create database directory: %w", err)
	}
	db, err := openDuckDBDriver(duckdbDSN(path, false))
	if err != nil {
		return "", err
	}
	defer db.Close()
	if err := db.Ping(); err != nil {
		return "", fmt.Errorf("open DuckDB database: %w", err)
	}
	_ = os.Chmod(path, 0o600) // best effort: Windows ignores the mode
	return path, nil
}

// backupDuckDB writes a consistent copy. DuckDB supports COPY DATABASE … TO 'file'
// for a physical backup; the target must not exist.
func backupDuckDB(c dbConnectionRequest, target string) (string, error) {
	source := strings.TrimSpace(c.SQLitePath)
	if source == "" {
		source = strings.TrimSpace(c.DSN)
	}
	if target == "" {
		ext, err := duckdbExtension(source)
		if err != nil {
			ext = ".duckdb"
		}
		base := strings.TrimSuffix(source, filepath.Ext(source))
		target = base + "-backup-" + time.Now().Format("20060102-150405") + ext
	}
	safeTarget, err := SanitizeDuckDBPath(target)
	if err != nil || safeTarget == ":memory:" {
		return "", errors.New("choose an absolute path for the backup")
	}
	if _, err := duckdbExtension(safeTarget); err != nil {
		return "", err
	}
	if _, err := os.Stat(safeTarget); err == nil {
		return "", errors.New("the backup file already exists")
	}
	safeSource, err := SanitizeDuckDBPath(source)
	if err != nil {
		return "", err
	}
	db, err := openDuckDBDriver(duckdbDSN(safeSource, true))
	if err != nil {
		return "", err
	}
	defer db.Close()
	// EXPORT DATABASE writes schema + data to a directory; COPY DATABASE copies the file.
	if _, err := db.Exec("COPY FROM DATABASE " + quoteDuckDBString(safeSource) + " TO " + quoteDuckDBString(safeTarget)); err != nil {
		return "", fmt.Errorf("backup DuckDB database: %w", err)
	}
	_ = os.Chmod(safeTarget, 0o600)
	return safeTarget, nil
}

func quoteDuckDBString(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

func isDuckDBDriver(driver string) bool {
	d := strings.ToLower(strings.TrimSpace(driver))
	return d == "duckdb"
}

// databaseCreateLocalDuckDBHandler creates a new empty DuckDB file.
func databaseCreateLocalDuckDBHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST required", http.StatusMethodNotAllowed)
		return
	}
	var req createLocalSQLiteRequest // same shape: name + optional absolute path
	if err := json.UnmarshalRead(r.Body, &req); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(req.Path) != "" {
		path, err := createDuckDBFile(req.Path)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		dbWriteJSON(w, map[string]any{"ok": true, "path": path})
		return
	}
	configDir, err := os.UserConfigDir()
	if err != nil {
		http.Error(w, "could not resolve the local application data directory", http.StatusInternalServerError)
		return
	}
	path, err := createLocalDuckDB(filepath.Join(configDir, "adomnia", "databases"), req.Name)
	if err != nil {
		http.Error(w, safeDatabaseError(err), http.StatusBadRequest)
		return
	}
	dbWriteJSON(w, map[string]any{"ok": true, "path": path})
}

func createLocalDuckDB(baseDir, rawName string) (string, error) {
	name := strings.TrimSpace(rawName)
	if name == "" {
		name = "adomnia-local"
	}
	if !localDatabaseNameRe.MatchString(name) {
		return "", fmt.Errorf("database name may contain only letters, numbers, hyphens and underscores")
	}
	if err := os.MkdirAll(baseDir, 0o700); err != nil {
		return "", fmt.Errorf("create database directory: %w", err)
	}
	path := filepath.Join(baseDir, name+".duckdb")
	db, err := openDuckDBDriver(duckdbDSN(path, false))
	if err != nil {
		return "", fmt.Errorf("create DuckDB database: %w", err)
	}
	defer db.Close()
	if err := db.Ping(); err != nil {
		return "", fmt.Errorf("open DuckDB database: %w", err)
	}
	_ = os.Chmod(path, 0o600)
	return filepath.Clean(path), nil
}

// databaseDuckDBBackupHandler writes a consistent copy of a DuckDB database.
func databaseDuckDBBackupHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST required", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		ConnectionID string              `json:"connectionId"`
		Connection   dbConnectionRequest `json:"connection"`
		Target       string              `json:"target"`
	}
	if json.UnmarshalRead(http.MaxBytesReader(w, r.Body, 1<<20), &req) != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}
	cfg := req.Connection
	if req.ConnectionID != "" {
		saved, err := savedConfig(req.ConnectionID)
		if err != nil {
			http.Error(w, "saved connection not found", http.StatusBadRequest)
			return
		}
		cfg = saved
	}
	cfg, err := resolveCredentials(cfg)
	if err != nil || !isDuckDBDriver(cfg.Driver) {
		http.Error(w, "backup is available for DuckDB connections", http.StatusBadRequest)
		return
	}
	start := time.Now()
	path, err := backupDuckDB(cfg, strings.TrimSpace(req.Target))
	recordOperation("backup", dbQueryRequest{Connection: cfg, Query: "COPY FROM DATABASE backup"}, dbQueryResponse{}, err, time.Since(start))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	dbWriteJSON(w, map[string]any{"ok": true, "path": path})
}
