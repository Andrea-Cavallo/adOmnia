// Package database backs adOmnia's database client: connection lifecycle, query execution, local SQLite files and sealed credential references.
package database

import (
	"context"
	"database/sql"
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
	_ "github.com/go-sql-driver/mysql"
	_ "github.com/jackc/pgx/v5/stdlib"
	_ "github.com/microsoft/go-mssqldb"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"
	_ "modernc.org/sqlite"
)

type dbConnectionRequest struct {
	IdleTimeoutMinutes int `json:"idleTimeoutMinutes,omitzero"`
	// Pool size (1-32, default 4) and connect/ping timeout (1-60 s, default 5 s).
	MaxOpenConns     int    `json:"maxOpenConns,omitzero"`
	ConnectTimeoutMS int    `json:"connectTimeoutMs,omitzero"`
	ID               string `json:"id"`
	Variables        string `json:"variables,omitempty"`
	Driver           string `json:"driver"`
	DSN              string `json:"dsn"`
	Host             string `json:"host"`
	Port             int    `json:"port"`
	Database         string `json:"database"`
	Collection       string `json:"collection"`
	User             string `json:"user"`
	Password         string `json:"password"`
	SSLMode          string `json:"sslMode"`
	SQLitePath       string `json:"sqlitePath"`
	// ReadOnly refuses every write in the backend (all engines); SQLite also opens
	// with mode=ro + query_only and PostgreSQL/MySQL/Oracle run in read-only transactions.
	ReadOnly bool   `json:"readOnly,omitempty"`
	Name     string `json:"name,omitempty"`
	// Environment is Local, Development, Test, Staging or Production; empty = automatic.
	Environment string `json:"environment,omitempty"`
	// SafeMode asks before every write; nil = on for Production connections.
	SafeMode *bool `json:"safeMode,omitempty"`
	// TLS files (PEM): CA bundle to verify the server, client certificate and key.
	TLSCAFile   string          `json:"tlsCaFile,omitempty"`
	TLSCertFile string          `json:"tlsCertFile,omitempty"`
	TLSKeyFile  string          `json:"tlsKeyFile,omitempty"`
	SSH         sshTunnelConfig `json:"ssh,omitzero"`
	// tlsServerName is the real database host when an SSH tunnel rewrites Host to 127.0.0.1.
	tlsServerName string
	// MongoDB only: SRV lookup (mongodb+srv://) and extra URI options such as
	// "authSource=admin&tls=true&replicaSet=rs0".
	SRV     bool   `json:"srv"`
	Options string `json:"options"`
	// ProjectRoot, se impostato, lega la connessione a un progetto: le operation
	// agent-control (ide_database_*) la usano solo se il root coincide con la
	// sessione risolta. Vuoto = connessione personale/globale, non esposta all'agente.
	// SECURITY(F-f9a4f13f25): senza questo scoping un agente autorizzato per un
	// progetto leggeva le credenziali di OGNI connessione salvata nell'app.
	ProjectRoot string `json:"projectRoot,omitempty"`
}

type dbQueryRequest struct {
	emit         rowBatch
	ConnectionID string            `json:"connectionId"`
	Variables    map[string]string `json:"variables"`
	handle       *connectionHandle
	Connection   dbConnectionRequest `json:"connection"`
	Query        string              `json:"query"`
	Limit        int                 `json:"limit"`
	Confirm      bool                `json:"confirm"`
	Explain      bool                `json:"explain"`
	Analyze      bool                `json:"analyze"`
	TimeoutMS    int                 `json:"timeoutMs"`
}

type dbQueryResponse struct {
	Columns       []string         `json:"columns"`
	Rows          []map[string]any `json:"rows"`
	RowsAffected  int64            `json:"rowsAffected"`
	DurationMS    int64            `json:"durationMs"`
	Driver        string           `json:"driver"`
	Limited       bool             `json:"limited"`
	Destructive   bool             `json:"destructive"`
	StatementType string           `json:"statementType"`
	// Explain is "plan" or "analyze" when the rows are an execution plan.
	Explain string `json:"explain,omitempty"`
	Warning string `json:"warning,omitempty"`
	// Documents holds ordered canonical Extended JSON when a Mongo command sets
	// canonical: true, so the document view keeps field order and BSON types.
	Documents []jsonv1.RawMessage `json:"documents,omitempty"`
	// ColumnTypes carries each SQL column's native type, nullability and
	// precision, so the grid can tell binary from text and exact numbers from floats.
	ColumnTypes []columnMeta `json:"columnTypes,omitempty"`
	// ResultSets holds the sets after the first one, when a batch or procedure returns several.
	ResultSets []resultSet `json:"resultSets,omitempty"`
}

// resultSet is one extra set of rows from a multi-result batch.
type resultSet struct {
	Columns     []string         `json:"columns"`
	Rows        []map[string]any `json:"rows"`
	Limited     bool             `json:"limited"`
	ColumnTypes []columnMeta     `json:"columnTypes,omitempty"`
}

