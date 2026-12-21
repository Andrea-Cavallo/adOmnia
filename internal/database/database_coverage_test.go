package database

import (
	"context"
	"database/sql"
	jsonv1 "encoding/json"
	"errors"
	"fmt"
	"math"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	gocql "github.com/apache/cassandra-gocql-driver/v2"
	go_ora "github.com/sijms/go-ora/v2"
	"github.com/sijms/go-ora/v2/network"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// ── database.go ───────────────────────────────────────────────────────────

func TestCovDatabaseOpenPathsAndLocalSQLite(t *testing.T) {
	// createLocalSQLite default name and directory errors.
	dir := t.TempDir()
	path, err := createLocalSQLite(dir, "   ")
	if err != nil || filepath.Base(path) != "adomnia-local.db" {
		t.Fatalf("default local sqlite = %q %v", path, err)
	}
	if _, err := createLocalSQLite(dir, "bad name!"); err == nil {
		t.Fatal("invalid database name must fail")
	}
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := createLocalSQLite(file, "x"); err == nil {
		t.Fatal("baseDir that is a file must fail")
	}

	// SanitizeSQLitePath extra validation.
	if _, err := SanitizeSQLitePath("   "); err == nil {
		t.Fatal("empty sqlite path must fail")
	}
	if _, err := SanitizeSQLitePath("bad\x00path"); err == nil {
		t.Fatal("NUL sqlite path must fail")
	}
	if got, err := SanitizeSQLitePath("  " + filepath.Join(dir, "a", "..", "b.db") + " "); err != nil || got != filepath.Join(dir, "b.db") {
		t.Fatalf("cleaned sqlite path = %q %v", got, err)
	}

	// openDatabase driver aliases.
	for _, tc := range []struct {
		driver string
		want   string
	}{
		{"sqlite", "sqlite"}, {"sqlite3", "sqlite"},
		{"sqlserver", "sqlserver"}, {"mssql", "sqlserver"},
		{"oracle", "oracle"}, {"ora", "oracle"}, {"oracledb", "oracle"},
		{"postgres", "postgres"}, {"postgresql", "postgres"}, {"pg", "postgres"},
		{"mysql", "mysql"}, {"mariadb", "mysql"},
	} {
		sqlitePath := filepath.Join(dir, tc.driver+".db")
		if tc.want == "sqlite" {
			sqlitePath = ":memory:"
		}
		cfg := dbConnectionRequest{Driver: tc.driver, SQLitePath: sqlitePath,
			Host: "127.0.0.1", Port: 1, Database: "d", User: "u", Password: "p", Options: "?timeout=1"}
		db, driver, err := openDatabase(cfg)
		if err != nil {
			t.Fatalf("openDatabase(%s) = %v", tc.driver, err)
		}
		if driver != tc.want {
			t.Errorf("openDatabase(%s) driver = %q", tc.driver, driver)
		}
		_ = db.Close()
	}
	// MySQL TLS registration failure.
	if _, _, err := openDatabase(dbConnectionRequest{Driver: "mysql", Host: "h", SSLMode: "require", TLSCAFile: filepath.Join(dir, "missing.pem")}); err == nil || !strings.Contains(err.Error(), "TLS") {
		t.Fatalf("mysql bad TLS file = %v", err)
	}
	if _, _, err := openDatabase(dbConnectionRequest{Driver: "db2"}); err == nil || !strings.Contains(err.Error(), "Db2") {
		t.Fatalf("db2 = %v", err)
	}
	if _, _, err := openDatabase(dbConnectionRequest{Driver: "mongodb"}); err == nil || !strings.Contains(err.Error(), "MongoDB") {
		t.Fatalf("mongodb in openDatabase = %v", err)
	}
	if _, _, err := openDatabase(dbConnectionRequest{Driver: "informix"}); err == nil || !strings.Contains(err.Error(), "unsupported") {
		t.Fatalf("unsupported driver = %v", err)
	}
	// PostgreSQL/MySQL with field-built DSNs exercise TLS file query params / options.
	pgCfg := dbConnectionRequest{Driver: "postgres", Host: "h", Database: "d", User: "u", Password: "p", SSLMode: "verify-full",
		TLSCAFile: "ca.pem", TLSCertFile: "c.pem", TLSKeyFile: "k.pem"}
	if db, _, err := openDatabase(pgCfg); err != nil {
		t.Fatal(err)
	} else {
		_ = db.Close()
	}

	// Mongo raw document helpers.
	if v, err := mongoRawDoc(nil, "fallback"); err != nil || v != "fallback" {
		t.Fatalf("fallback doc = %v %v", v, err)
	}
	if _, err := mongoRawDoc([]byte(`{bad`), nil); err == nil {
		t.Fatal("invalid raw doc must fail")
	}
	if _, err := mongoRawDocuments(nil); err == nil {
		t.Fatal("empty documents must fail")
	}
	if _, err := mongoRawDocuments([]jsonv1.RawMessage{jsonv1.RawMessage(`{bad`)}); err == nil {
		t.Fatal("invalid documents must fail")
	}
	if _, err := mongoRawPipeline(nil); err == nil {
		t.Fatal("empty pipeline must fail")
	}
	if _, err := mongoRawPipeline([]jsonv1.RawMessage{jsonv1.RawMessage(`{bad`)}); err == nil {
		t.Fatal("invalid pipeline must fail")
	}
	docs, err := mongoRawDocuments([]jsonv1.RawMessage{jsonv1.RawMessage(`{"a":1}`)})
	if err != nil || len(docs) != 1 {
		t.Fatalf("documents = %v %v", docs, err)
	}
	pipe, err := mongoRawPipeline([]jsonv1.RawMessage{jsonv1.RawMessage(`{"$match":{"a":1}}`)})
	if err != nil || len(pipe) != 1 {
		t.Fatalf("pipeline = %v %v", pipe, err)
	}

	if !isScramSHA1Unavailable(errors.New("MechanismUnavailable SCRAM-SHA-1 failed")) || isScramSHA1Unavailable(errors.New("SCRAM-SHA-1 only")) || isScramSHA1Unavailable(nil) {
		t.Fatal("isScramSHA1Unavailable results wrong")
	}

	covDatabaseOpenPathsAndLocalSQLitePart2(t, dir)
}

// covDatabaseOpenPathsAndLocalSQLitePart2 continues TestCovDatabaseOpenPathsAndLocalSQLite with the same fixtures.
func covDatabaseOpenPathsAndLocalSQLitePart2(t *testing.T, dir string) {
	t.Helper()
	for _, d := range []string{"mongodb", "mongo", " MONGO "} {
		if !isMongoDriver(d) {
			t.Errorf("isMongoDriver(%q) false", d)
		}
	}
	if isMongoDriver("mysql") {
		t.Fatal("mysql is not mongo")
	}

	// mongoDocToMap / mongoValue with a valid map and an unmarshalable channel.
	if row := mongoDocToMap(bson.M{"a": 1}); row["a"] == nil {
		t.Fatalf("mongoDocToMap valid = %v", row)
	}
	if row := mongoDocToMap(map[string]any{"bad": make(chan int)}); len(row) == 0 || row["value"] == nil {
		t.Fatalf("mongoDocToMap fallback = %v", row)
	}
	if v := mongoValue(42); fmt.Sprint(v) != "42" {
		t.Fatalf("mongoValue = %#v", v)
	}
	if v := mongoValue(make(chan int)); v == nil {
		t.Fatal("mongoValue fallback nil")
	}
	if cols := columnsFromRows([]map[string]any{{"a": 1, "b": 2}, {"b": 3, "c": 4}}); len(cols) != 3 {
		t.Fatalf("columnsFromRows = %v", cols)
	}

	// openMongoDatabase errors before any network dial.
	if _, _, err := openMongoDatabase(context.Background(), dbConnectionRequest{Driver: "mongodb", Options: "%zz"}); err == nil || !strings.Contains(err.Error(), "invalid connection options") {
		t.Fatalf("invalid mongo options = %v", err)
	}
	if _, _, err := openMongoDatabase(context.Background(), dbConnectionRequest{Driver: "mongodb", SSLMode: "require", TLSCAFile: filepath.Join(dir, "missing.pem")}); err == nil || !strings.Contains(err.Error(), "TLS") {
		t.Fatalf("mongo TLS error = %v", err)
	}

	// runMongoQuery validation paths.
	if _, err := runMongoQuery(context.Background(), dbQueryRequest{Query: "not json"}); err == nil {
		t.Fatal("invalid mongo query must fail")
	}
	if _, err := runMongoQuery(context.Background(), dbQueryRequest{Query: `{}`}); err == nil || !strings.Contains(err.Error(), "requires operation") {
		t.Fatalf("missing operation = %v", err)
	}
	if _, err := runMongoQuery(context.Background(), dbQueryRequest{Query: `{"operation":"dropDatabase"}`}); !errors.Is(err, errConfirmMongo) {
		t.Fatalf("strict mongo op = %v", err)
	}
	cases := []struct {
		op          string
		destructive bool
		strict      bool
	}{
		{"insertone", true, false}, {"updatemany", true, true}, {"deletemany", true, true},
		{"dropcollection", true, true}, {"dropdatabase", true, true}, {"runcommand", true, true},
		{"find", false, false}, {"", false, false},
	}
	for _, c := range cases {
		d, s := mongoDestructiveOperation(c.op)
		if d != c.destructive || s != c.strict {
			t.Errorf("mongoDestructiveOperation(%q) = %v,%v", c.op, d, s)
		}
	}

	// Statement helpers and limit rewriting.
	if statementType("  select 1") != "SELECT" || statementType("   ") != "" {
		t.Fatal("statementType wrong")
	}
	for _, q := range []string{"SELECT 1", "WITH x AS (SELECT 1) SELECT * FROM x", "SHOW TABLES", "DESCRIBE t", "EXPLAIN SELECT 1", "PRAGMA table_info(t)"} {
		if !isResultQuery(q) {
			t.Errorf("%q should be result query", q)
		}
	}
	if isResultQuery("INSERT INTO t VALUES (1)") {
		t.Fatal("insert is not result query")
	}
	if got, limited := applyLimit("postgres", "SELECT * FROM t;", 10); !limited || got != "SELECT * FROM t LIMIT 10" {
		t.Fatalf("appended limit = %q %v", got, limited)
	}
	if got, limited := applyLimit("sqlite", "PRAGMA x", 10); limited || got != "PRAGMA x" {
		t.Fatalf("pragma limit = %q %v", got, limited)
	}
	if got, limited := applyLimit("sqlite", "SHOW GLOBAL STATUS", 10); limited || got != "SHOW GLOBAL STATUS" {
		t.Fatalf("show global status = %q %v", got, limited)
	}
	if got, limited := applyLimit("db2", "SELECT 1;", 5); !limited || got != "SELECT 1 FETCH FIRST 5 ROWS ONLY" {
		t.Fatalf("db2 limit = %q %v", got, limited)
	}
	if got, limited := applyLimit("sqlite", "SELECT * FROM t LIMIT 3", 10); limited || got != "SELECT * FROM t LIMIT 3" {
		t.Fatalf("existing limit = %q %v", got, limited)
	}
	if got, err := explainQuery("postgres", "SELECT 1;", false); err != nil || got != "EXPLAIN (FORMAT JSON) SELECT 1" {
		t.Fatalf("pg explain = %q %v", got, err)
	}

	covDatabaseOpenPathsAndLocalSQLitePart3(t)
}

// covDatabaseOpenPathsAndLocalSQLitePart3 continues TestCovDatabaseOpenPathsAndLocalSQLite with the same fixtures.
func covDatabaseOpenPathsAndLocalSQLitePart3(t *testing.T) {
	t.Helper()
	if got, err := explainQuery("mysql", "SELECT 1", false); err != nil || got != "EXPLAIN SELECT 1" {
		t.Fatalf("mysql explain = %q %v", got, err)
	}
	if got, err := explainQuery("sqlserver", "SELECT 1", false); err != nil || got != "EXPLAIN SELECT 1" {
		t.Fatalf("default explain = %q %v", got, err)
	}
	if _, err := explainQuery("mysql", "DELETE FROM t WHERE id=1", true); err == nil {
		t.Fatal("analyze write must fail")
	}
	if got, err := explainQuery("postgres", "WITH x AS (SELECT 1) SELECT * FROM x", true); err != nil || !strings.HasPrefix(got, "EXPLAIN (ANALYZE") {
		t.Fatalf("analyze WITH = %q %v", got, err)
	}

	// Engine knobs and error sanitizing.
	if (dbConnectionRequest{}).poolSize() != defaultPoolSize || (dbConnectionRequest{MaxOpenConns: 99}).poolSize() != maxPoolSize || (dbConnectionRequest{MaxOpenConns: 3}).poolSize() != 3 {
		t.Fatal("poolSize wrong")
	}
	if (dbConnectionRequest{}).connectTimeout() != defaultConnectTimeout || (dbConnectionRequest{ConnectTimeoutMS: 10}).connectTimeout() != time.Second || (dbConnectionRequest{ConnectTimeoutMS: 999999}).connectTimeout() != maxConnectTimeout {
		t.Fatal("connectTimeout wrong")
	}
	if queryTimeout(0) != defaultQueryTimeout || queryTimeout(1500) != 1500*time.Millisecond {
		t.Fatal("queryTimeout wrong")
	}
	if _, err := engineFor("nope"); err == nil {
		t.Fatal("engineFor unknown must fail")
	}
	if got := safeDatabaseError(serverError("safe message")); got != "safe message" {
		t.Fatalf("server error = %q", got)
	}
	if got := safeDatabaseError(confirmationError("confirm me")); got != "confirm me" {
		t.Fatalf("confirmation error = %q", got)
	}
	if got := safeDatabaseError(context.DeadlineExceeded); !strings.Contains(got, "timed out") {
		t.Fatalf("timeout error = %q", got)
	}
	if got := safeDatabaseError(context.Canceled); !strings.Contains(got, "cancelled") {
		t.Fatalf("cancel error = %q", got)
	}
	if got := safeDatabaseError(errors.New("secret dsn")); strings.Contains(got, "secret") {
		t.Fatalf("generic error leaked = %q", got)
	}
	if err := statementError(0, 1, errConfirmSQL); !errors.Is(err, errConfirmSQL) {
		t.Fatalf("single statement error = %v", err)
	}
	if err := statementError(1, 3, serverError("bad sql")); !strings.Contains(err.Error(), "statement 2: bad sql") {
		t.Fatalf("server statement error = %v", err)
	}
	if err := statementError(0, 2, errors.New("boom")); !strings.Contains(err.Error(), "statement 1: boom") {
		t.Fatalf("generic statement error = %v", err)
	}
}

func TestCovMaskSQLAndDestructiveQuery(t *testing.T) {
	inputs := []string{
		"SELECT 'a -- b'; -- comment\nSELECT 1",
		"SELECT /* block */ 1 /* unterminated",
		"SELECT 'it''s', \"quoted \"\"ident\"\"\", `backtick` FROM t",
		"SELECT $$body; DROP TABLE x;$$ FROM t",
		"SELECT $tag$body$tag$ FROM t",
		"SELECT $notatag, 1",
		"SELECT 'a\\'b; DROP TABLE x' FROM t",
	}
	for _, in := range inputs {
		if out := maskSQLNonCode(in, false); len(out) != len(in) {
			t.Fatalf("mask changed length: %q -> %q", in, out)
		}
	}
	masked := maskSQLNonCode("SELECT 'DROP TABLE x', col -- DELETE\nFROM t", false)
	if strings.Contains(masked, "DROP") || strings.Contains(masked, "DELETE") {
		t.Fatalf("mask leaked = %q", masked)
	}
	if masked := maskSQLNonCode("SELECT 'a\\'; DROP TABLE x'", true); strings.Contains(masked, "DROP") {
		t.Fatalf("backslash mask = %q", masked)
	}

	cases := []struct {
		driver, query string
		destructive   bool
		strict        bool
	}{
		{"postgres", "SELECT 1", false, false},
		{"postgres", "DROP TABLE x", true, true},
		{"postgres", "TRUNCATE x", true, true},
		{"postgres", "KILL 1", true, true},
		{"postgres", "CALL proc()", true, true},
		{"postgres", "COPY t TO 'f'", true, true},
		{"postgres", "GRANT ALL ON t TO u", true, true},
		{"postgres", "ALTER TABLE t ADD c INT", true, false},
		{"postgres", "DELETE FROM t WHERE id = 1", true, false},
		{"postgres", "DELETE FROM t", true, true},
		{"postgres", "UPDATE t SET a = 1 WHERE id = 2", true, false},
		{"postgres", "UPDATE t SET a = 1", true, true},
		{"postgres", "WITH x AS (DELETE FROM t) SELECT 1", true, true},
		{"postgres", "SELECT pg_terminate_backend(1)", true, true},
		{"postgres", "-- leading\nDROP TABLE x", true, true},
		{"postgres", "SELECT 'DELETE FROM t'", false, false},
		{"mysql", "SELECT 'a\\'; DROP TABLE x'", false, false},
	}
	for _, c := range cases {
		d, s := destructiveQuery(c.driver, c.query)
		if d != c.destructive || s != c.strict {
			t.Errorf("destructiveQuery(%s, %q) = %v,%v want %v,%v", c.driver, c.query, d, s, c.destructive, c.strict)
		}
	}
}

// ── oracle.go ─────────────────────────────────────────────────────────────

func TestCovOracleHelpersAndValidation(t *testing.T) {
	// DSN variants.
	if got := oracleDSN(dbConnectionRequest{DSN: " oracle://x "}); got != "oracle://x" {
		t.Fatalf("explicit oracle dsn = %q", got)
	}
	u, err := url.Parse(oracleDSN(dbConnectionRequest{}))
	if err != nil || u.Host != "127.0.0.1:1521" {
		t.Fatalf("default oracle dsn = %v %v", u, err)
	}
	u, err = url.Parse(oracleDSN(dbConnectionRequest{Host: "db", Port: 1522, Database: "svc", User: "u", Password: "p",
		Options: "?TIMEOUT=5&bad=%zz", SSLMode: "verify-ca"}))
	if err != nil || u.Host != "db:1522" || u.Path != "/svc" || u.Query().Get("SSL") != "true" || u.Query().Get("PROGRAM") != "adOmnia" {
		t.Fatalf("verify-ca dsn = %s", u.Redacted())
	}
	u, err = url.Parse(oracleDSN(dbConnectionRequest{Host: "db", Database: "svc", Options: "sid=ORCL", SSLMode: "verify-full"}))
	if err != nil || u.Path != "/" || u.Query().Get("SID") != "ORCL" {
		t.Fatalf("sid+verify-full dsn = %s", u.Redacted())
	}

	if !isPLSQL("BEGIN NULL; END;") || !isPLSQL("DECLARE x INT; BEGIN NULL; END;") ||
		!isPLSQL("CREATE OR REPLACE PROCEDURE p AS BEGIN NULL; END;") ||
		!isPLSQL("CREATE EDITIONABLE FUNCTION f RETURN INT IS BEGIN RETURN 1; END;") ||
		!isPLSQL("CREATE TYPE BODY t AS ...") {
		t.Fatal("isPLSQL missed a PL/SQL form")
	}
	if isPLSQL("SELECT 1 FROM dual") || isPLSQL("INSERT INTO t VALUES (1)") {
		t.Fatal("isPLSQL wrongly matched SQL")
	}
	if got := splitOracleScript("SELECT 1 FROM dual; SELECT 2 FROM dual"); len(got) != 2 {
		t.Fatalf("split no trailing = %q", got)
	}
	if got := splitOracleScript("  "); len(got) != 0 {
		t.Fatalf("split blank = %q", got)
	}
	if got := splitOracleScript("SELECT ';' FROM dual;"); len(got) != 1 || got[0] != "SELECT ';' FROM dual" {
		t.Fatalf("split string semicolon = %q", got)
	}
	if got := splitOracleScript("CREATE PROCEDURE p AS BEGIN NULL; END;\n/\nEXEC p"); len(got) != 2 || got[0] != "CREATE PROCEDURE p AS BEGIN NULL; END;" {
		t.Fatalf("split slash = %q", got)
	}

	args, err := oracleBinds("SELECT :a, :B, :a FROM dual", map[string]string{"a": "1", "B": "2"})
	if err != nil || len(args) != 2 {
		t.Fatalf("binds = %v %v", args, err)
	}
	long := strings.Repeat("x", oracleMaxVarchar+1)
	args, err = oracleBinds("INSERT INTO t VALUES (:doc)", map[string]string{"doc": long})
	if err != nil || len(args) != 1 {
		t.Fatalf("clob binds = %v %v", args, err)
	}
	named, ok := args[0].(sql.NamedArg)
	if !ok {
		t.Fatalf("long bind arg type = %T", args[0])
	}
	if _, ok := named.Value.(go_ora.Clob); !ok {
		t.Fatalf("long bind value = %T, want CLOB", named.Value)
	}
	if !oracleReturnsRows("SELECT 1 FROM dual") || !oracleReturnsRows("WITH x AS (SELECT 1) SELECT * FROM x") || oracleReturnsRows("INSERT INTO t VALUES (1)") {
		t.Fatal("oracleReturnsRows wrong")
	}

	// oracleError keeps ORA messages and passes others through.
	ora := network.NewOracleError(942)
	ora.ErrMsg = "ORA-00942: table or view does not exist"
	if err := oracleError(ora); !errors.Is(err, serverError("ORA-00942: table or view does not exist")) {
		t.Fatalf("oracleError = %v", err)
	}
	plain := errors.New("plain")
	if err := oracleError(plain); !errors.Is(err, plain) {
		t.Fatalf("oracleError plain = %v", err)
	}
	if err := oracleError(nil); err != nil {
		t.Fatalf("oracleError nil = %v", err)
	}
	_ = go_ora.Clob{}

	covOracleHelpersAndValidationPart2(t)
}

// covOracleHelpersAndValidationPart2 continues TestCovOracleHelpersAndValidation with the same fixtures.
func covOracleHelpersAndValidationPart2(t *testing.T) {
	t.Helper()

	// runOracleQuery validation before connecting.
	ctx := context.Background()
	if _, err := runOracleQuery(ctx, dbQueryRequest{Analyze: true}); err == nil || !strings.Contains(err.Error(), "use Explain") {
		t.Fatalf("oracle analyze = %v", err)
	}
	if _, err := runOracleQuery(ctx, dbQueryRequest{Query: "  ; "}); err == nil || !strings.Contains(err.Error(), "empty") {
		t.Fatalf("oracle empty = %v", err)
	}
	if _, err := runOracleQuery(ctx, dbQueryRequest{Query: "DELETE FROM t"}); !errors.Is(err, errConfirmSQL) {
		t.Fatalf("oracle strict = %v", err)
	}
	if _, err := runOracleQuery(ctx, dbQueryRequest{Query: "BEGIN NULL; END;"}); !errors.Is(err, errConfirmSQL) {
		t.Fatalf("oracle anonymous block strict = %v", err)
	}
	if _, err := runOracleQuery(ctx, dbQueryRequest{Query: "CREATE PROCEDURE p AS BEGIN NULL; END;", Confirm: true}); err == nil {
		t.Fatal("create procedure with unsupported driver must fail at sqlTarget")
	}
	if _, err := runOracleQuery(ctx, dbQueryRequest{Connection: dbConnectionRequest{Driver: "informix"}, Query: "SELECT 1 FROM dual", Confirm: true}); err == nil {
		t.Fatal("unsupported driver must fail")
	}
}

// ── sqlserver.go ──────────────────────────────────────────────────────────

func TestCovSQLServerHelpersAndValidation(t *testing.T) {
	if got := sqlServerDSN(dbConnectionRequest{DSN: " custom-dsn "}); got != "custom-dsn" {
		t.Fatalf("explicit dsn = %q", got)
	}
	if got := sqlServerDSN(dbConnectionRequest{}); !strings.Contains(got, "127.0.0.1:1433") || !strings.Contains(got, "app+name=adOmnia") {
		t.Fatalf("default dsn = %q", got)
	}
	u, err := url.Parse(sqlServerDSN(dbConnectionRequest{Host: "db", SSLMode: "disable", Database: "d", Options: "?foo=bar"}))
	if err != nil || u.Query().Get("encrypt") != "disable" || u.Query().Get("foo") != "bar" {
		t.Fatalf("disable dsn = %s", u.Redacted())
	}
	cfg := dbConnectionRequest{Host: "db", SSLMode: "verify-full", tlsServerName: "real.db", TLSCAFile: "ca.pem", Options: "bad=%zz"}
	u, err = url.Parse(sqlServerDSN(cfg))
	if err != nil || u.Query().Get("encrypt") != "true" || u.Query().Get("hostNameInCertificate") != "real.db" || u.Query().Get("certificate") != "ca.pem" {
		t.Fatalf("verify-full dsn = %s", u.Redacted())
	}
	if got := splitTSQLBatches("GO\n  go ; \n"); len(got) != 0 {
		t.Fatalf("only GO batches = %q", got)
	}
	rowsBatches := map[string]bool{"SELECT 1": true, "WITH x AS (SELECT 1) SELECT * FROM x": true, "EXEC p": true, "EXECUTE p": true,
		"DECLARE @x INT": true, "SP_HELP": true, "SP_COLUMNS t": true, "INSERT INTO t VALUES (1)": false, "": false}
	for q, want := range rowsBatches {
		if got := tsqlReturnsRows(q); got != want {
			t.Errorf("tsqlReturnsRows(%q) = %v want %v", q, got, want)
		}
	}

	ctx := context.Background()
	if _, err := runSQLServerQuery(ctx, dbQueryRequest{Explain: true, Query: "SELECT 1"}); err == nil || !strings.Contains(err.Error(), "SHOWPLAN_XML") {
		t.Fatalf("sqlserver explain = %v", err)
	}
	if _, err := runSQLServerQuery(ctx, dbQueryRequest{Analyze: true, Query: "SELECT 1"}); err == nil {
		t.Fatal("sqlserver analyze must fail")
	}
	if _, err := runSQLServerQuery(ctx, dbQueryRequest{Query: "DROP TABLE t"}); !errors.Is(err, errConfirmSQL) {
		t.Fatalf("sqlserver strict = %v", err)
	}
	if _, err := runSQLServerQuery(ctx, dbQueryRequest{Query: "GO\n"}); err == nil || !strings.Contains(err.Error(), "empty") {
		t.Fatalf("sqlserver empty = %v", err)
	}
	if _, err := runSQLServerQuery(ctx, dbQueryRequest{Connection: dbConnectionRequest{Driver: "informix"}, Query: "SELECT 1"}); err == nil {
		t.Fatal("sqlserver unsupported driver must fail")
	}
	if db, cleanup, err := sqlTarget(dbQueryRequest{Connection: dbConnectionRequest{Driver: "sqlite", SQLitePath: ":memory:"}}); err != nil {
		t.Fatalf("sqlTarget sqlite = %v", err)
	} else {
		cleanup()
		_ = db
	}
	// sqlTarget prefers the managed handle.
	db, _, _ := openDatabase(dbConnectionRequest{Driver: "sqlite", SQLitePath: ":memory:"})
	defer db.Close()
	if got, cleanup, err := sqlTarget(dbQueryRequest{handle: &connectionHandle{sql: db, driver: "sqlite"}}); err != nil || got != db {
		t.Fatalf("sqlTarget handle = %v %v", got, err)
	} else {
		cleanup()
	}
	if _, _, err := sqlTarget(dbQueryRequest{Connection: dbConnectionRequest{Driver: "nope"}}); err == nil {
		t.Fatal("sqlTarget unknown must fail")
	}

	raw := []byte{0x6F, 0x96, 0x19, 0xFF, 0x8B, 0x86, 0xD0, 0x11, 0xB4, 0x2D, 0x00, 0xC0, 0x4F, 0xC9, 0x64, 0xFF}
	guid, ok := sqlServerGUID(raw)
	if !ok || guid == "" || !strings.Contains(guid, "-") {
		t.Fatalf("sqlServerGUID = %q %v", guid, ok)
	}
	if _, ok := sqlServerGUID([]byte{1, 2, 3}); ok {
		t.Fatal("short guid bytes must fail")
	}
}

// ── cassandra.go ──────────────────────────────────────────────────────────

type covCqlReqError struct{ msg string }

func (e covCqlReqError) Code() int       { return 0x2200 }
func (e covCqlReqError) Message() string { return e.msg }
func (e covCqlReqError) Error() string   { return e.msg }

func TestCovCassandraPureAndValidation(t *testing.T) {
	for _, d := range []string{"cassandra", "CQL", " cql "} {
		if !isCassandraDriver(d) {
			t.Errorf("isCassandraDriver(%q) false", d)
		}
	}
	if isCassandraDriver("postgres") {
		t.Fatal("postgres is not cassandra")
	}
	if (*connectionHandle)(nil).cqlSession() != nil || (&connectionHandle{}).cqlSession() != nil {
		t.Fatal("nil cql session expected")
	}

	// cqlQuery rejects positional markers and missing console variables before touching a session.
	if _, err := cqlQuery(nil, "SELECT * FROM t WHERE k = ?", nil); err == nil || !strings.Contains(safeDatabaseError(err), "positional") {
		t.Fatalf("positional marker = %v", err)
	}
	if _, err := cqlQuery(nil, "SELECT * FROM t WHERE k = :missing", map[string]string{}); err == nil || !strings.Contains(safeDatabaseError(err), ":missing") {
		t.Fatalf("missing bind = %v", err)
	}
}

func TestCovCQLValueCollectionsAndErrors(t *testing.T) {
	uuid, _ := gocql.ParseUUID("6f9619ff-8b86-d011-b42d-00c04fc964ff")
	ip := net.ParseIP("127.0.0.1")
	zero := time.Time{}
	ts := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	ptr := "hello"
	cases := []struct {
		in   any
		want string
	}{
		{nil, "<nil>"},
		{[]byte{0xca, 0xfe}, `\xcafe`},
		{zero, "<nil>"},
		{ts, "2026-01-02T03:04:05Z"},
		{uuid, "6f9619ff-8b86-d011-b42d-00c04fc964ff"},
		{ip, "127.0.0.1"},
		{gocql.Duration{Months: 1, Days: 2, Nanoseconds: 3}, "1mo2d3ns"},
		{int64(maxSafeJSONInt + 1), "9007199254740992"},
		{int64(-maxSafeJSONInt - 1), "-9007199254740992"},
		{int64(42), "42"},
		{&ptr, "hello"},
		{(*string)(nil), "<nil>"},
		{[]string{"a", "b"}, "[a b]"},
		{[2]int{1, 2}, "[1 2]"},
		{map[int]string{1: "a"}, "map[1:a]"},
		{math.NaN(), "NaN"},
		{float64(2.5), "2.5"},
		{true, "true"},
	}
	for _, c := range cases {
		got := fmt.Sprint(cqlValue(c.in))
		if got != c.want {
			t.Errorf("cqlValue(%#v) = %q want %q", c.in, got, c.want)
		}
	}

	// cqlError keeps server messages and maps connectivity errors.
	if err := cqlError(covCqlReqError{msg: "partition key missing"}); !errors.Is(err, serverError("partition key missing")) {
		t.Fatalf("cqlError request = %v", err)
	}
	if err := cqlError(gocql.ErrNoConnections); !strings.Contains(safeDatabaseError(err), "No Cassandra node") {
		t.Fatalf("cqlError no connections = %v", err)
	}
	plain := errors.New("plain cql error")
	if err := cqlError(plain); !errors.Is(err, plain) {
		t.Fatalf("cqlError plain = %v", err)
	}
	if err := cqlError(nil); err != nil {
		t.Fatalf("cqlError nil = %v", err)
	}

	// splitCQL additional cases.
	if got := splitCQL("   "); len(got) != 0 {
		t.Fatalf("blank split = %q", got)
	}
	if got := splitCQL("SELECT 1;\nSELECT 2;"); len(got) != 2 {
		t.Fatalf("two statements = %q", got)
	}
	if got := splitCQL("BEGIN BATCH\nINSERT INTO t (k) VALUES (1);\nUPDATE t SET v = 2 WHERE k = 1;\nAPPLY BATCH"); len(got) != 1 || !strings.HasSuffix(got[0], "APPLY BATCH") {
		t.Fatalf("batch = %q", got)
	}

	// runCassandraQuery validation paths.
	ctx := context.Background()
	if _, err := runCassandraQuery(ctx, dbQueryRequest{Explain: true, Query: "SELECT * FROM t"}); err == nil || !strings.Contains(err.Error(), "no EXPLAIN") {
		t.Fatalf("cql explain = %v", err)
	}
	if _, err := runCassandraQuery(ctx, dbQueryRequest{Analyze: true, Query: "SELECT * FROM t"}); err == nil {
		t.Fatal("cql analyze must fail")
	}
	if _, err := runCassandraQuery(ctx, dbQueryRequest{Query: "  ; "}); err == nil || !strings.Contains(err.Error(), "empty") {
		t.Fatalf("cql empty = %v", err)
	}
	if _, err := runCassandraQuery(ctx, dbQueryRequest{Query: "DROP TABLE t"}); !errors.Is(err, errConfirmSQL) {
		t.Fatalf("cql strict = %v", err)
	}

	// openCassandra fails on malformed options, consistency and TLS before connecting.
	if _, err := openCassandra(dbConnectionRequest{Host: "127.0.0.1", Options: "%zz"}); err == nil || !strings.Contains(err.Error(), "must look like") {
		t.Fatalf("bad cql options = %v", err)
	}
	if _, err := openCassandra(dbConnectionRequest{Host: "127.0.0.1", Options: "consistency=NOPE"}); err == nil {
		t.Fatal("bad consistency must fail")
	}
	if _, err := openCassandra(dbConnectionRequest{Host: "127.0.0.1", SSLMode: "require", TLSCAFile: filepath.Join(t.TempDir(), "missing.pem")}); err == nil || !strings.Contains(err.Error(), "TLS") {
		t.Fatalf("bad cql tls = %v", err)
	}
}
