package database

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDuckDBEngineRegistered(t *testing.T) {
	eng, err := engineFor("duckdb")
	if err != nil {
		t.Fatalf("duckdb engine not registered: %v", err)
	}
	if eng.ID != "duckdb" {
		t.Errorf("expected ID duckdb, got %s", eng.ID)
	}
	if eng.Kind != "sql" {
		t.Errorf("expected kind sql, got %s", eng.Kind)
	}
	if eng.Available != duckdbAvailable {
		t.Errorf("Available = %v, want %v (set by the duckdb build tag)", eng.Available, duckdbAvailable)
	}
	if !eng.Capabilities.Transactions {
		t.Error("expected duckdb to support transactions")
	}
	if !eng.Capabilities.Schemas {
		t.Error("expected duckdb to support schemas")
	}
}

func TestDuckDBEngineAlias(t *testing.T) {
	eng, err := engineFor("duck")
	if err != nil {
		t.Fatalf("duck alias not resolved: %v", err)
	}
	if eng.ID != "duckdb" {
		t.Errorf("expected alias to resolve to duckdb, got %s", eng.ID)
	}
}

func TestSanitizeDuckDBPath(t *testing.T) {
	cases := []struct {
		input   string
		wantErr bool
	}{
		{":memory:", false},
		{filepath.Join(t.TempDir(), "analytics.duckdb"), false},
		{"relative/path.duckdb", true},
		{"file:///C:/data/x.duckdb", true},
		{"", true},
	}
	for _, c := range cases {
		_, err := SanitizeDuckDBPath(c.input)
		if (err != nil) != c.wantErr {
			t.Errorf("SanitizeDuckDBPath(%q): wantErr=%v, got err=%v", c.input, c.wantErr, err)
		}
	}
}

func TestDuckDBExtension(t *testing.T) {
	for _, ext := range []string{".duckdb", ".db", ".ddb", ".DUCKDB"} {
		if _, err := duckdbExtension("file" + ext); err != nil {
			t.Errorf("duckdbExtension should accept %s: %v", ext, err)
		}
	}
	if _, err := duckdbExtension("file.txt"); err == nil {
		t.Error("duckdbExtension should reject .txt")
	}
}

func TestDuckDBDSN(t *testing.T) {
	cases := []struct {
		path     string
		readOnly bool
		want     string // empty: refused
	}{
		{":memory:", false, ":memory:"},
		{":memory:", true, ":memory:"}, // DuckDB has no read-only in-memory mode
		{"/my data/x.duckdb", false, "/my data/x.duckdb"},
		{"/my data/x.duckdb", true, "/my data/x.duckdb?access_mode=read_only"},
		{"/C#/x.duckdb", false, "/C#/x.duckdb"},
		{"/C#/x.duckdb", true, ""}, // the driver would drop access_mode and open it writable
		{"/a?b.duckdb", false, ""},
		{"/100% real/x.duckdb", false, ""},
	}
	for _, c := range cases {
		got, err := duckdbDSN(c.path, c.readOnly)
		if got != c.want || (err != nil) != (c.want == "") {
			t.Errorf("duckdbDSN(%q, %v) = %q, %v; want %q", c.path, c.readOnly, got, err, c.want)
		}
	}
}

func TestDuckDBUnavailableIsVisible(t *testing.T) {
	if got := safeDatabaseError(errDuckDBUnavailable); got != errDuckDBUnavailable.Error() {
		t.Errorf("the user sees %q", got)
	}
}

// TestDuckDBInMemoryQuery runs a real query against an in-memory DuckDB database.
// Skipped when the duckdb driver is not linked (e.g. build tag not set).
func TestDuckDBInMemoryQuery(t *testing.T) {
	db, err := openDuckDB(dbConnectionRequest{Driver: "duckdb", DSN: ":memory:"})
	if !duckdbAvailable {
		t.Skip("needs -tags duckdb")
	}
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	ctx := context.Background()
	if err := db.PingContext(ctx); err != nil {
		t.Fatalf("ping: %v", err)
	}

	// Create a table and query it back.
	if _, err := db.ExecContext(ctx, "CREATE TABLE t (id INTEGER, name VARCHAR)"); err != nil {
		t.Fatalf("create table: %v", err)
	}
	if _, err := db.ExecContext(ctx, "INSERT INTO t VALUES (1, 'one'), (2, 'two')"); err != nil {
		t.Fatalf("insert: %v", err)
	}
	rows, err := db.QueryContext(ctx, "SELECT id, name FROM t ORDER BY id")
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	defer rows.Close()
	count := 0
	for rows.Next() {
		count++
	}
	if count != 2 {
		t.Errorf("expected 2 rows, got %d", count)
	}
}

func TestDuckDBExplainQuery(t *testing.T) {
	q, err := explainQuery("duckdb", "SELECT 1", false)
	if err != nil {
		t.Fatalf("explain: %v", err)
	}
	if q != "EXPLAIN SELECT 1" {
		t.Errorf("expected EXPLAIN SELECT 1, got %s", q)
	}
	q, err = explainQuery("duckdb", "SELECT 1", true)
	if err != nil {
		t.Fatalf("explain analyze: %v", err)
	}
	if q != "EXPLAIN ANALYZE SELECT 1" {
		t.Errorf("expected EXPLAIN ANALYZE SELECT 1, got %s", q)
	}
}

func TestDuckDBApplyLimit(t *testing.T) {
	// SELECT gets LIMIT appended
	q, limited := applyLimit("duckdb", "SELECT * FROM t", 100)
	if !limited || q != "SELECT * FROM t LIMIT 100" {
		t.Errorf("expected LIMIT appended, got %q (limited=%v)", q, limited)
	}
	// DESCRIBE and SUMMARIZE are not limited
	for _, stmt := range []string{"DESCRIBE t", "SUMMARIZE t"} {
		q, limited = applyLimit("duckdb", stmt, 100)
		if limited {
			t.Errorf("%s should not get LIMIT, got %q", stmt, q)
		}
	}
}

