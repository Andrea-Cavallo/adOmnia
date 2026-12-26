package database

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
	"github.com/Andrea-Cavallo/adOmnia/internal/storage"
)

func serveDatabase(t *testing.T, method, target string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var payload string
	switch typed := body.(type) {
	case string:
		payload = typed
	case nil:
	default:
		data, err := jsonutil.Marshal(typed)
		if err != nil {
			t.Fatal(err)
		}
		payload = string(data)
	}
	mux := http.NewServeMux()
	RegisterHandlers(mux)
	recorder := httptest.NewRecorder()
	mux.ServeHTTP(recorder, httptest.NewRequest(method, target, strings.NewReader(payload)))
	return recorder
}

func decodeQueryResponse(t *testing.T, recorder *httptest.ResponseRecorder) dbQueryResponse {
	t.Helper()
	if recorder.Code != http.StatusOK {
		t.Fatalf("status %d: %s", recorder.Code, recorder.Body.String())
	}
	var out dbQueryResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// openSavedConnections opens a temporary store holding the given saved connections.
func openSavedConnections(t *testing.T, configs ...dbConnectionRequest) {
	t.Helper()
	if err := storage.Open(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(storage.Close)
	raw, err := jsonutil.Marshal(configs)
	if err != nil {
		t.Fatal(err)
	}
	if err := storage.Put("database", "connections", raw); err != nil {
		t.Fatal(err)
	}
}

func newSQLiteFile(t *testing.T, setup string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "data.db")
	if _, err := createSQLiteFile(path); err != nil {
		t.Fatal(err)
	}
	db, _, err := openDatabase(dbConnectionRequest{Driver: "sqlite", SQLitePath: path})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if setup != "" {
		if _, err := db.Exec(setup); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

func TestDatabaseHandlersRejectBadRequests(t *testing.T) {
	cases := []struct {
		name   string
		method string
		target string
		body   any
		status int
	}{
		{"test GET", http.MethodGet, "/database/test", nil, http.StatusMethodNotAllowed},
		{"test bad JSON", http.MethodPost, "/database/test", "{", http.StatusBadRequest},
		{"test unsupported driver", http.MethodPost, "/database/test", dbConnectionRequest{Driver: "informix"}, http.StatusBadRequest},
		{"test bad variables", http.MethodPost, "/database/test", dbConnectionRequest{Driver: "sqlite", SQLitePath: ":memory:", Variables: "{"}, http.StatusBadRequest},
		{"test bad redis", http.MethodPost, "/database/test", dbConnectionRequest{Driver: "redis"}, http.StatusBadRequest},
		{"test bad mongo options", http.MethodPost, "/database/test", dbConnectionRequest{Driver: "mongodb", Options: "%zz"}, http.StatusBadRequest},
		{"query GET", http.MethodGet, "/database/query", nil, http.StatusMethodNotAllowed},
		{"query bad JSON", http.MethodPost, "/database/query", "{", http.StatusBadRequest},
		{"query empty", http.MethodPost, "/database/query", dbQueryRequest{Query: "  "}, http.StatusBadRequest},
		{"query unsupported driver", http.MethodPost, "/database/query", dbQueryRequest{Query: "SELECT 1", Connection: dbConnectionRequest{Driver: "db2"}}, http.StatusBadRequest},
		{"query bad variables", http.MethodPost, "/database/query", dbQueryRequest{Query: "SELECT 1", Connection: dbConnectionRequest{Driver: "sqlite", Variables: "{"}}, http.StatusBadRequest},
		{"query strict needs confirm", http.MethodPost, "/database/query", dbQueryRequest{Query: "DROP TABLE x", Connection: dbConnectionRequest{Driver: "sqlite", SQLitePath: ":memory:"}}, http.StatusConflict},
		{"query bad analyze", http.MethodPost, "/database/query", dbQueryRequest{Query: "SELECT 1", Analyze: true, Connection: dbConnectionRequest{Driver: "sqlite", SQLitePath: ":memory:"}}, http.StatusBadRequest},
		{"query SQL error", http.MethodPost, "/database/query", dbQueryRequest{Query: "SELECT * FROM missing", Connection: dbConnectionRequest{Driver: "sqlite", SQLitePath: ":memory:"}}, http.StatusBadRequest},
		{"query exec error", http.MethodPost, "/database/query", dbQueryRequest{Query: "INSERT INTO missing VALUES (1)", Connection: dbConnectionRequest{Driver: "sqlite", SQLitePath: ":memory:"}}, http.StatusBadRequest},
		{"query mongo bad JSON", http.MethodPost, "/database/query", dbQueryRequest{Query: "find", Connection: dbConnectionRequest{Driver: "mongodb"}}, http.StatusBadRequest},
		{"query mongo drop needs confirm", http.MethodPost, "/database/query", dbQueryRequest{Query: `{"operation":"dropDatabase"}`, Connection: dbConnectionRequest{Driver: "mongodb"}}, http.StatusConflict},
		{"create sqlite GET", http.MethodGet, "/database/sqlite/create-local", nil, http.StatusMethodNotAllowed},
		{"create sqlite bad JSON", http.MethodPost, "/database/sqlite/create-local", "{", http.StatusBadRequest},
		{"seal GET", http.MethodGet, "/database/seal", nil, http.StatusMethodNotAllowed},
		{"seal bad JSON", http.MethodPost, "/database/seal", "{", http.StatusBadRequest},
		{"seal null", http.MethodPost, "/database/seal", "null", http.StatusBadRequest},
		{"seal non-string password", http.MethodPost, "/database/seal", `{"password":42}`, http.StatusBadRequest},
		{"seal extra protected plaintext", http.MethodPost, "/database/seal", `{"password":"plain","extraProtected":true}`, http.StatusLocked},
		{"connect GET", http.MethodGet, "/database/connect", nil, http.StatusMethodNotAllowed},
		{"connect without id", http.MethodPost, "/database/connect", `{}`, http.StatusBadRequest},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := serveDatabase(t, tc.method, tc.target, tc.body)
			if got.Code != tc.status {
				t.Fatalf("status = %d, want %d (%q)", got.Code, tc.status, got.Body.String())
			}
		})
	}
}

func TestDatabaseErrorsNeverEchoDriverMessages(t *testing.T) {
	dsn := "postgres://admin:do-not-leak@127.0.0.1:1/app?connect_timeout=1"
	got := serveDatabase(t, http.MethodPost, "/database/test", dbConnectionRequest{Driver: "postgres", DSN: dsn})
	if got.Code != http.StatusBadRequest || strings.Contains(got.Body.String(), "do-not-leak") {
		t.Fatalf("test = %d %q", got.Code, got.Body.String())
	}
	if !strings.Contains(got.Body.String(), "Database operation failed") {
		t.Fatalf("generic message missing: %q", got.Body.String())
	}
}

func TestDatabaseTestHandlerPingsSQLiteAndSavedConnection(t *testing.T) {
	path := newSQLiteFile(t, "")
	openSavedConnections(t, dbConnectionRequest{ID: "saved", Driver: "sqlite", SQLitePath: path})

	var out map[string]any
	direct := serveDatabase(t, http.MethodPost, "/database/test", dbConnectionRequest{Driver: "sqlite", SQLitePath: path})
	if err := json.Unmarshal(direct.Body.Bytes(), &out); err != nil || out["ok"] != true || out["driver"] != "sqlite" {
		t.Fatalf("direct test = %d %q", direct.Code, direct.Body.String())
	}
	saved := serveDatabase(t, http.MethodPost, "/database/test", `{"id":"saved"}`)
	if saved.Code != http.StatusOK {
		t.Fatalf("saved test = %d %q", saved.Code, saved.Body.String())
	}
	missing := serveDatabase(t, http.MethodPost, "/database/test", `{"id":"nope"}`)
	if missing.Code != http.StatusBadRequest || !strings.Contains(missing.Body.String(), "saved connection not found") {
		t.Fatalf("missing saved = %d %q", missing.Code, missing.Body.String())
	}
}

func TestDatabaseQueryHandlerModes(t *testing.T) {
	path := newSQLiteFile(t, "CREATE TABLE items (id INTEGER PRIMARY KEY, name TEXT, raw BLOB); INSERT INTO items (name, raw) VALUES ('a', x'6869'), ('b', NULL)")
	conn := dbConnectionRequest{Driver: "sqlite", SQLitePath: path}

	explained := decodeQueryResponse(t, serveDatabase(t, http.MethodPost, "/database/query", dbQueryRequest{Connection: conn, Query: "SELECT * FROM items", Explain: true}))
	if explained.Explain != "plan" || explained.StatementType != "EXPLAIN" || len(explained.Rows) == 0 || explained.Limited {
		t.Fatalf("explain = %+v", explained)
	}

	selected := decodeQueryResponse(t, serveDatabase(t, http.MethodPost, "/database/query", dbQueryRequest{Connection: conn, Query: "SELECT name, raw FROM items ORDER BY id", Limit: 99999}))
	if len(selected.Rows) != 2 || selected.Rows[0]["raw"] != `\x6869` || !selected.Limited {
		t.Fatalf("select = %+v", selected)
	}

	updated := decodeQueryResponse(t, serveDatabase(t, http.MethodPost, "/database/query", dbQueryRequest{Connection: conn, Query: "UPDATE items SET name = 'z' WHERE id = 1"}))
	if updated.RowsAffected != 1 || !updated.Destructive || updated.StatementType != "UPDATE" {
		t.Fatalf("update = %+v", updated)
	}

	// Variables are substituted into the connection before it is opened.
	templated := dbConnectionRequest{Driver: "sqlite", SQLitePath: "{{dbPath}}"}
	withVars := decodeQueryResponse(t, serveDatabase(t, http.MethodPost, "/database/query", dbQueryRequest{
		Connection: templated, Query: "SELECT count(*) AS n FROM items", Variables: map[string]string{"dbPath": path},
	}))
	if withVars.Rows[0]["n"] != float64(2) {
		t.Fatalf("templated query = %+v", withVars)
	}
}

func TestDatabaseQueryHandlerUsesManagedConnection(t *testing.T) {
	path := newSQLiteFile(t, "CREATE TABLE t (v TEXT); INSERT INTO t VALUES ('x')")
	id := "managed-" + t.Name()
	openSavedConnections(t, dbConnectionRequest{ID: id, Driver: "sqlite", SQLitePath: path})
	t.Cleanup(func() { connections.disconnect(id) })

	out := decodeQueryResponse(t, serveDatabase(t, http.MethodPost, "/database/query", dbQueryRequest{ConnectionID: id, Query: "SELECT v FROM t"}))
	if len(out.Rows) != 1 || out.Rows[0]["v"] != "x" {
		t.Fatalf("managed query = %+v", out)
	}
	if connections.status(id).State != "connected" {
		t.Fatalf("status = %+v", connections.status(id))
	}
	missing := serveDatabase(t, http.MethodPost, "/database/query", dbQueryRequest{ConnectionID: "absent", Query: "SELECT 1"})
	if missing.Code != http.StatusBadRequest {
		t.Fatalf("missing saved connection = %d", missing.Code)
	}
	broken := serveDatabase(t, http.MethodPost, "/database/query", dbQueryRequest{Connection: dbConnectionRequest{ID: "broken-" + t.Name(), Driver: "informix"}, Query: "SELECT 1"})
	if broken.Code != http.StatusBadRequest {
		t.Fatalf("broken managed connection = %d", broken.Code)
	}
}

func TestDatabaseConnectionHandlerLifecycle(t *testing.T) {
	path := newSQLiteFile(t, "")
	id := "conn-" + t.Name()
	openSavedConnections(t, dbConnectionRequest{ID: id, Driver: "sqlite", SQLitePath: path})
	t.Cleanup(func() { connections.disconnect(id) })

	decode := func(recorder *httptest.ResponseRecorder) connectionStatus {
		t.Helper()
		if recorder.Code != http.StatusOK {
			t.Fatalf("status %d: %s", recorder.Code, recorder.Body.String())
		}
		var status connectionStatus
		if err := json.Unmarshal(recorder.Body.Bytes(), &status); err != nil {
			t.Fatal(err)
		}
		return status
	}

	if got := decode(serveDatabase(t, http.MethodPost, "/database/connect", map[string]any{"connectionId": id, "variables": map[string]string{"x": "y"}})); got.State != "connected" {
		t.Fatalf("connect = %+v", got)
	}
	if got := decode(serveDatabase(t, http.MethodPost, "/database/status", map[string]any{"connectionId": id})); got.State != "connected" {
		t.Fatalf("status = %+v", got)
	}
	if got := decode(serveDatabase(t, http.MethodPost, "/database/disconnect", map[string]any{"connectionId": id})); got.State != "disconnected" {
		t.Fatalf("disconnect = %+v", got)
	}

	inline := "inline-" + t.Name()
	t.Cleanup(func() { connections.disconnect(inline) })
	if got := decode(serveDatabase(t, http.MethodPost, "/database/connect", map[string]any{
		"connectionId": inline, "connection": dbConnectionRequest{Driver: "sqlite", SQLitePath: ":memory:"},
	})); got.State != "connected" {
		t.Fatalf("inline connect = %+v", got)
	}

	if got := serveDatabase(t, http.MethodPost, "/database/connect", map[string]any{"connectionId": "unknown"}); got.Code != http.StatusBadRequest {
		t.Fatalf("unknown saved = %d", got.Code)
	}
	failing := "failing-" + t.Name()
	t.Cleanup(func() { connections.disconnect(failing) })
	if got := serveDatabase(t, http.MethodPost, "/database/connect", map[string]any{
		"connectionId": failing, "connection": dbConnectionRequest{Driver: "informix"},
	}); got.Code != http.StatusBadRequest {
		t.Fatalf("failing connect = %d", got.Code)
	}
}

func TestDatabaseSealHandlerPassphraseAndPassthrough(t *testing.T) {
	// No credentials: nothing to seal, the connection is only marked as saved.
	got := serveDatabase(t, http.MethodPost, "/database/seal", `{"host":"db","password":""}`)
	var out struct {
		Connection map[string]any `json:"connection"`
		Fallback   bool           `json:"fallback"`
	}
	if err := json.Unmarshal(got.Body.Bytes(), &out); err != nil || out.Connection["savedInVault"] != true || out.Connection["host"] != "db" {
		t.Fatalf("empty seal = %d %q", got.Code, got.Body.String())
	}

	// An extra passphrase wraps the credential in an age reference and is never returned.
	got = serveDatabase(t, http.MethodPost, "/database/seal", `{"password":"s3cret","extraPassphrase":"pw"}`)
	if err := json.Unmarshal(got.Body.Bytes(), &out); err != nil {
		t.Fatalf("passphrase seal = %d %q", got.Code, got.Body.String())
	}
	ref, _ := out.Connection["password"].(string)
	if !strings.HasPrefix(ref, "vault:") || strings.Contains(got.Body.String(), "s3cret") || out.Connection["extraPassphrase"] != nil || out.Connection["extraProtected"] != true {
		t.Fatalf("passphrase seal = %q", got.Body.String())
	}

	// Already protected references are kept as they are.
	got = serveDatabase(t, http.MethodPost, "/database/seal", map[string]any{"password": ref, "extraProtected": true})
	if err := json.Unmarshal(got.Body.Bytes(), &out); err != nil || out.Connection["password"] != ref {
		t.Fatalf("keep protected = %d %q", got.Code, got.Body.String())
	}

	// A local seal from another installation is refused, not silently replaced.
	got = serveDatabase(t, http.MethodPost, "/database/seal", `{"dsn":"vault:local:v1:@@@"}`)
	if got.Code != http.StatusBadRequest {
		t.Fatalf("foreign local seal = %d %q", got.Code, got.Body.String())
	}
	// Changing extra protection needs the old reference to open.
	got = serveDatabase(t, http.MethodPost, "/database/seal", `{"password":"vault:not-age","extraPassphrase":"pw"}`)
	if got.Code != http.StatusLocked {
		t.Fatalf("locked reprotect = %d %q", got.Code, got.Body.String())
	}
}

func TestDatabaseCreateLocalSQLiteHandler(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("APPDATA", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("HOME", dir)
	configDir, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	got := serveDatabase(t, http.MethodPost, "/database/sqlite/create-local", `{"name":"notes"}`)
	var out map[string]any
	if err := json.Unmarshal(got.Body.Bytes(), &out); err != nil || out["ok"] != true {
		t.Fatalf("create = %d %q", got.Code, got.Body.String())
	}
	want := filepath.Join(configDir, "adomnia", "databases", "notes.db")
	if out["path"] != want {
		t.Fatalf("path = %v, want %s", out["path"], want)
	}
	if _, err := os.Stat(want); err != nil {
		t.Fatalf("database file not created: %v", err)
	}
	if bad := serveDatabase(t, http.MethodPost, "/database/sqlite/create-local", `{"name":"a b"}`); bad.Code != http.StatusBadRequest {
		t.Fatalf("bad name = %d", bad.Code)
	}
	// Empty name falls back to the default database name.
	if def := serveDatabase(t, http.MethodPost, "/database/sqlite/create-local", `{}`); !strings.Contains(def.Body.String(), "adomnia-local.db") {
		t.Fatalf("default name = %q", def.Body.String())
	}
}

func TestCreateLocalSQLiteFailsWhenDirectoryIsAFile(t *testing.T) {
	file := filepath.Join(t.TempDir(), "blocker")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := createLocalSQLite(file, "x"); err == nil {
		t.Fatal("createLocalSQLite() succeeded under a file")
	}
}

func TestOpenDatabaseBuildsDriverDSNs(t *testing.T) {
	cases := []struct {
		name   string
		cfg    dbConnectionRequest
		driver string
		errSub string
	}{
		{"postgres fields", dbConnectionRequest{Driver: "PG", Host: "h", User: "u", Password: "p", Database: "/d"}, "postgres", ""},
		{"postgres dsn", dbConnectionRequest{Driver: "postgresql", DSN: "postgres://h/d"}, "postgres", ""},
		{"mysql fields", dbConnectionRequest{Driver: "mariadb", Host: "h", User: "u", Password: "p", Database: "d"}, "mysql", ""},
		{"mysql dsn", dbConnectionRequest{Driver: "mysql", DSN: "u:p@tcp(h:3306)/d"}, "mysql", ""},
		{"sqlite dsn field", dbConnectionRequest{Driver: "sqlite3", DSN: ":memory:"}, "sqlite", ""},
		{"sqlite missing path", dbConnectionRequest{Driver: "sqlite"}, "", "required"},
		{"sqlite nul", dbConnectionRequest{Driver: "sqlite", SQLitePath: "/a\x00b"}, "", "invalid character"},
		{"db2", dbConnectionRequest{Driver: "ibmdb2"}, "", "IBM Db2"},
		{"mongo", dbConnectionRequest{Driver: "mongo"}, "", "document query runner"},
		{"unknown", dbConnectionRequest{Driver: "informix"}, "", "unsupported"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db, driver, err := openDatabase(tc.cfg)
			if tc.errSub != "" {
				if err == nil || !strings.Contains(err.Error(), tc.errSub) {
					t.Fatalf("error = %v, want %q", err, tc.errSub)
				}
				return
			}
			if err != nil {
				t.Fatalf("openDatabase() error = %v", err)
			}
			defer db.Close()
			if driver != tc.driver {
				t.Fatalf("driver = %q, want %q", driver, tc.driver)
			}
		})
	}
}

func TestApplyLimitAndStatementType(t *testing.T) {
	cases := []struct {
		driver, query, want string
		limited             bool
	}{
		{"sqlite", "SELECT 1;", "SELECT 1 LIMIT 5", true},
		{"db2", "select * from t", "select * from t FETCH FIRST 5 ROWS ONLY", true},
		{"postgres", "SELECT 1 LIMIT 2", "SELECT 1 LIMIT 2", false},
		{"postgres", "EXPLAIN SELECT 1", "EXPLAIN SELECT 1", false},
		{"postgres", "INSERT INTO t VALUES (1)", "INSERT INTO t VALUES (1)", false},
	}
	for _, tc := range cases {
		got, limited := applyLimit(tc.driver, tc.query, 5)
		if got != tc.want || limited != tc.limited {
			t.Errorf("applyLimit(%s, %q) = %q, %v", tc.driver, tc.query, got, limited)
		}
	}
	if statementType("   ") != "" || statementType("  with x") != "WITH" {
		t.Fatal("statementType mismatch")
	}
	if got, err := explainQuery("db2", "SELECT 1", false); err != nil || got != "EXPLAIN SELECT 1" {
		t.Fatalf("default explain = %q, %v", got, err)
	}
	if _, err := explainQuery("db2", "SELECT 1", true); err == nil {
		t.Fatal("analyze accepted for unsupported driver")
	}
	if got, err := explainQuery("mysql", "SELECT 1", false); err != nil || got != "EXPLAIN SELECT 1" {
		t.Fatalf("mysql explain = %q, %v", got, err)
	}
}

func TestSafeDatabaseErrorKeepsOnlyOwnMessages(t *testing.T) {
	for _, err := range []error{errConfirmSQL, errConfirmMongo, errConfirmRedis} {
		if got := safeDatabaseError(fmt.Errorf("wrapped: %w", err)); got != err.Error() {
			t.Fatalf("safeDatabaseError(%q) = %q", err, got)
		}
	}
	if got := safeDatabaseError(errors.New("dangerous query requires confirmation")); strings.Contains(got, "confirmation") {
		t.Fatalf("a driver message must not pass as a confirmation: %q", got)
	}
	if got := safeDatabaseError(errors.New("dial tcp user:pw@host")); strings.Contains(got, "pw") {
		t.Fatalf("leak: %q", got)
	}
}

func TestResolveCredentialsSubstitutesVariables(t *testing.T) {
	cfg, err := resolveCredentials(dbConnectionRequest{
		DSN: "postgres://{{user}}@{{host}}/{{missing}}", Variables: `{"user":"app","host":"db"}`,
	})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DSN != "postgres://app@db/{{missing}}" {
		t.Fatalf("DSN = %q", cfg.DSN)
	}
	if _, err := resolveCredentials(dbConnectionRequest{Host: "{{h}}", Variables: `{"h":"vault:locked-ref"}`}); err == nil {
		t.Fatal("a vault variable that cannot be opened must fail")
	}
	if _, err := resolveCredentials(dbConnectionRequest{Password: "vault:locked-ref"}); err == nil {
		t.Fatal("a locked vault password must fail")
	}
}

func TestAgentConnectionsListsOnlySQLDriversWithoutSecrets(t *testing.T) {
	openSavedConnections(t,
		dbConnectionRequest{ID: "pg", Driver: "postgres", DSN: "postgres://u:secret@h/d"},
		dbConnectionRequest{ID: "lite", Driver: "sqlite", SQLitePath: "/x.db"},
		dbConnectionRequest{ID: "mongo", Driver: "mongodb"},
		dbConnectionRequest{ID: "db2", Driver: "db2"},
	)
	got, err := AgentConnections()
	if err != nil {
		t.Fatal(err)
	}
	list := got.([]map[string]string)
	// postgres, sqlite (read-only transactions) and mongodb (NoSQL read-only by
	// classification) are listed; db2 is not available.
	if len(list) != 3 {
		t.Fatalf("connections = %v", list)
	}
	ids := map[string]bool{}
	for _, c := range list {
		ids[c["id"]] = true
		if c["name"] == "" && c["id"] != "" {
			// name is optional; just check no secrets below
		}
	}
	if !ids["pg"] || !ids["lite"] || !ids["mongo"] {
		t.Fatalf("connections = %v", list)
	}
	encoded, _ := jsonutil.Marshal(list)
	if strings.Contains(string(encoded), "secret") {
		t.Fatalf("credentials leaked: %s", encoded)
	}

	if err := storage.Put("database", "connections", []byte("not json")); err != nil {
		t.Fatal(err)
	}
	if _, err := AgentConnections(); err == nil {
		t.Fatal("corrupt connections accepted")
	}
	if _, err := savedConfig("pg"); err == nil {
		t.Fatal("savedConfig read corrupt connections")
	}
}

func TestAgentQueryRejectsMissingInputs(t *testing.T) {
	openSavedConnections(t,
		dbConnectionRequest{ID: "bad-driver", Driver: "informix"},
		dbConnectionRequest{ID: "locked", Driver: "sqlite", SQLitePath: "vault:locked"},
	)
	for _, tc := range []struct{ id, query, want string }{
		{"", "SELECT 1", "required"},
		{"x", " ", "required"},
		{"absent", "SELECT 1", "not found"},
		{"bad-driver", "SELECT 1", "unsupported database driver"},
		{"locked", "SELECT 1", "Database operation failed"},
	} {
		if _, err := AgentQuery(context.Background(), tc.id, tc.query, 10); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("AgentQuery(%q, %q) error = %v, want %q", tc.id, tc.query, err, tc.want)
		}
	}
}