// maxResultSets caps the extra sets read from one batch.
const maxResultSets = 20

var limitRe = regexp.MustCompile(`(?i)\blimit\s+\d+|\bfetch\s+first\s+\d+\s+rows\s+only`)
var localDatabaseNameRe = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

type createLocalSQLiteRequest struct {
	Name string `json:"name"`
	// Path, when set, is an absolute .db/.sqlite/.sqlite3 file to create instead of one in the app folder.
	Path string `json:"path"`
}

func databaseTestHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST required", http.StatusMethodNotAllowed)
		return
	}
	var req dbConnectionRequest
	if err := json.UnmarshalRead(r.Body, &req); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}
	if req.ID != "" && req.Driver == "" {
		var err error
		req, err = savedConfig(req.ID)
		if err != nil {
			http.Error(w, "saved connection not found", 400)
			return
		}
	}
	var credentialErr error
	req, credentialErr = resolveCredentials(req)
	if credentialErr != nil {
		http.Error(w, credentialErr.Error(), 400)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), req.connectTimeout())
	defer cancel()
	start := time.Now()
	h := &connectionHandle{cfg: req}
	err := h.open(ctx)
	defer h.close()
	if err != nil {
		http.Error(w, safeDatabaseError(err), http.StatusBadRequest)
		return
	}
	eng, _ := engineFor(h.driver)
	dbWriteJSON(w, map[string]any{"ok": true, "driver": h.driver, "durationMs": time.Since(start).Milliseconds(), "capabilities": eng.Capabilities})
}

func databaseQueryHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST required", http.StatusMethodNotAllowed)
		return
	}
	var req dbQueryRequest
	if err := json.UnmarshalRead(r.Body, &req); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}
	query := strings.TrimSpace(req.Query)
	if query == "" {
		http.Error(w, "query is empty", http.StatusBadRequest)
		return
	}
	if req.Limit <= 0 {
		req.Limit = 200
	}
	if req.Limit > 5000 {
		req.Limit = 5000
	}
	cleanup, status, err := prepareConnection(r.Context(), &req)
	if err != nil {
		http.Error(w, err.Error(), status)
		return
	}
	defer cleanup()
	eng, _ := engineFor(req.Connection.Driver)
	req.Query = query
	// Permissions are enforced here, not only in the UI: read-only connections
	// refuse writes and Safe Mode asks before each one.
	start := time.Now()
	if err := enforcePolicy(req); err != nil {
		recordOperation("console", req, dbQueryResponse{}, err, 0)
		status := http.StatusForbidden
		if errors.As(err, new(confirmationError)) {
			status = http.StatusConflict
		}
		http.Error(w, err.Error(), status)
		return
	}
	// Opt in per request. Keep normal JSON and HTTP error statuses until the first batch.
	streamed := false
	writeFrame := func(value any) error {
		data, err := jsonutil.Marshal(value)
		if err != nil {
			return err
		}
		if !streamed {
			w.Header().Set("Content-Type", "application/x-ndjson")
			streamed = true
		}
		if _, err := w.Write(append(data, '\n')); err != nil {
			return err
		}
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		return nil
	}
	if r.Header.Get("Accept") == "application/x-ndjson" && !req.Explain {
		req.emit = func(columns []string, meta []columnMeta, rows []map[string]any) error {
			return writeFrame(dbQueryResponse{Columns: columns, ColumnTypes: meta, Rows: rows, Driver: req.Connection.Driver})
		}
	}
	// r.Context() ends when the console aborts the request (Stop), which cancels the statement.
	resp, err := eng.run(r.Context(), req)
	recordOperation("console", req, resp, err, time.Since(start))
	if streamed {
		if err != nil {
			_ = writeFrame(map[string]string{"error": safeDatabaseError(err)})
		} else {
			_ = writeFrame(map[string]any{"done": resp})
		}
		return
	}
	if err != nil {
		status := http.StatusBadRequest
		if _, ok := errors.AsType[confirmationError](err); ok {
			status = http.StatusConflict
		}
		http.Error(w, safeDatabaseError(err), status)
		return
	}
	dbWriteJSON(w, resp)
}

// prepareConnection resolves a saved connection, its variables and engine, then
// borrows the pooled handle (saved connections) or resolves credentials and opens
// the SSH tunnel (ad-hoc ones). The cleanup releases what it took.
func prepareConnection(ctx context.Context, req *dbQueryRequest) (func(), int, error) {
	noop := func() {}
	if req.ConnectionID != "" {
		var err error
		req.Connection, err = savedConfig(req.ConnectionID)
		if err != nil {
			return noop, http.StatusBadRequest, errors.New("saved connection not found")
		}
	}
	if len(req.Variables) > 0 {
		data, _ := jsonutil.Marshal(req.Variables)
		req.Connection.Variables = string(data)
	}
	if _, err := engineFor(req.Connection.Driver); err != nil {
		return noop, http.StatusBadRequest, err
	}
	if req.Connection.ID != "" {
		acquireCtx, cancel := context.WithTimeout(ctx, req.Connection.connectTimeout())
		defer cancel()
		h, release, err := connections.acquire(acquireCtx, req.Connection)
		if err != nil {
			return noop, http.StatusBadRequest, errors.New(safeDatabaseError(err))
		}
		req.handle = h
		return release, 0, nil
	}
	var err error
	req.Connection, err = resolveCredentials(req.Connection)
	if err != nil {
		return noop, http.StatusBadRequest, errors.New(safeDatabaseError(err))
	}
	var tunnel *sshTunnel
	if req.Connection, tunnel, err = openTunnel(ctx, req.Connection); err != nil {
		return noop, http.StatusBadRequest, errors.New(safeDatabaseError(err))
	}
	return tunnel.close, 0, nil
}