func TestIsDuckDBDriver(t *testing.T) {
	for _, d := range []string{"duckdb", "DuckDB", " duckdb "} {
		if !isDuckDBDriver(d) {
			t.Errorf("isDuckDBDriver(%q) should be true", d)
		}
	}
	for _, d := range []string{"sqlite", "postgres", "duck"} {
		if isDuckDBDriver(d) {
			t.Errorf("isDuckDBDriver(%q) should be false", d)
		}
	}
}

// TestDuckDBFileLifecycle creates, writes, opens read-only and backs up a real file.
// The space and the quote in the path must survive the DSN and the backup SQL.
func TestDuckDBFileLifecycle(t *testing.T) {
	if !duckdbAvailable {
		t.Skip("needs -tags duckdb")
	}
	dir := filepath.Join(t.TempDir(), "my data")
	path, err := createDuckDBFile(filepath.Join(dir, "it's.duckdb"))
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("created file is not at the requested path: %v", err)
	}
	exec := func(c dbConnectionRequest, query string) error {
		t.Helper()
		db, err := openDuckDB(c)
		if err != nil {
			return err
		}
		defer db.Close()
		_, err = db.Exec(query)
		return err
	}
	conn := dbConnectionRequest{Driver: "duckdb", SQLitePath: path}
	if err := exec(conn, "CREATE TABLE t AS SELECT 42 AS id"); err != nil {
		t.Fatalf("write: %v", err)
	}
	readOnly := conn
	readOnly.ReadOnly = true
	if err := exec(readOnly, "INSERT INTO t VALUES (1)"); err == nil {
		t.Error("a read-only connection accepted a write")
	}
	checkBackup := func(t *testing.T, c dbConnectionRequest, target string) {
		t.Helper()
		backup, err := backupDuckDB(c, target)
		if err != nil {
			t.Fatalf("backup: %v", err)
		}
		db, err := openDuckDB(dbConnectionRequest{Driver: "duckdb", SQLitePath: backup})
		if err != nil {
			t.Fatalf("open backup: %v", err)
		}
		defer db.Close()
		var id int
		if err := db.QueryRow("SELECT id FROM t").Scan(&id); err != nil || id != 42 {
			t.Errorf("backup content: id=%d err=%v", id, err)
		}
	}
	// A live pooled connection keeps the file open while the backup runs.
	for name, c := range map[string]dbConnectionRequest{"writable": conn, "read-only": readOnly} {
		t.Run(name, func(t *testing.T) {
			live, err := openDuckDB(c)
			if err != nil {
				t.Fatal(err)
			}
			defer live.Close()
			if err := live.Ping(); err != nil {
				t.Fatal(err)
			}
			checkBackup(t, c, filepath.Join(dir, name+".duckdb"))
			checkBackup(t, c, filepath.Join(dir, name+"-2.duckdb")) // the first one was detached
		})
	}
}

// TestDuckDBSchemaQueries covers the catalog queries behind the agent schema tool.
func TestDuckDBSchemaQueries(t *testing.T) {
	if !duckdbAvailable {
		t.Skip("needs -tags duckdb")
	}
	ctx := context.Background()
	db, err := openDuckDB(dbConnectionRequest{Driver: "duckdb", DSN: ":memory:"})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("CREATE TABLE users (id INTEGER PRIMARY KEY, name VARCHAR)"); err != nil {
		t.Fatal(err)
	}
	tables, err := listTables(ctx, db, "duckdb", "")
	if err != nil || len(tables) != 1 || tables[0] != "users" {
		t.Errorf("tables = %v, %v", tables, err)
	}
	info, err := loadTableInfo(ctx, db, "duckdb", "", "users")
	if err != nil || len(info.Columns) != 2 || !info.Columns[0].PrimaryKey || info.Columns[1].PrimaryKey {
		t.Errorf("columns = %+v, %v", info.Columns, err)
	}
}

// A DuckDB SELECT reads any local file, so agents must not run queries on it.
func TestDuckDBRefusedForAgents(t *testing.T) {
	eng, err := engineFor("duckdb")
	if err != nil || eng.Capabilities.ReadOnlyTransactions {
		t.Errorf("agents may query DuckDB: %+v, %v", eng.Capabilities, err)
	}
}

// E'\” is a complete string: what follows is code and must not be hidden from the checks.
func TestEscapeStringDoesNotHideStatements(t *testing.T) {
	for _, driver := range []string{"duckdb", "postgres"} {
		query := `SELECT E'\''; DROP TABLE t; SELECT 1 --'`
		if _, strict := destructiveQuery(driver, query); !strict {
			t.Errorf("%s: DROP hidden behind an E string needs no confirmation", driver)
		}
		if err := validateAgentReadQuery(driver, query); err == nil {
			t.Errorf("%s: agent check accepted several statements", driver)
		}
		// Not an escape string: the identifier only ends in e.
		if got := maskSQLNonCode(`SELECT date'\'; DROP`, false); !strings.Contains(got, "DROP") {
			t.Errorf("date'\\' masked too much: %q", got)
		}
	}
}

func TestDuckDBReadOnlyMemory(t *testing.T) {
	if !duckdbAvailable {
		t.Skip("needs -tags duckdb")
	}
	db, err := openDuckDB(dbConnectionRequest{Driver: "duckdb", DSN: ":memory:", ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.Ping(); err != nil {
		t.Errorf("read-only in-memory database does not open: %v", err)
	}
}
