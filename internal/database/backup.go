package database

import (
	"bufio"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/procutil"
)

// Backup and restore (Database Studio §7). Two kinds:
//   - native: the engine's own format (SQLite VACUUM INTO, pg_dump -Fc, mysqldump,
//     mongodump --archive): complete, restored with the matching native tool;
//   - logical: a portable SQL script written here (CREATE TABLE + INSERTs),
//     restored by the script runner of §5.
// Every backup gets a manifest (<file>.manifest.json: engine, kind, server
// version, size, SHA-256) used to verify it and to check a restore target.

type backupOptions struct {
	Folder    string `json:"folder"`
	Kind      string `json:"kind"` // native | logical
	Compress  bool   `json:"compress"`
	Retention int    `json:"retention"` // keep the newest N backups of the connection; 0 = keep all
}

type backupManifest struct {
	Format        string    `json:"format"` // adomnia-db-backup
	File          string    `json:"file"`
	Engine        string    `json:"engine"`
	Kind          string    `json:"kind"`
	Compressed    bool      `json:"compressed"`
	Connection    string    `json:"connection"`
	ConnectionID  string    `json:"connectionId,omitempty"`
	Database      string    `json:"database"`
	ServerVersion string    `json:"serverVersion"`
	Created       time.Time `json:"created"`
	Size          int64     `json:"size"`
	SHA256        string    `json:"sha256"`
	Tables        int       `json:"tables,omitempty"`
}

type backupResult struct {
	Manifest backupManifest `json:"manifest"`
	Path     string         `json:"path"`
	Verified string         `json:"verified"`
	Removed  []string       `json:"removed"`
}

// cliConfig resolves credentials and opens the SSH tunnel a native tool connects through.
func cliConfig(ctx context.Context, req dbQueryRequest) (dbConnectionRequest, func(), error) {
	cfg := req.Connection
	if req.ConnectionID != "" {
		saved, err := savedConfig(req.ConnectionID)
		if err != nil {
			return cfg, nil, errors.New("saved connection not found")
		}
		cfg = saved
	}
	cfg, err := resolveCredentials(cfg)
	if err != nil {
		return cfg, nil, errors.New(safeDatabaseError(err))
	}
	cfg, tunnel, err := openTunnel(ctx, cfg)
	if err != nil {
		return cfg, nil, errors.New(safeDatabaseError(err))
	}
	return cfg, tunnel.close, nil
}

func engineName(driver string) string {
	d := strings.ToLower(driver)
	switch {
	case strings.HasPrefix(d, "sqlite"):
		return "sqlite"
	case isMongoDriver(d):
		return "mongodb"
	case d == "postgresql":
		return "postgres"
	}
	return d
}

func backupExtension(engine, kind string, compress bool) string {
	ext := ".sql"
	if kind == "native" {
		ext = map[string]string{"sqlite": ".db", "postgres": ".dump", "mysql": ".sql", "mongodb": ".archive"}[engine]
	}
	if compress && (kind != "native" || engine != "postgres") { // pg_dump -Fc is already compressed
		ext += ".gz"
	}
	return ext
}