// sqlRunner is a pool or a read-only transaction.
type sqlRunner interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// runSQLQuery is the engine runner shared by every database/sql driver.
func runSQLQuery(parent context.Context, req dbQueryRequest) (dbQueryResponse, error) {
	query := req.Query
	destructive, strict := destructiveQuery(req.Connection.Driver, query)
	if strict && !req.Confirm {
		return dbQueryResponse{}, errConfirmSQL
	}
	var db *sql.DB
	var driver string
	if req.handle != nil {
		db, driver = req.handle.sql, req.handle.driver
	} else {
		var err error
		db, driver, err = openDatabase(req.Connection)
		if err != nil {
			return dbQueryResponse{}, err
		}
		defer db.Close()
	}
	explainMode := ""
	if req.Explain || req.Analyze {
		explained, err := explainQuery(driver, query, req.Analyze)
		if err != nil {
			return dbQueryResponse{}, err
		}
		query = explained
		explainMode = "plan"
		if req.Analyze {
			explainMode = "analyze"
		}
	}
	stmtType := statementType(query)
	limitedQuery, limited := applyLimit(driver, query, req.Limit)
	ctx, cancel := context.WithTimeout(parent, queryTimeout(req.TimeoutMS))
	defer cancel()
	var exec sqlRunner = db
	if req.Connection.ReadOnly && driver != "sqlite" && driver != "duckdb" {
		// The server enforces read-only too, so a function or trigger cannot write.
		conn, err := db.Conn(ctx)
		if err != nil {
			return dbQueryResponse{}, err
		}
		defer conn.Close()
		tx, err := beginReadOnly(ctx, conn, driver)
		if err != nil {
			return dbQueryResponse{}, err
		}
		defer func() { _ = tx.Rollback() }()
		exec = tx
	}
	start := time.Now()
	resp := dbQueryResponse{Driver: driver, Limited: limited, Destructive: destructive, StatementType: stmtType, Explain: explainMode}
	if isResultQuery(limitedQuery) {
		rows, err := exec.QueryContext(ctx, limitedQuery) // NOSONAR -- this is the SQL console: the statement the user typed is meant to run verbatim on their own connection; the sidecar is loopback-only and applyLimit only appends a numeric LIMIT
		if err != nil {
			return dbQueryResponse{}, err
		}
		defer rows.Close()
		resp.Columns, resp.ColumnTypes, resp.Rows, _, err = scanRowBatches(rows, 0, req.emit)
		if err != nil {
			return dbQueryResponse{}, err
		}
	} else {
		res, err := exec.ExecContext(ctx, limitedQuery) // NOSONAR -- same as above: user-authored SQL executed by design in the database console
		if err != nil {
			return dbQueryResponse{}, err
		}
		resp.RowsAffected, _ = res.RowsAffected()
	}
	resp.DurationMS = time.Since(start).Milliseconds()
	return resp, nil
}

func databaseCreateLocalSQLiteHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST required", http.StatusMethodNotAllowed)
		return
	}
	var req createLocalSQLiteRequest
	if err := json.UnmarshalRead(r.Body, &req); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(req.Path) != "" {
		path, err := createSQLiteFile(req.Path)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest) // our own validation messages, local paths only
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
	path, err := createLocalSQLite(filepath.Join(configDir, "adomnia", "databases"), req.Name)
	if err != nil {
		http.Error(w, safeDatabaseError(err), http.StatusBadRequest)
		return
	}
	dbWriteJSON(w, map[string]any{"ok": true, "path": path})
}