func TestAgentQueryReturnsAllRowsUnderLimit(t *testing.T) {
	path := newSQLiteFile(t, "CREATE TABLE t (v TEXT, b BLOB); INSERT INTO t VALUES ('a', x'6869')")
	openSavedConnections(t, dbConnectionRequest{ID: "lite", Driver: "sqlite", SQLitePath: path})
	got, err := AgentQuery(context.Background(), "lite", "SELECT v, b FROM t", 0)
	if err != nil {
		t.Fatal(err)
	}
	result := got.(map[string]any)
	rows := result["rows"].([]map[string]any)
	if result["limited"] != false || len(rows) != 1 || rows[0]["b"] != `\x6869` {
		t.Fatalf("result = %v", result)
	}
	if _, err := AgentQuery(context.Background(), "lite", "SELECT * FROM missing", 0); err == nil {
		t.Fatal("query on a missing table succeeded")
	}
}

func TestStatementsNeedPostgres(t *testing.T) {
	id := "observe-" + t.Name()
	broken := "broken-" + t.Name()
	openSavedConnections(t,
		dbConnectionRequest{ID: id, Driver: "sqlite", SQLitePath: ":memory:"},
		dbConnectionRequest{ID: broken, Driver: "informix"},
	)
	t.Cleanup(func() { connections.disconnect(id); connections.disconnect(broken) })
	ctx := context.Background()
	if _, err := MarkStatements(ctx, id); !errors.Is(err, ErrStatementsUnavailable) {
		t.Fatalf("MarkStatements() error = %v", err)
	}
	if _, _, err := StatementsSince(ctx, id, nil, 10); !errors.Is(err, ErrStatementsUnavailable) {
		t.Fatalf("StatementsSince() error = %v", err)
	}
	if _, err := MarkStatements(ctx, "absent"); err == nil || errors.Is(err, ErrStatementsUnavailable) {
		t.Fatalf("MarkStatements(absent) error = %v", err)
	}
	if _, _, err := StatementsSince(ctx, broken, nil, 10); err == nil || errors.Is(err, ErrStatementsUnavailable) {
		t.Fatalf("StatementsSince(broken) error = %v", err)
	}
}