var unsafeNameRe = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// runBackup writes one backup into opt.Folder and applies the retention.
func runBackup(ctx context.Context, req dbQueryRequest, name string, opt backupOptions) (backupResult, error) {
	var res backupResult
	folder := strings.TrimSpace(opt.Folder)
	if folder == "" || !filepath.IsAbs(folder) {
		return res, errors.New("choose an absolute destination folder")
	}
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return res, err
	}
	cfg, closeTunnel, err := cliConfig(ctx, req)
	if err != nil {
		return res, err
	}
	defer closeTunnel()
	engine := engineName(cfg.Driver)
	if opt.Kind == "" {
		opt.Kind = "native"
	}
	if opt.Kind == "native" && (engine == "sqlserver" || engine == "oracle") {
		return res, errors.New(engine + " native backups run on the server (BACKUP DATABASE / RMAN, Data Pump): use a logical backup here")
	}
	if opt.Kind == "logical" && !editableDrivers[engine] {
		return res, errors.New("logical backups are SQL scripts: use a native backup for " + engine)
	}
	prefix := unsafeNameRe.ReplaceAllString(strings.TrimSpace(name), "_")
	if prefix == "" {
		prefix = engine
	}
	path := filepath.Join(folder, prefix+"-"+time.Now().Format("20060102-150405")+backupExtension(engine, opt.Kind, opt.Compress))
	if _, err := os.Stat(path); err == nil {
		return res, errors.New("a backup with this name already exists: wait a second and retry")
	}
	if err := checkFreeSpace(ctx, folder, req, cfg, engine); err != nil {
		return res, err
	}
	man := backupManifest{Format: "adomnia-db-backup", File: filepath.Base(path), Engine: engine, Kind: opt.Kind, Compressed: strings.HasSuffix(path, ".gz"),
		Connection: name, ConnectionID: req.ConnectionID, Database: cfg.Database, Created: time.Now().UTC()}
	if engine == "sqlite" {
		man.Database = filepath.Base(cfg.SQLitePath)
	}
	man.ServerVersion = serverVersion(ctx, req, engine)
	if err := writeBackupFile(ctx, cfg, req, engine, path, &man); err != nil {
		_ = os.Remove(path)
		_ = os.Remove(path + ".partial")
		return res, err
	}
	if man.Size, man.SHA256, err = fileDigest(path); err != nil {
		return res, err
	}
	_ = os.Chmod(path, 0o600) // best effort: Windows ignores the mode
	if err := writeManifest(path, man); err != nil {
		return res, err
	}
	res = backupResult{Manifest: man, Path: path, Removed: []string{}}
	if res.Verified, err = verifyBackup(ctx, path, man); err != nil {
		return res, fmt.Errorf("the backup was written but failed verification: %w", err)
	}
	res.Removed = applyRetention(folder, prefix, opt.Retention)
	return res, nil
}

func writeBackupFile(ctx context.Context, cfg dbConnectionRequest, req dbQueryRequest, engine, path string, man *backupManifest) error {
	if man.Kind == "logical" {
		return writeCompressed(path, man.Compressed, func(w io.Writer) error {
			n, err := logicalDump(ctx, req, w)
			man.Tables = n
			return err
		})
	}
	switch engine {
	case "sqlite":
		raw := filepath.Join(filepath.Dir(path), ".adomnia-backup-"+strconv.FormatInt(time.Now().UnixNano(), 36)+".db")
		if _, err := backupSQLite(cfg, raw); err != nil {
			return err
		}
		defer os.Remove(raw)
		return writeCompressed(path, man.Compressed, func(w io.Writer) error { return copyFileTo(raw, w) })
	case "postgres":
		return runTool(ctx, path, false, "pg_dump", pgEnv(cfg), "-Fc", "--no-password", "-h", cfg.Host, "-p", strconv.Itoa(cfg.Port), "-U", cfg.User, "-d", cfg.Database)
	case "mysql":
		return runTool(ctx, path, man.Compressed, "mysqldump", []string{"MYSQL_PWD=" + cfg.Password}, "--single-transaction", "--routines", "--triggers",
			"-h", cfg.Host, "-P", strconv.Itoa(cfg.Port), "-u", cfg.User, cfg.Database)
	case "mongodb":
		args, config, err := mongoToolArgs(cfg, "--archive")
		if err != nil {
			return err
		}
		defer os.Remove(config)
		if man.Compressed {
			args = append(args, "--gzip")
		}
		return runTool(ctx, path, false, "mongodump", nil, args...)
	}
	return errors.New("native backup is not available for " + engine)
}

func pgEnv(cfg dbConnectionRequest) []string {
	env := []string{"PGPASSWORD=" + cfg.Password}
	if cfg.SSLMode != "" {
		env = append(env, "PGSSLMODE="+cfg.SSLMode)
	}
	return env
}