// RegisterHandlers registers Database Studio endpoints.
func RegisterHandlers(mux *http.ServeMux) {
	mux.HandleFunc("/database/seal", databaseSealHandler)
	for _, action := range []string{"connect", "disconnect", "status"} {
		mux.HandleFunc("/database/"+action, databaseConnectionHandler(action))
	}
	mux.HandleFunc("/database/test", databaseTestHandler)
	mux.HandleFunc("/database/engines", func(w http.ResponseWriter, _ *http.Request) { dbWriteJSON(w, engines) })
	mux.HandleFunc("/database/query", databaseQueryHandler)
	mux.HandleFunc("/database/table-info", databaseTableInfoHandler)
	mux.HandleFunc("/database/table-objects", databaseTableObjectsHandler)
	mux.HandleFunc("/database/apply", databaseApplyHandler)
	mux.HandleFunc("/database/browse", databaseBrowseHandler)
	mux.HandleFunc("/database/search", databaseSearchHandler)
	mux.HandleFunc("/database/export", databaseExportHandler)
	mux.HandleFunc("/database/import/preview", databaseImportPreviewHandler)
	mux.HandleFunc("/database/import", databaseImportHandler)
	mux.HandleFunc("/database/sync/plan", databaseSyncPlanHandler)
	mux.HandleFunc("/database/sync/run", databaseSyncRunHandler)
	mux.HandleFunc("/database/backup/run", databaseBackupRunHandler)
	mux.HandleFunc("/database/backup/schedules", databaseBackupSchedulesHandler)
	mux.HandleFunc("/database/backup/history", databaseBackupHistoryHandler)
	mux.HandleFunc("/database/restore/preview", databaseRestorePreviewHandler)
	mux.HandleFunc("/database/restore", databaseRestoreHandler)
	mux.HandleFunc("/database/sqlite/create-local", databaseCreateLocalSQLiteHandler)
	mux.HandleFunc("/database/sqlite/backup", databaseSQLiteBackupHandler)
	mux.HandleFunc("/database/duckdb/create-local", databaseCreateLocalDuckDBHandler)
	mux.HandleFunc("/database/duckdb/backup", databaseDuckDBBackupHandler)
	mux.HandleFunc("/database/audit", databaseAuditHandler)
}

func createLocalSQLite(baseDir, rawName string) (string, error) {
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
	path := filepath.Join(baseDir, name+".db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return "", fmt.Errorf("create SQLite database: %w", err)
	}
	defer db.Close()
	if err := db.Ping(); err != nil {
		return "", fmt.Errorf("open SQLite database: %w", err)
	}
	_ = os.Chmod(path, 0o600)
	return filepath.Clean(path), nil
}

func openDatabase(c dbConnectionRequest) (*sql.DB, string, error) {
	driver := strings.ToLower(strings.TrimSpace(c.Driver))
	switch driver {
	case "sqlite", "sqlite3":
		db, err := openSQLite(c)
		return db, "sqlite", err
	case "duckdb", "duck":
		db, err := openDuckDB(c)
		return db, "duckdb", err
	case "sqlserver", "mssql":
		db, err := sql.Open("sqlserver", sqlServerDSN(c))
		return db, "sqlserver", err
	case "oracle", "ora", "oracledb":
		db, err := sql.Open("oracle", oracleDSN(c))
		return db, "oracle", err
	case "postgres", "postgresql", "pg":
		dsn := strings.TrimSpace(c.DSN)
		if dsn == "" {
			ssl := c.SSLMode
			if ssl == "" {
				ssl = "disable"
			}
			port := c.Port
			if port == 0 {
				port = 5432
			}
			u := &url.URL{Scheme: "postgres", Host: fmt.Sprintf("%s:%d", c.Host, port), Path: c.Database}
			if c.User != "" {
				u.User = url.UserPassword(c.User, c.Password)
			}
			q := u.Query()
			q.Set("sslmode", ssl)
			for key, value := range map[string]string{"sslrootcert": c.TLSCAFile, "sslcert": c.TLSCertFile, "sslkey": c.TLSKeyFile} {
				if strings.TrimSpace(value) != "" {
					q.Set(key, strings.TrimSpace(value))
				}
			}
			u.RawQuery = q.Encode()
			dsn = u.String()
		}
		db, err := sql.Open("pgx", dsn)
		return db, "postgres", err
	case "mysql", "mariadb":
		dsn := strings.TrimSpace(c.DSN)
		if dsn == "" {
			port := c.Port
			if port == 0 {
				port = 3306
			}
			dsn = fmt.Sprintf("%s:%s@tcp(%s:%d)/%s?parseTime=true&multiStatements=false", c.User, c.Password, c.Host, port, c.Database)
			if c.SSLMode != "" && c.SSLMode != "disable" || c.hasTLSFiles() {
				name, err := registerMySQLTLS(c)
				if err != nil {
					return nil, "", err
				}
				dsn += "&tls=" + name
			}
		}
		db, err := sql.Open("mysql", dsn)
		return db, "mysql", err
	case "db2", "ibmdb2":
		return nil, "", errors.New("IBM Db2 selected: Db2 requires IBM CLI/ODBC client libraries and is not bundled in this portable build yet")
	case "mongodb", "mongo":
		return nil, "", fmt.Errorf("MongoDB is handled by the document query runner")
	default:
		return nil, "", fmt.Errorf("unsupported database driver: %s", c.Driver)
	}
}

