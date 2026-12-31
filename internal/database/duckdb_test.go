package database

import (
	"context"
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
		{"C:\\data\\analytics.duckdb", false},
		{"relative/path.duckdb", true},
		{"file:///C:/data/x.duckdb", true},
		{"", true},
	}
	// Unix-style absolute paths are only valid on Unix.
	if filepath.IsAbs("/tmp/x") {
		cases = append(cases, struct {
			input   string
			wantErr bool
		}{"/tmp/analytics.duckdb", false})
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
	// :memory: stays as-is
	if dsn := duckdbDSN(":memory:", false); dsn != ":memory:" {
		t.Errorf("expected :memory: DSN, got %s", dsn)
	}
	// Read-only memory
	if dsn := duckdbDSN(":memory:", true); !strings.Contains(dsn, "access_mode=read_only") {
		t.Errorf("expected read-only memory DSN, got %s", dsn)
	}
	// File path becomes a file:// URI
	dsn := duckdbDSN("C:\\data\\analytics.duckdb", false)
	if !strings.HasPrefix(dsn, "file:") {
		t.Errorf("expected file:// URI, got %s", dsn)
	}
	// Read-only file appends access_mode
	dsn = duckdbDSN("C:\\data\\analytics.duckdb", true)
	if !strings.Contains(dsn, "access_mode=read_only") {
		t.Errorf("expected read-only file DSN, got %s", dsn)
	}
}

// TestDuckDBInMemoryQuery runs a real query against an in-memory DuckDB database.
// Skipped when the duckdb driver is not linked (e.g. build tag not set).
func TestDuckDBInMemoryQuery(t *testing.T) {
	db, err := openDuckDB(dbConnectionRequest{Driver: "duckdb", DSN: ":memory:"})
	if err != nil {
		t.Skipf("duckdb driver not available: %v", err)
	}
	defer db.Close()

	ctx := context.Background()
	if err := db.PingContext(ctx); err != nil {
		t.Skipf("duckdb ping failed (driver not linked?): %v", err)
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