func mongoURI(cfg dbConnectionRequest) string {
	if strings.TrimSpace(cfg.DSN) != "" {
		return cfg.DSN
	}
	auth := ""
	if cfg.User != "" {
		auth = cfg.User + ":" + cfg.Password + "@"
	}
	return fmt.Sprintf("mongodb://%s%s:%d/%s", auth, cfg.Host, cfg.Port, cfg.Database)
}

// mongoConfigFile writes the credential-bearing connection URI to a temporary
// 0600 YAML config file, so mongodump/mongorestore read it through --config
// instead of the command line, where any local user could read the password
// from the process list (F-77c59c2e08). The caller removes the file.
func mongoConfigFile(cfg dbConnectionRequest) (string, error) {
	f, err := os.CreateTemp("", "adomnia-mongo-*.yaml")
	if err != nil {
		return "", err
	}
	path := f.Name()
	fail := func(err error) (string, error) {
		_ = f.Close()
		_ = os.Remove(path)
		return "", err
	}
	if err := f.Chmod(0o600); err != nil {
		return fail(err)
	}
	// YAML single-quoted scalar: a single quote is escaped by doubling it.
	uri := strings.ReplaceAll(mongoURI(cfg), "'", "''")
	if _, err := fmt.Fprintf(f, "uri: '%s'\n", uri); err != nil {
		return fail(err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(path)
		return "", err
	}
	return path, nil
}

// mongoToolArgs appends the --config reference to the tool arguments and
// returns them together with the config file path, which the caller must
// remove after the run. The URI itself never appears in argv.
func mongoToolArgs(cfg dbConnectionRequest, args ...string) ([]string, string, error) {
	config, err := mongoConfigFile(cfg)
	if err != nil {
		return nil, "", err
	}
	return append(args, "--config", config), config, nil
}

// runTool runs a native CLI writing its stdout to path. Passwords travel in the
// environment, never on the command line; stderr is returned without them.
func runTool(ctx context.Context, path string, gz bool, tool string, env []string, args ...string) error {
	bin, err := exec.LookPath(tool)
	if err != nil {
		return fmt.Errorf("%s was not found on PATH: install the %s client tools or use a logical backup", tool, tool)
	}
	cmd := procutil.CommandContext(ctx, bin, args...)
	cmd.Env = append(os.Environ(), env...)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	return writeCompressed(path, gz, func(w io.Writer) error {
		cmd.Stdout = w
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("%s failed: %s", tool, clip(strings.TrimSpace(stderr.String()), 600))
		}
		return nil
	})
}

func writeCompressed(path string, gz bool, fill func(io.Writer) error) error {
	f, err := createAtomic(path)
	if err != nil {
		return err
	}
	bw := bufio.NewWriterSize(f, 256<<10)
	var w io.Writer = bw
	var zw *gzip.Writer
	if gz {
		zw = gzip.NewWriter(bw)
		w = zw
	}
	err = fill(w)
	if err == nil && zw != nil {
		err = zw.Close()
	}
	if err == nil {
		err = bw.Flush()
	}
	if err != nil {
		f.discard()
		return err
	}
	return f.commit()
}

func copyFileTo(path string, w io.Writer) error {
	f, err := os.Open(path) // #nosec G304 -- temporary file created by this backup
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(w, f)
	return err
}

// logicalDump writes CREATE TABLE (where the catalog has full types) and INSERTs for every table.
func logicalDump(ctx context.Context, req dbQueryRequest, w io.Writer) (int, error) {
	db, driver, cleanup, _, err := openSQL(ctx, &req)
	if err != nil {
		return 0, err
	}
	defer cleanup()
	tables, err := listTables(ctx, db, driver, "")
	if err != nil {
		return 0, errors.New(safeDatabaseError(err))
	}
	if _, err := fmt.Fprintf(w, "-- adOmnia logical backup (%s), %s\n", driver, time.Now().UTC().Format(time.RFC3339)); err != nil {
		return 0, err
	}
	for _, table := range tables {
		info, err := loadTableInfo(ctx, db, driver, "", table)
		if err != nil {
			return 0, fmt.Errorf("%s: %s", table, safeDatabaseError(err))
		}
		if ddlDrivers[driver] {
			ddl, _ := createTableDDL(driver, "", table, info)
			if _, err := fmt.Fprintf(w, "\n%s;\n", ddl); err != nil {
				return 0, err
			}
		}
		if err := dumpRows(ctx, db, driver, info, w); err != nil {
			return 0, fmt.Errorf("%s: %w", table, err)
		}
	}
	_, err = io.WriteString(w, "\n-- adOmnia backup completed\n")
	return len(tables), err
}