// SanitizeSQLitePath validates local SQLite targets before opening a database.
func SanitizeSQLitePath(raw string) (string, error) {
	path := strings.TrimSpace(raw)
	if path == "" {
		return "", fmt.Errorf("SQLite path is required")
	}
	if path == ":memory:" {
		return path, nil
	}
	if strings.ContainsRune(path, 0) {
		return "", fmt.Errorf("SQLite path contains an invalid character")
	}
	lower := strings.ToLower(path)
	if strings.HasPrefix(lower, "file:") {
		return "", fmt.Errorf("SQLite URI DSNs are not allowed; select or enter an absolute .db file path")
	}
	cleaned := filepath.Clean(path)
	if !filepath.IsAbs(cleaned) {
		return "", fmt.Errorf("SQLite path must be absolute")
	}
	return cleaned, nil
}

type mongoQueryCommand struct {
	Operation  string              `json:"operation"`
	Database   string              `json:"database"`
	Collection string              `json:"collection"`
	Filter     jsonv1.RawMessage   `json:"filter"`
	Projection jsonv1.RawMessage   `json:"projection"`
	Sort       jsonv1.RawMessage   `json:"sort"`
	Pipeline   []jsonv1.RawMessage `json:"pipeline"`
	Document   jsonv1.RawMessage   `json:"document"`
	Documents  []jsonv1.RawMessage `json:"documents"`
	Update     jsonv1.RawMessage   `json:"update"`
	Command    jsonv1.RawMessage   `json:"command"`
	Limit      int64               `json:"limit"`
	Skip       int64               `json:"skip"`
	Upsert     bool                `json:"upsert"`
	Canonical  bool                `json:"canonical"`
	// Read options for find / count / aggregate.
	MaxTimeMS int64             `json:"maxTimeMS"`
	Collation jsonv1.RawMessage `json:"collation"`
	Hint      jsonv1.RawMessage `json:"hint"`
}

func isMongoDriver(driver string) bool {
	switch strings.ToLower(strings.TrimSpace(driver)) {
	case "mongodb", "mongo":
		return true
	default:
		return false
	}
}

func openMongoDatabase(ctx context.Context, c dbConnectionRequest) (*mongo.Client, *mongo.Database, error) {
	uri := strings.TrimSpace(c.DSN)
	if uri == "" {
		host := strings.TrimSpace(c.Host)
		if host == "" {
			host = "127.0.0.1"
		}
		port := c.Port
		if port == 0 {
			port = 27017
		}
		u := &url.URL{Scheme: "mongodb", Host: fmt.Sprintf("%s:%d", host, port), Path: "/"}
		if c.SRV {
			// SRV records resolve hosts and ports; a port in the URI is rejected.
			u.Scheme = "mongodb+srv"
			u.Host = host
		}
		if c.User != "" {
			u.User = url.UserPassword(c.User, c.Password)
		}
		if opts := strings.TrimPrefix(strings.TrimSpace(c.Options), "?"); opts != "" {
			if _, err := url.ParseQuery(opts); err != nil {
				return nil, nil, fmt.Errorf("invalid connection options: %w", err)
			}
			u.RawQuery = opts
		}
		uri = u.String()
	}
	opts := options.Client().
		ApplyURI(uri).
		SetServerSelectionTimeout(c.connectTimeout()).
		SetConnectTimeout(c.connectTimeout()).
		SetMaxPoolSize(uint64(c.poolSize()))
	if c.hasTLSFiles() || c.SSLMode == "require" || c.SSLMode == "verify-full" || c.SSLMode == "verify-ca" {
		cfg, err := c.clientTLS("")
		if err != nil {
			return nil, nil, err
		}
		if cfg.ServerName == "" {
			cfg.ServerName = strings.TrimSpace(c.Host)
		}
		opts.SetTLSConfig(cfg)
	}
	client, err := connectMongo(ctx, opts)
	if isScramSHA1Unavailable(err) && opts.Auth != nil && opts.Auth.AuthMechanism == "" {
		// The driver falls back to SCRAM-SHA-1 when the server does not list the
		// user's mechanisms (user missing from authSource, or SHA-1 disabled).
		// Retry with SCRAM-SHA-256, which every MongoDB >= 4.0 supports.
		cred := *opts.Auth
		cred.AuthMechanism = "SCRAM-SHA-256"
		client, err = connectMongo(ctx, opts.SetAuth(cred))
	}
	if err != nil && strings.Contains(err.Error(), "Authentication failed") && strings.TrimSpace(c.DSN) == "" &&
		!strings.Contains(strings.ToLower(c.Options), "authsource") &&
		opts.Auth != nil && c.Database != "" && c.Database != "admin" {
		// Field-based connections have no URI path, so authSource defaults to
		// "admin"; users created inside the selected database live there instead.
		cred := *opts.Auth
		cred.AuthSource = c.Database
		if retry, retryErr := connectMongo(ctx, opts.SetAuth(cred)); retryErr == nil {
			client, err = retry, nil
		}
	}
	if err != nil {
		if strings.Contains(err.Error(), "Authentication failed") {
			return nil, nil, fmt.Errorf("%w (check credentials and authSource: the user must exist in the authSource database, default \"admin\"; add ?authSource=<db> to the connection string if it was created elsewhere)", err)
		}
		return nil, nil, err
	}
	dbName := strings.TrimSpace(c.Database)
	if dbName == "" {
		dbName = "admin"
	}
	return client, client.Database(dbName), nil
}

