package database

import (
	"context"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
)

// structuresFixture is a SQLite database with an explicit index and a foreign
// key, the objects the Structure dialog lists.
func structuresFixture(t *testing.T) dbConnectionRequest {
	t.Helper()
	path := filepath.Join(t.TempDir(), "structures.db")
	if _, err := createSQLiteFile(path); err != nil {
		t.Fatal(err)
	}
	cfg := dbConnectionRequest{Driver: "sqlite", SQLitePath: path}
	db, err := openSQLite(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, stmt := range []string{
		`CREATE TABLE parents (id INTEGER PRIMARY KEY, code TEXT NOT NULL)`,
		`CREATE TABLE children (id INTEGER PRIMARY KEY, parent_id INTEGER NOT NULL, note TEXT, FOREIGN KEY (parent_id) REFERENCES parents(id))`,
		`CREATE INDEX idx_children_note ON children(note)`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	return cfg
}

// TestTableObjectsHandlerListsIndexesAndForeignKeys reads the Structure dialog
// data against a real SQLite file: the explicit index with its columns and
// definition, and the foreign key with its referenced table and columns.
func TestTableObjectsHandlerListsIndexesAndForeignKeys(t *testing.T) {
	cfg := structuresFixture(t)
	w := serveDatabase(t, http.MethodPost, "/database/table-objects", map[string]any{"connection": cfg, "table": "children"})
	if w.Code != http.StatusOK {
		t.Fatalf("HTTP %d: %s", w.Code, w.Body.String())
	}
	objects := decodeBody[[]tableObject](t, w.Body.String())
	if len(objects) != 2 {
		t.Fatalf("objects = %+v", objects)
	}
	index, foreign := objects[0], objects[1]
	if index.Name != "idx_children_note" || index.Kind != "index" || len(index.Columns) != 1 || index.Columns[0] != "note" ||
		!strings.Contains(index.Definition, "CREATE INDEX") || index.RefTable != "" {
		t.Fatalf("index = %+v", index)
	}
	if foreign.Kind != "foreign" || len(foreign.Columns) != 1 || foreign.Columns[0] != "parent_id" ||
		foreign.RefTable != "parents" || len(foreign.RefColumns) != 1 || foreign.RefColumns[0] != "id" {
		t.Fatalf("foreign key = %+v", foreign)
	}

	// A table whose only index is the primary-key autoindex lists no objects.
	w = serveDatabase(t, http.MethodPost, "/database/table-objects", map[string]any{"connection": cfg, "table": "parents"})
	if w.Code != http.StatusOK {
		t.Fatalf("parents: HTTP %d: %s", w.Code, w.Body.String())
	}
	if objects := decodeBody[[]tableObject](t, w.Body.String()); len(objects) != 0 {
		t.Fatalf("parents objects = %+v", objects)
	}
}

// TestTableObjectsHandlerRefusals walks the request validation of the
// table-objects endpoint: method, JSON, connection preparation, editable
// engine and table presence.
func TestTableObjectsHandlerRefusals(t *testing.T) {
	cfg := structuresFixture(t)
	openSavedConnections(t)

	cases := []struct {
		name   string
		method string
		body   any
		status int
	}{
		{"GET", http.MethodGet, nil, http.StatusMethodNotAllowed},
		{"bad JSON", http.MethodPost, "{", http.StatusBadRequest},
		{"unknown driver", http.MethodPost, map[string]any{"connection": dbConnectionRequest{Driver: "informix"}, "table": "x"}, http.StatusBadRequest},
		{"unknown saved connection", http.MethodPost, map[string]any{"connectionId": "missing", "table": "x"}, http.StatusBadRequest},
		{"missing table", http.MethodPost, map[string]any{"connection": cfg}, http.StatusBadRequest},
		{"unknown table", http.MethodPost, map[string]any{"connection": cfg, "table": "nope"}, http.StatusBadRequest},
		// DuckDB opens (with the driver tag) but is not an editable engine;
		// without the tag the open itself fails. Either way the request is refused.
		{"non editable engine", http.MethodPost, map[string]any{"connection": dbConnectionRequest{Driver: "duckdb", DSN: ":memory:"}, "table": "t"}, http.StatusBadRequest},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if w := serveDatabase(t, c.method, "/database/table-objects", c.body); w.Code != c.status {
				t.Fatalf("HTTP %d, want %d: %s", w.Code, c.status, w.Body.String())
			}
		})
	}
}