func dumpRows(ctx context.Context, db *sql.DB, driver string, info tableInfo, w io.Writer) error {
	cols := make([]string, len(info.Columns))
	for i, c := range info.Columns {
		cols[i] = c.Name
	}
	target := qualifiedTable(driver, "", info.Table)
	query, _, err := exportQuery(ctx, db, driver, exportRequest{Table: info.Table, Columns: cols})
	if err != nil {
		return err
	}
	rows, err := db.QueryContext(ctx, query) // NOSONAR -- identifiers quoted from the catalog
	if err != nil {
		return err
	}
	defer rows.Close()
	types, err := rows.ColumnTypes()
	if err != nil {
		return err
	}
	names, meta := describeColumns(types)
	_, err = copyRows(rows, names, meta, &sqlSink{w: w, driver: driver, table: target}, exportRequest{}, func(int64) {})
	return err
}

func fileDigest(path string) (int64, string, error) {
	f, err := os.Open(path) // #nosec G304 -- the backup this job just wrote
	if err != nil {
		return 0, "", err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	return n, hex.EncodeToString(h.Sum(nil)), err
}

func writeManifest(path string, man backupManifest) error {
	data, err := json.Marshal(man, jsontext.WithIndent("  "))
	if err != nil {
		return err
	}
	return os.WriteFile(path+".manifest.json", data, 0o600)
}

func readManifest(path string) (backupManifest, error) {
	var man backupManifest
	data, err := os.ReadFile(path + ".manifest.json") // #nosec G304 -- next to the backup the user chose
	if err != nil {
		return man, err
	}
	return man, json.Unmarshal(data, &man)
}

// verifyBackup re-reads the file: checksum, a complete gzip stream, the engine's
// own check (SQLite integrity_check, pg_restore --list) or the dump trailer.
func verifyBackup(ctx context.Context, path string, man backupManifest) (string, error) {
	size, sum, err := fileDigest(path)
	if err != nil {
		return "", err
	}
	if size != man.Size || sum != man.SHA256 {
		return "", errors.New("checksum mismatch: the file changed or is incomplete")
	}
	checks := []string{"SHA-256"}
	tail, err := readTail(path, man.Compressed, 256)
	if err != nil {
		return "", fmt.Errorf("the compressed stream is damaged: %w", err)
	}
	if man.Compressed {
		checks = append(checks, "gzip stream")
	}
	switch {
	case man.Kind == "logical":
		if !strings.Contains(tail, "-- adOmnia backup completed") {
			return "", errors.New("the script is truncated")
		}
		checks = append(checks, "complete script")
	case man.Engine == "mysql":
		if !strings.Contains(tail, "-- Dump completed") {
			return "", errors.New("the mysqldump output is truncated")
		}
		checks = append(checks, "complete dump")
	case man.Engine == "sqlite" && !man.Compressed:
		db, err := sql.Open("sqlite", sqliteDSN(path, true))
		if err != nil {
			return "", err
		}
		defer db.Close()
		var ok string
		if err := db.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&ok); err != nil || ok != "ok" {
			return "", fmt.Errorf("integrity_check: %s: %w", ok, err)
		}
		checks = append(checks, "integrity_check")
	case man.Engine == "postgres":
		if bin, err := exec.LookPath("pg_restore"); err == nil {
			cmd := procutil.CommandContext(ctx, bin, "--list", path)
			if out, err := cmd.CombinedOutput(); err != nil {
				return "", fmt.Errorf("pg_restore --list: %s", clip(string(out), 300))
			}
			checks = append(checks, "pg_restore --list")
		}
	}
	return strings.Join(checks, ", "), nil
}

