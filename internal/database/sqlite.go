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
	"strings"
	"time"
)

// sqliteBusyTimeoutMS: how long a statement waits for another connection's lock
// (another adOmnia query, the app that owns the file) before SQLITE_BUSY.
const sqliteBusyTimeoutMS = 5000

var sqliteExtensions = []string{".db", ".sqlite", ".sqlite3"}

// sqliteDSN opens path as a URI so read-only mode and pragmas apply to every
// pooled connection. The journal mode is left as the file has it: switching a
// user's database to WAL behind their back would change the file for other apps.
func sqliteDSN(path string, readOnly bool) string {
	q := url.Values{}
	q.Add("_pragma", fmt.Sprintf("busy_timeout(%d)", sqliteBusyTimeoutMS))
	q.Add("_pragma", "foreign_keys(1)")
	if readOnly {
		q.Set("mode", "ro")
		q.Add("_pragma", "query_only(1)")
	}
	if path == ":memory:" {
		return path + "?" + q.Encode()
	}
	slashed := filepath.ToSlash(path)
	if !strings.HasPrefix(slashed, "/") {
		slashed = "/" + slashed // C:/x.db → file:///C:/x.db
	}
	return (&url.URL{Scheme: "file", Path: slashed, RawQuery: q.Encode()}).String()
}

func openSQLite(c dbConnectionRequest) (*sql.DB, error) {
	path := strings.TrimSpace(c.SQLitePath)
	if path == "" {
		path = strings.TrimSpace(c.DSN)
	}
	safePath, err := SanitizeSQLitePath(path)
	if err != nil {
		return nil, err
	}
	if safePath != ":memory:" {
		// Without this check SQLite would silently create an empty file for a typo.
		if info, statErr := os.Stat(safePath); statErr != nil || info.IsDir() {
			return nil, errors.New("SQLite file not found: create it first or check the path")
		}
	}
	db, err := sql.Open("sqlite", sqliteDSN(safePath, c.ReadOnly))
	if err != nil {
		return nil, err
	}
	if safePath == ":memory:" {
		db.SetMaxOpenConns(1) // every connection would get its own empty in-memory database
	}
	return db, nil
}

func sqliteExtension(path string) (string, error) {
	ext := strings.ToLower(filepath.Ext(path))
	for _, allowed := range sqliteExtensions {
		if ext == allowed {
			return ext, nil
		}
	}
	return "", fmt.Errorf("SQLite files must end in %s", strings.Join(sqliteExtensions, ", "))
}

// createSQLiteFile creates an empty database at an absolute path that does not exist yet.
func createSQLiteFile(raw string) (string, error) {
	path, err := SanitizeSQLitePath(raw)
	if err != nil || path == ":memory:" {
		return "", errors.New("choose an absolute file path for the new database")
	}
	if _, err := sqliteExtension(path); err != nil {
		return "", err
	}
	if _, err := os.Stat(path); err == nil {
		return "", errors.New("a file already exists at this path: open it instead")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", fmt.Errorf("create database directory: %w", err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", fmt.Errorf("create SQLite database: %w", err)
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	db, err := sql.Open("sqlite", sqliteDSN(path, false))
	if err != nil {
		return "", err
	}
	defer db.Close()
	if err := db.Ping(); err != nil {
		return "", fmt.Errorf("open SQLite database: %w", err)
	}
	return path, nil
}

// backupSQLite writes a consistent copy with VACUUM INTO: SQLite reads one
// snapshot under its own locks, so the copy is safe while other connections
// (or WAL readers/writers) keep working. The target must not exist.
func backupSQLite(c dbConnectionRequest, target string) (string, error) {
	source := strings.TrimSpace(c.SQLitePath)
	if source == "" {
		source = strings.TrimSpace(c.DSN)
	}
	if target == "" {
		ext, err := sqliteExtension(source)
		if err != nil {
			ext = ".db"
		}
		base := strings.TrimSuffix(source, filepath.Ext(source))
		target = base + "-backup-" + time.Now().Format("20060102-150405") + ext
	}
	safeTarget, err := SanitizeSQLitePath(target)
	if err != nil || safeTarget == ":memory:" {
		return "", errors.New("choose an absolute path for the backup")
	}
	if _, err := sqliteExtension(safeTarget); err != nil {
		return "", err
	}
	if _, err := os.Stat(safeTarget); err == nil {
		return "", errors.New("the backup file already exists")
	}
	// mode=ro: a backup never writes the source; query_only stays off because
	// SQLite counts VACUUM INTO as a write even though only the target changes.
	safeSource, err := SanitizeSQLitePath(source)
	if err != nil {
		return "", err
	}
	db, err := sql.Open("sqlite", strings.Replace(sqliteDSN(safeSource, false), "?", "?mode=ro&", 1))
	if err != nil {
		return "", err
	}
	defer db.Close()
	if _, err := db.Exec("VACUUM INTO ?", safeTarget); err != nil {
		return "", fmt.Errorf("backup SQLite database: %w", err)
	}
	_ = os.Chmod(safeTarget, 0o600) // best effort: Windows ignores the mode
	return safeTarget, nil
}

func databaseSQLiteBackupHandler(w http.ResponseWriter, r *http.Request) {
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
	if err != nil || !strings.HasPrefix(strings.ToLower(cfg.Driver), "sqlite") {
		http.Error(w, "backup is available for SQLite connections", http.StatusBadRequest)
		return
	}
	start := time.Now()
	path, err := backupSQLite(cfg, strings.TrimSpace(req.Target))
	recordOperation("backup", dbQueryRequest{Connection: cfg, Query: "VACUUM INTO backup"}, dbQueryResponse{}, err, time.Since(start))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest) // our own messages; driver errors carry only local paths
		return
	}
	dbWriteJSON(w, map[string]any{"ok": true, "path": path})
}