func connectMongo(ctx context.Context, opts *options.ClientOptions) (*mongo.Client, error) {
	client, err := mongo.Connect(opts)
	if err != nil {
		return nil, err
	}
	if err := client.Ping(ctx, readpref.Primary()); err != nil {
		_ = client.Disconnect(context.Background())
		return nil, err
	}
	return client, nil
}

func isScramSHA1Unavailable(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "SCRAM-SHA-1") && strings.Contains(msg, "MechanismUnavailable")
}

func runMongoQuery(parent context.Context, req dbQueryRequest) (dbQueryResponse, error) {
	var cmd mongoQueryCommand
	if err := json.Unmarshal([]byte(req.Query), &cmd); err != nil {
		return dbQueryResponse{}, fmt.Errorf("MongoDB query must be JSON with an operation field: %w", err)
	}
	op := strings.ToLower(strings.TrimSpace(cmd.Operation))
	if op == "" {
		return dbQueryResponse{}, fmt.Errorf("MongoDB query requires operation")
	}
	destructive, strict := mongoDestructiveOperation(op)
	if op == "runcommand" && mongoReadOnlyCommand(cmd.Command) {
		destructive, strict = false, false
	}
	if strict && !req.Confirm {
		return dbQueryResponse{}, errConfirmMongo
	}
	ctx, cancel := context.WithTimeout(parent, mongoTimeout(int64(req.TimeoutMS), cmd.MaxTimeMS))
	defer cancel()
	start := time.Now()
	client, db, cleanup, err := mongoOpenTarget(ctx, req, cmd)
	if err != nil {
		return dbQueryResponse{}, err
	}
	defer cleanup()
	resp := dbQueryResponse{
		Driver:        "mongodb",
		Destructive:   destructive,
		StatementType: "MONGO " + strings.ToUpper(op),
	}
	collectionName := strings.TrimSpace(cmd.Collection)
	if collectionName == "" {
		collectionName = strings.TrimSpace(req.Connection.Collection)
	}
	handler, ok := mongoOpHandlers[op]
	if !ok {
		return resp, fmt.Errorf("unsupported MongoDB operation %q", cmd.Operation)
	}
	octx := &mongoOpCtx{
		ctx: ctx, client: client, db: db, cmd: cmd, op: op,
		collectionName: collectionName,
		limit:          mongoQueryLimit(req.Limit, cmd.Limit),
		resp:           &resp,
	}
	if err := handler(octx); err != nil {
		return resp, err
	}
	resp.DurationMS = time.Since(start).Milliseconds()
	return resp, nil
}

func mongoDestructiveOperation(op string) (bool, bool) {
	switch op {
	case "insertone", "insertmany", "updateone", "updatemany", "replaceone", "deleteone", "deletemany":
		// Le write mirate sono marcate come distruttive ma non bloccate: l'utente le ha
		// scritte per nome. Le versioni "many" senza filtro chiedono conferma.
		return true, op == "updatemany" || op == "deletemany"
	case "dropcollection", "dropdatabase":
		return true, true
	case "runcommand":
		// Comando arbitrario (dropDatabase, write massive, drop…): il payload non è
		// classificabile dal nome, quindi sempre distruttivo e strict (review DB-2).
		return true, true
	default:
		return false, false
	}
}

func mongoRawDoc(raw jsonv1.RawMessage, fallback any) (any, error) {
	if len(raw) == 0 || strings.TrimSpace(string(raw)) == "" {
		return fallback, nil
	}
	var doc any
	// Relaxed mode also accepts canonical input, plus {"$date": "<ISO-8601>"}.
	if err := bson.UnmarshalExtJSON(raw, false, &doc); err != nil {
		return nil, err
	}
	return doc, nil
}

func mongoRawDocuments(rawDocs []jsonv1.RawMessage) ([]any, error) {
	if len(rawDocs) == 0 {
		return nil, fmt.Errorf("documents array is required")
	}
	docs := make([]any, 0, len(rawDocs))
	for _, raw := range rawDocs {
		doc, err := mongoRawDoc(raw, nil)
		if err != nil {
			return nil, err
		}
		docs = append(docs, doc)
	}
	return docs, nil
}

func mongoRawPipeline(rawStages []jsonv1.RawMessage) ([]any, error) {
	if len(rawStages) == 0 {
		return nil, fmt.Errorf("pipeline array is required")
	}
	pipeline := make([]any, 0, len(rawStages))
	for _, raw := range rawStages {
		stage, err := mongoRawDoc(raw, nil)
		if err != nil {
			return nil, err
		}
		pipeline = append(pipeline, stage)
	}
	return pipeline, nil
}