func TestManagerMaintainPingsAndRecordsFailures(t *testing.T) {
	m := newConnectionManager()
	defer m.Close()
	cfg := dbConnectionRequest{ID: "health", Driver: "sqlite", SQLitePath: ":memory:", IdleTimeoutMinutes: 500}
	h, release, err := m.acquire(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if h.idleTimeout() != 120*time.Minute {
		t.Fatalf("idleTimeout = %v, want the 120 minute cap", h.idleTimeout())
	}
	h.checked = time.Now().Add(-time.Minute)
	release()

	// A healthy connection is pinged and its check time moves forward.
	now := time.Now()
	m.maintain(now)
	h.mu.Lock()
	checked := h.checked
	h.mu.Unlock()
	if !checked.Equal(now) || m.status(cfg.ID).State != "connected" {
		t.Fatalf("healthy ping not recorded: checked=%v status=%+v", checked, m.status(cfg.ID))
	}

	// A dead client turns into an error with backoff.
	h.mu.Lock()
	_ = h.sql.Close()
	h.checked = time.Now().Add(-time.Minute)
	h.mu.Unlock()
	m.maintain(time.Now())
	if got := m.status(cfg.ID); got.State != "error" || got.Error == "" {
		t.Fatalf("failed ping status = %+v", got)
	}

	// A busy handle is skipped instead of blocking the monitor.
	h.mu.Lock()
	m.maintain(time.Now().Add(time.Hour))
	h.mu.Unlock()

	// A closed handle reports that it is closed.
	closed := &connectionHandle{}
	if err := closed.ping(context.Background()); err == nil {
		t.Fatal("ping on a closed handle succeeded")
	}
}

func TestConnectionManagerCloseIsIdempotent(t *testing.T) {
	m := newConnectionManager()
	if _, release, err := m.acquire(context.Background(), dbConnectionRequest{ID: "c", Driver: "sqlite", SQLitePath: ":memory:"}); err != nil {
		t.Fatal(err)
	} else {
		release()
	}
	m.Close()
	m.Close()
	if h := m.entry("c"); h.sql != nil || h.wanted {
		t.Fatal("Close left an open client")
	}
}