// TestCatalogQueryHelpers covers the per-driver catalog queries as pure
// functions: every supported driver has one, anything else gets none.
func TestCatalogQueryHelpers(t *testing.T) {
	contains := func(name, query, want string) {
		t.Helper()
		if query == "" || !strings.Contains(query, want) {
			t.Fatalf("%s query missing %q", name, want)
		}
	}
	for driver, want := range map[string]string{
		"postgres": "pg_index", "mysql": "information_schema.STATISTICS", "sqlite": "sqlite_master",
		"sqlserver": "sys.indexes", "oracle": "all_indexes",
	} {
		contains("uniqueKeyQuery "+driver, uniqueKeyQuery(driver), want)
	}
	for driver, want := range map[string]string{
		"postgres": "pg_attribute", "mysql": "information_schema.COLUMNS", "sqlite": "pragma_table_info",
		"duckdb": "duckdb_columns()", "sqlserver": "INFORMATION_SCHEMA.COLUMNS", "oracle": "all_tab_columns",
	} {
		contains("tableColumnsQuery "+driver, tableColumnsQuery(driver), want)
	}
	for driver, want := range map[string]string{
		"postgres": "pg_constraint", "mysql": "information_schema.TABLE_CONSTRAINTS", "sqlite": "pragma_foreign_key_list",
		"sqlserver": "sys.indexes", "oracle": "all_constraints",
	} {
		contains("tableObjectsQuery "+driver, tableObjectsQuery(driver), want)
	}
	for _, driver := range []string{"duckdb", "informix", "cassandra", ""} {
		if uniqueKeyQuery(driver) != "" || tableColumnsQuery(driver) != "" && driver != "duckdb" || tableObjectsQuery(driver) != "" {
			t.Fatalf("%s must not have catalog queries", driver)
		}
	}

	// A driver without a column query cannot be edited: the error names it.
	db, _, err := openDatabase(dbConnectionRequest{Driver: "sqlite", SQLitePath: ":memory:"})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := loadTableInfo(context.Background(), db, "informix", "", "t"); err == nil || !strings.Contains(err.Error(), "informix") {
		t.Fatalf("loadTableInfo on an unsupported driver = %v", err)
	}
}