func fillMongoResult(ctx context.Context, cursor *mongo.Cursor, canonical bool, resp *dbQueryResponse) error {
	if !canonical {
		rows, err := mongoCursorRows(ctx, cursor)
		if err != nil {
			return err
		}
		resp.Rows = rows
		resp.Columns = columnsFromRows(rows)
		return nil
	}
	docs, err := mongoCanonicalDocuments(ctx, cursor)
	if err != nil {
		return err
	}
	resp.Documents = docs
	resp.RowsAffected = int64(len(docs))
	return nil
}

// mongoCanonicalDocuments keeps each document as raw BSON so field order
// survives, then renders canonical Extended JSON (types stay explicit).
func mongoCanonicalDocuments(ctx context.Context, cursor *mongo.Cursor) ([]jsonv1.RawMessage, error) {
	defer cursor.Close(ctx)
	docs := make([]jsonv1.RawMessage, 0)
	for cursor.Next(ctx) {
		out, err := bson.MarshalExtJSON(cursor.Current, true, false)
		if err != nil {
			return nil, err
		}
		docs = append(docs, jsonv1.RawMessage(out))
	}
	return docs, cursor.Err()
}

func mongoCursorRows(ctx context.Context, cursor *mongo.Cursor) ([]map[string]any, error) {
	defer cursor.Close(ctx)
	var docs []bson.M
	if err := cursor.All(ctx, &docs); err != nil {
		return nil, err
	}
	rows := make([]map[string]any, 0, len(docs))
	for _, doc := range docs {
		rows = append(rows, mongoDocToMap(doc))
	}
	return rows, nil
}

func mongoDocToMap(doc any) map[string]any {
	bytes, err := bson.MarshalExtJSON(doc, false, false)
	if err != nil {
		return map[string]any{"value": fmt.Sprint(doc)}
	}
	var row map[string]any
	if err := json.Unmarshal(bytes, &row); err != nil {
		return map[string]any{"value": string(bytes)}
	}
	return row
}

func mongoValue(value any) any {
	bytes, err := bson.MarshalExtJSON(bson.M{"value": value}, false, false)
	if err != nil {
		return fmt.Sprint(value)
	}
	var row map[string]any
	if err := json.Unmarshal(bytes, &row); err != nil {
		return string(bytes)
	}
	return row["value"]
}

func columnsFromRows(rows []map[string]any) []string {
	seen := map[string]bool{}
	cols := make([]string, 0)
	for _, row := range rows {
		for col := range row {
			if !seen[col] {
				seen[col] = true
				cols = append(cols, col)
			}
		}
	}
	return cols
}

func dbWriteJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	_ = jsonutil.MarshalWrite(w, value)
}

func statementType(query string) string {
	fields := strings.Fields(strings.TrimSpace(query))
	if len(fields) == 0 {
		return ""
	}
	return strings.ToUpper(fields[0])
}

func isResultQuery(query string) bool {
	t := statementType(query)
	return t == "SELECT" || t == "WITH" || t == "SHOW" || t == "DESCRIBE" || t == "EXPLAIN" || t == "PRAGMA" || t == "SUMMARIZE"
}

func applyLimit(driver, query string, limit int) (string, bool) {
	if !isResultQuery(query) || statementType(query) == "EXPLAIN" || statementType(query) == "PRAGMA" || statementType(query) == "DESCRIBE" || statementType(query) == "SUMMARIZE" || strings.EqualFold(strings.TrimSpace(query), "SHOW GLOBAL STATUS") || limitRe.MatchString(query) {
		return query, false
	}
	trimmed := strings.TrimRight(strings.TrimSpace(query), ";")
	if strings.EqualFold(driver, "db2") {
		return trimmed + " FETCH FIRST " + strconv.Itoa(limit) + " ROWS ONLY", true
	}
	return trimmed + " LIMIT " + strconv.Itoa(limit), true
}

// explainQuery wraps a statement in the driver's plan syntax. ANALYZE really
// executes the statement, so it is limited to read queries.
func explainQuery(driver, query string, analyze bool) (string, error) {
	trimmed := strings.TrimRight(strings.TrimSpace(query), ";")
	if analyze {
		if t := statementType(trimmed); t != "SELECT" && t != "WITH" {
			return "", errors.New("EXPLAIN ANALYZE executes the statement: only SELECT and WITH queries can be analyzed")
		}
	}
	switch driver {
	case "postgres":
		if analyze {
			return "EXPLAIN (ANALYZE, BUFFERS, FORMAT JSON) " + trimmed, nil
		}
		return "EXPLAIN (FORMAT JSON) " + trimmed, nil
	case "mysql":
		if analyze {
			return "EXPLAIN ANALYZE " + trimmed, nil
		}
		return "EXPLAIN " + trimmed, nil
	case "sqlite":
		if analyze {
			return "", errors.New("SQLite has no EXPLAIN ANALYZE: use Explain for the query plan")
		}
		return "EXPLAIN QUERY PLAN " + trimmed, nil
	case "duckdb":
		if analyze {
			return "EXPLAIN ANALYZE " + trimmed, nil
		}
		return "EXPLAIN " + trimmed, nil
	default:
		if analyze {
			return "", fmt.Errorf("EXPLAIN ANALYZE is not supported for %s", driver)
		}
		return "EXPLAIN " + trimmed, nil
	}
}