// readTail reads the whole (decompressed) stream and returns its last n bytes.
func readTail(path string, gz bool, n int) (string, error) {
	f, err := os.Open(path) // #nosec G304 -- the backup being verified
	if err != nil {
		return "", err
	}
	defer f.Close()
	var r io.Reader = bufio.NewReaderSize(f, 256<<10)
	if gz {
		zr, err := gzip.NewReader(r)
		if err != nil {
			return "", err
		}
		defer zr.Close()
		r = zr
	}
	buf := make([]byte, 64<<10)
	var tail []byte
	for {
		k, err := r.Read(buf)
		tail = append(tail, buf[:k]...)
		if len(tail) > n {
			tail = tail[len(tail)-n:]
		}
		if errors.Is(err, io.EOF) {
			return string(tail), nil
		}
		if err != nil {
			return "", err
		}
	}
}

// applyRetention deletes the oldest backups of the same connection beyond keep.
func applyRetention(folder, prefix string, keep int) []string {
	removed := []string{}
	if keep <= 0 {
		return removed
	}
	matches, _ := filepath.Glob(filepath.Join(folder, prefix+"-*.manifest.json"))
	slices.Sort(matches) // names carry a sortable timestamp
	for len(matches) > keep {
		backup := strings.TrimSuffix(matches[0], ".manifest.json")
		if os.Remove(backup) == nil {
			removed = append(removed, filepath.Base(backup))
		}
		_ = os.Remove(matches[0]) // best effort: a stray manifest is harmless
		matches = matches[1:]
	}
	return removed
}

// serverVersion is best effort: the manifest is still useful without it.
func serverVersion(ctx context.Context, req dbQueryRequest, engine string) string {
	q := map[string]string{"postgres": "SHOW server_version", "mysql": "SELECT VERSION()", "sqlite": "SELECT sqlite_version()",
		"sqlserver": "SELECT CAST(SERVERPROPERTY('ProductVersion') AS NVARCHAR(64))", "oracle": "SELECT version FROM product_component_version WHERE ROWNUM = 1"}[engine]
	if q == "" {
		return ""
	}
	db, _, cleanup, _, err := openSQL(ctx, &req)
	if err != nil {
		return ""
	}
	defer cleanup()
	var v string
	_ = db.QueryRowContext(ctx, q).Scan(&v) // best effort, see above
	return v
}

// estimateSize returns the on-disk size of the database when the engine tells it cheaply.
func estimateSize(ctx context.Context, req dbQueryRequest, cfg dbConnectionRequest, engine string) int64 {
	if engine == "sqlite" {
		if info, err := os.Stat(cfg.SQLitePath); err == nil {
			return info.Size()
		}
	}
	q := map[string]string{"postgres": "SELECT pg_database_size(current_database())",
		"mysql": "SELECT COALESCE(SUM(data_length + index_length), 0) FROM information_schema.TABLES WHERE table_schema = DATABASE()"}[engine]
	if q == "" {
		return 0
	}
	db, _, cleanup, _, err := openSQL(ctx, &req)
	if err != nil {
		return 0
	}
	defer cleanup()
	var n int64
	_ = db.QueryRowContext(ctx, q).Scan(&n) // best effort: 0 falls back to the fixed minimum
	return n
}

// checkFreeSpace refuses a backup that would not fit, keeping 64 MB spare.
func checkFreeSpace(ctx context.Context, folder string, req dbQueryRequest, cfg dbConnectionRequest, engine string) error {
	free, err := freeBytes(folder)
	if err != nil {
		return nil // unknown on this platform: the write itself will fail cleanly
	}
	need := estimateSize(ctx, req, cfg, engine) + 64<<20
	if free < uint64(need) {
		return fmt.Errorf("not enough free space in %s: %d MB free, about %d MB needed", folder, free>>20, need>>20)
	}
	return nil
}