// TestTableInfoUniqueKeyFallback verifies the no-primary-key fallback: a unique
// NOT NULL column set makes the table editable, a unique nullable column does
// not, and the reason says why.
func TestTableInfoUniqueKeyFallback(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fallback.db")
	if _, err := createSQLiteFile(path); err != nil {
		t.Fatal(err)
	}
	cfg := dbConnectionRequest{Driver: "sqlite", SQLitePath: path}
	db, err := openSQLite(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`CREATE TABLE tags (label TEXT NOT NULL UNIQUE, note TEXT)`,
		`CREATE TABLE nullable_codes (code TEXT UNIQUE, note TEXT)`,
		`INSERT INTO tags VALUES ('a', 'x')`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	_ = db.Close()

	w := serveDatabase(t, http.MethodPost, "/database/table-info", map[string]any{"connection": cfg, "table": "tags"})
	info := decodeBody[tableInfo](t, w.Body.String())
	if !info.Editable || len(info.PrimaryKey) != 1 || info.PrimaryKey[0] != "label" || info.Reason != "" {
		t.Fatalf("unique NOT NULL fallback = %+v", info)
	}

	w = serveDatabase(t, http.MethodPost, "/database/table-info", map[string]any{"connection": cfg, "table": "nullable_codes"})
	info = decodeBody[tableInfo](t, w.Body.String())
	if info.Editable || !strings.Contains(info.Reason, "unique non-null key") {
		t.Fatalf("unique nullable column must stay read-only: %+v", info)
	}
}

// TestFindUniqueKeyRefusals covers the fallback refusals that need no table: a
// driver without a unique-key query and a database that fails the query.
func TestFindUniqueKeyRefusals(t *testing.T) {
	ctx := context.Background()
	columns := []tableColumn{{Name: "label", Type: "TEXT"}}

	// No query for the driver: the generic no-primary-key explanation.
	if cols, reason := findUniqueKey(ctx, nil, "duckdb", "", "t", columns); cols != nil || !strings.Contains(reason, "no primary key") {
		t.Fatalf("findUniqueKey without query = %v, %q", cols, reason)
	}

	// A database that refuses the query: same explanation, no crash.
	db, _, err := openDatabase(dbConnectionRequest{Driver: "sqlite", SQLitePath: ":memory:"})
	if err != nil {
		t.Fatal(err)
	}
	_ = db.Close() // closed on purpose: every query fails
	if cols, reason := findUniqueKey(ctx, db, "sqlite", "", "t", columns); cols != nil || !strings.Contains(reason, "no primary key") {
		t.Fatalf("findUniqueKey on a closed database = %v, %q", cols, reason)
	}
}

// TestApplyHandlerRefusalsAndExecFailure covers the change-set endpoint
// validation and the failure contract of runChangeSet: a statement the server
// refuses (duplicate key) rolls the whole set back with the server message, and
// a lost connection fails the transaction cleanly.
func TestApplyHandlerRefusalsAndExecFailure(t *testing.T) {
	cfg := editFixture(t)

	if w := serveDatabase(t, http.MethodGet, "/database/apply", nil); w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET apply: HTTP %d", w.Code)
	}
	if w := serveDatabase(t, http.MethodPost, "/database/apply", "{"); w.Code != http.StatusBadRequest {
		t.Fatalf("bad JSON apply: HTTP %d", w.Code)
	}

	// The row is built fine but the server refuses the duplicate key: the error
	// is the server's own message and nothing is written.
	dup := []rowChange{{Op: "insert", Values: map[string]any{"id": 1.0, "name": "Dup", "city": "Rome", "age": 1.0}}}
	w := serveDatabase(t, http.MethodPost, "/database/apply", map[string]any{"connection": cfg, "table": "people", "changes": dup})
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "UNIQUE constraint failed") {
		t.Fatalf("duplicate key: HTTP %d %s", w.Code, w.Body.String())
	}
	w = serveDatabase(t, http.MethodPost, "/database/browse", map[string]any{"connection": cfg, "table": "people", "filters": []columnFilter{{Column: "name", Op: "=", Value: "Dup"}}})
	if res := decodeBody[browseResponse](t, w.Body.String()); len(res.Rows) != 0 {
		t.Fatalf("duplicate row was written: %+v", res.Rows)
	}

	// A connection that drops before the transaction begins fails cleanly.
	db, _, err := openDatabase(cfg)
	if err != nil {
		t.Fatal(err)
	}
	_ = db.Close() // closed on purpose
	if _, err := runChangeSet(context.Background(), db, []builtStatement{{op: "insert", sql: "INSERT INTO people (id) VALUES (99)"}}); err == nil {
		t.Fatal("runChangeSet on a closed database must fail")
	}
}

// TestBuildChangeRefusesInvalidHex verifies the grid-to-driver value contract:
// a \x-prefixed value on a binary column must be valid hex, on both the update
// and the insert path, before anything reaches the server.
func TestBuildChangeRefusesInvalidHex(t *testing.T) {
	info := tableInfo{
		Table:      "files",
		PrimaryKey: []string{"id"},
		Columns: []tableColumn{
			{Name: "id", Type: "INTEGER", PrimaryKey: true},
			{Name: "data", Type: "BLOB", Nullable: true},
		},
	}
	update := rowChange{Op: "update", Key: map[string]any{"id": 1.0}, Values: map[string]any{"data": `\xZZ`}}
	if _, err := buildChange("sqlite", info, update); err == nil || !strings.Contains(err.Error(), "invalid hex") {
		t.Fatalf("update with invalid hex = %v", err)
	}
	insert := rowChange{Op: "insert", Values: map[string]any{"data": `\xZZ`}}
	if _, err := buildChange("sqlite", info, insert); err == nil || !strings.Contains(err.Error(), "invalid hex") {
		t.Fatalf("insert with invalid hex = %v", err)
	}
	// Valid hex is accepted and bound as bytes.
	valid := rowChange{Op: "insert", Values: map[string]any{"data": `\xcafe`}}
	if _, err := buildChange("sqlite", info, valid); err != nil {
		t.Fatalf("valid hex refused: %v", err)
	}
}