var (
	whereRe       = regexp.MustCompile(`(?i)\bwhere\b`)
	cteWriteRe    = regexp.MustCompile(`(?i)\b(delete|update)\b`)
	dollarQuoteRe = regexp.MustCompile(`^\$[A-Za-z_]*\$`)
)

// backslashEscapesStrings reports whether a backslash escapes the next character inside
// a '…' literal: true for MySQL/MariaDB only. PostgreSQL (standard_conforming_strings) and
// SQLite read it literally, so `'\'` is a complete string there.
func backslashEscapesStrings(driver string) bool {
	return strings.EqualFold(driver, "mysql") || strings.EqualFold(driver, "mariadb")
}

// isEscapeString reports whether the quote at i opens an E'…' literal (PostgreSQL, DuckDB),
// where a backslash escapes the next character whatever the driver's default.
func isEscapeString(query string, i int) bool {
	if i == 0 || (query[i-1] != 'E' && query[i-1] != 'e') {
		return false
	}
	if i == 1 {
		return true
	}
	p := query[i-2]
	return p != '_' && p != '$' && p < 0x80 && (p < '0' || p > '9') && (p|0x20 < 'a' || p|0x20 > 'z')
}

// maskSQLNonCode blanks string literals, quoted identifiers, comments and
// dollar-quoted bodies so keyword checks never match inside them. Length is kept.
func maskSQLNonCode(query string, backslashEscapes bool) string {
	out := []byte(query)
	n := len(query)
	blank := func(from, to int) {
		for i := from; i < to && i < n; i++ {
			if out[i] != '\n' {
				out[i] = ' '
			}
		}
	}
	for i := 0; i < n; {
		c := query[i]
		switch {
		case c == '-' && i+1 < n && query[i+1] == '-':
			j := i
			for j < n && query[j] != '\n' {
				j++
			}
			blank(i, j)
			i = j
		case c == '/' && i+1 < n && query[i+1] == '*':
			j := strings.Index(query[i+2:], "*/")
			if j < 0 {
				j = n
			} else {
				j += i + 4
			}
			blank(i, j)
			i = j
		case c == '\'' || c == '"' || c == '`':
			j := i + 1
			escapes := backslashEscapes || isEscapeString(query, i)
			for j < n {
				if c == '\'' && escapes && query[j] == '\\' {
					j += 2
					continue
				}
				if query[j] == c {
					if j+1 < n && query[j+1] == c {
						j += 2
						continue
					}
					j++
					break
				}
				j++
			}
			blank(i, j)
			i = j
		case c == '$':
			tag := dollarQuoteRe.FindString(query[i:])
			if tag == "" {
				i++
				continue
			}
			j := strings.Index(query[i+len(tag):], tag)
			if j < 0 {
				j = n
			} else {
				j += i + 2*len(tag)
			}
			blank(i, j)
			i = j
		default:
			i++
		}
	}
	return string(out)
}

// destructiveQuery reports whether any statement of the script changes or drops
// data (destructive) and whether it needs an explicit confirmation (strict):
// DROP/TRUNCATE, or DELETE/UPDATE without a real WHERE clause. Strings and
// comments are ignored, so a WHERE on its own line counts and a leading comment
// cannot hide the statement.
func destructiveQuery(driver, query string) (bool, bool) {
	if pgSessionAction.MatchString(maskSQLNonCode(query, backslashEscapesStrings(driver))) {
		return true, true
	}
	destructive, strict := false, false
	for stmt := range strings.SplitSeq(maskSQLNonCode(query, backslashEscapesStrings(driver)), ";") {
		fields := strings.Fields(strings.ToUpper(stmt))
		if len(fields) == 0 {
			continue
		}
		first := fields[0]
		if first == "WITH" && cteWriteRe.MatchString(stmt) {
			first = strings.ToUpper(cteWriteRe.FindString(stmt))
		}
		switch first {
		// DROP/TRUNCATE distruggono; CALL/DO/COPY/MERGE/REPLACE/LOAD/GRANT/REVOKE possono
		// cambiare dati, stato o privilegi senza che lo si veda dallo statement: sempre conferma
		// (review di sicurezza DB-2). Anche `COPY … TO` è una lettura, ma scrive su file.
		case "KILL", "DROP", "TRUNCATE", "CALL", "EXEC", "EXECUTE", "DO", "COPY", "MERGE", "REPLACE", "LOAD", "GRANT", "REVOKE":
			destructive, strict = true, true
		case "ALTER":
			destructive = true
		case "DELETE", "UPDATE":
			destructive = true
			if !whereRe.MatchString(stmt) {
				strict = true
			}
		}
	}
	return destructive, strict
}
