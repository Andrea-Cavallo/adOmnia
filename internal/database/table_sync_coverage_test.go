package database

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"
)

// ── tabledata.go ──────────────────────────────────────────────────────────

func TestCovTableDataQuotingPlaceholdersAndValidation(t *testing.T) {
	for _, d := range []string{"postgres", "mysql", "sqlite", "sqlserver", "oracle"} {
		if tableColumnsQuery(d) == "" {
			t.Errorf("tableColumnsQuery(%s) empty", d)
		}
	}
	if tableColumnsQuery("informix") != "" {
		t.Fatal("unknown driver query must be empty")
	}
	idents := []struct {
		driver, in, want string
	}{
		{"mysql", "a`b", "`a``b`"},
		{"sqlserver", "a]b", "[a]]b]"},
		{"postgres", `a"b`, `"a""b"`},
	}
	for _, c := range idents {
		if got := quoteSQLIdent(c.driver, c.in); got != c.want {
			t.Errorf("quoteSQLIdent(%s,%q) = %q want %q", c.driver, c.in, got, c.want)
		}
	}
	if got := qualifiedTable("sqlite", "main", "t"); got != `"t"` {
		t.Fatalf("sqlite qualified = %q", got)
	}
	if got := qualifiedTable("mysql", "db", "t"); got != "`t`" {
		t.Fatalf("mysql qualified = %q", got)
	}
	if got := qualifiedTable("postgres", "public", "t"); got != `"public"."t"` {
		t.Fatalf("postgres qualified = %q", got)
	}
	if qualifiedTable("postgres", "", "t") != `"t"` {
		t.Fatalf("no schema qualified = %q", qualifiedTable("postgres", "", "t"))
	}
	placeholders := map[string]string{"postgres": "$3", "sqlserver": "@p3", "oracle": ":3", "sqlite": "?", "mysql": "?"}
	for d, want := range placeholders {
		if got := placeholder(d, 3); got != want {
			t.Errorf("placeholder(%s,3) = %q want %q", d, got, want)
		}
	}

	// sqlValue conversions.
	colInt := tableColumn{Name: "id", Type: "INTEGER"}
	colBin := tableColumn{Name: "bin", Type: "BLOB"}
	colDate := tableColumn{Name: "at", Type: "DATETIME"}
	colText := tableColumn{Name: "name", Type: "TEXT"}
	if v, err := sqlValue("sqlite", colInt, float64(3)); err != nil || v != int64(3) {
		t.Fatalf("float int value = %#v %v", v, err)
	}
	if v, err := sqlValue("sqlite", colInt, 3.5); err != nil || v != 3.5 {
		t.Fatalf("float value = %#v %v", v, err)
	}
	if v, err := sqlValue("postgres", colInt, nil); err != nil || v != nil {
		t.Fatalf("postgres nil = %#v %v", v, err)
	}
	if v, err := sqlValue("postgres", colInt, int64(7)); err != nil || v != "7" {
		t.Fatalf("postgres int = %#v %v", v, err)
	}
	if v, err := sqlValue("sqlite", colBin, `\xcafe`); err != nil || string(v.([]byte)) != "\xca\xfe" {
		t.Fatalf("hex blob = %#v %v", v, err)
	}
	if _, err := sqlValue("sqlite", colBin, `\xzz`); err == nil || !strings.Contains(err.Error(), "invalid hex") {
		t.Fatalf("bad hex error = %v", err)
	}
	if v, err := sqlValue("sqlite", colText, `\xzz`); err != nil || v != `\xzz` {
		t.Fatalf("non-binary hex-like text = %#v %v", v, err)
	}
	if v, err := sqlValue("mysql", colDate, "2026-01-02T03:04:05Z"); err != nil {
		t.Fatalf("mysql date = %v", err)
	} else if _, ok := v.(time.Time); !ok {
		t.Fatalf("mysql date type = %T", v)
	}
	if v, err := sqlValue("postgres", colDate, "2026-01-02T03:04:05Z"); err != nil || v != "2026-01-02T03:04:05Z" {
		t.Fatalf("pg date is text = %#v %v", v, err)
	}
	if v, err := sqlValue("sqlite", colDate, "2026-01-02T03:04:05Z"); err != nil || v != "2026-01-02T03:04:05Z" {
		t.Fatalf("sqlite date = %#v %v", v, err)
	}
	if v, err := sqlValue("mysql", colDate, "not a date"); err != nil || v != "not a date" {
		t.Fatalf("invalid date falls back to string = %#v %v", v, err)
	}
	if got := bind("postgres", tableColumn{Name: "a", Type: "uuid"}, 2); got != "$2::text::uuid" {
		t.Fatalf("postgres bind = %q", got)
	}
	if got := bind("sqlite", colInt, 2); got != "?" {
		t.Fatalf("sqlite bind = %q", got)
	}

	// comparableForConflict.
	if !comparableForConflict("postgres", tableColumn{Type: "varchar"}) {
		t.Fatal("varchar is comparable")
	}

	covTableDataQuotingPlaceholdersAndValidationPart2(t)
}

// covTableDataQuotingPlaceholdersAndValidationPart2 continues TestCovTableDataQuotingPlaceholdersAndValidation with the same fixtures.
func covTableDataQuotingPlaceholdersAndValidationPart2(t *testing.T) {
	t.Helper()
	for _, bad := range []string{"FLOAT", "double precision", "REAL", "datetime", "BLOB", "CLOB", "binary", "bytea", "image", "jsonb", "xml", "lob", "geometry", "money"} {
		if comparableForConflict("postgres", tableColumn{Type: bad}) {
			t.Errorf("type %q should not be comparable", bad)
		}
	}
	if comparableForConflict("sqlserver", tableColumn{Type: "text"}) {
		t.Fatal("sqlserver text is not comparable")
	}
	if !comparableForConflict("sqlserver", tableColumn{Type: "varchar"}) {
		t.Fatal("sqlserver varchar is comparable")
	}

	info := tableInfo{Table: "people", PrimaryKey: []string{"id"}, Columns: []tableColumn{
		{Name: "id", Type: "INTEGER", PrimaryKey: true},
		{Name: "name", Type: "TEXT"},
		{Name: "city", Type: "TEXT", Nullable: true},
		{Name: "bin", Type: "BLOB", Nullable: true},
	}}
	// Successful update with original values (including NULL and skipped columns).
	st, err := buildChange("sqlite", info, rowChange{Op: "update", Key: map[string]any{"id": 1.0},
		Original: map[string]any{"name": "Ada", "city": nil, "bin": `\xcafe`, "missing": "x", "id": 1.0},
		Values:   map[string]any{"name": "Ada L", "city": nil}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(st.sql, `UPDATE "people" SET "city" = ?, "name" = ? WHERE "id" = ? AND "city" IS NULL AND "name" = ?`) {
		t.Fatalf("update sql = %q", st.sql)
	}
	if len(st.args) != 4 || !strings.Contains(st.display, `WHERE "id" = 1 AND "city" IS NULL AND "name" = 'Ada'`) {
		t.Fatalf("update args/display = %v / %q", st.args, st.display)
	}
	// Delete.
	st, err = buildChange("sqlite", info, rowChange{Op: "delete", Key: map[string]any{"id": 2.0}})
	if err != nil || st.sql != `DELETE FROM "people" WHERE "id" = ?` {
		t.Fatalf("delete = %+v %v", st, err)
	}
	// Insert with values, default values sqlite/mysql.
	st, err = buildChange("sqlite", info, rowChange{Op: "insert", Values: map[string]any{"name": "Bob", "id": 3.0}})
	if err != nil || !strings.Contains(st.sql, `INSERT INTO "people" ("id", "name") VALUES (?, ?)`) {
		t.Fatalf("insert = %+v %v", st, err)
	}
	st, err = buildChange("sqlite", info, rowChange{Op: "insert"})
	if err != nil || st.sql != `INSERT INTO "people" DEFAULT VALUES` {
		t.Fatalf("default insert = %+v %v", st, err)
	}
	st, err = buildChange("mysql", info, rowChange{Op: "insert"})
	if err != nil || st.sql != "INSERT INTO `people` () VALUES ()" {
		t.Fatalf("mysql default insert = %+v %v", st, err)
	}

	errorCases := []struct {
		name string
		ch   rowChange
		want string
	}{
		{"update without values", rowChange{Op: "update", Key: map[string]any{"id": 1}}, "without values"},
		{"missing primary key", rowChange{Op: "delete"}, "primary key column id is missing"},
		{"nil primary key", rowChange{Op: "delete", Key: map[string]any{"id": nil}}, "primary key column id is missing"},
		{"unknown update column", rowChange{Op: "update", Key: map[string]any{"id": 1}, Values: map[string]any{"nope": "x"}}, "does not exist"},
		{"null not nullable", rowChange{Op: "insert", Values: map[string]any{"name": nil}}, "cannot be NULL"},
		{"unknown op", rowChange{Op: "upsert"}, "unknown change"},
		{"bad hex in key", rowChange{Op: "delete", Key: map[string]any{"bin": `\xzz`}}, "invalid hex"},
		{"bad hex in original", rowChange{Op: "update", Key: map[string]any{"id": 1}, Original: map[string]any{"bin": `\xzz`}, Values: map[string]any{"name": "x"}}, "invalid hex"},
		{"unknown column in original and insert", rowChange{Op: "insert", Values: map[string]any{"nope": 1}}, "does not exist"},
	}
	for _, c := range errorCases {
		// For the bad hex in key/original cases, PK has no bin; build a PK on bin.
		i := info
		if c.name == "bad hex in key" {
			i = tableInfo{Table: "people", PrimaryKey: []string{"bin"}, Columns: info.Columns}
		}
		if c.name == "bad hex in original" {
			cols := append([]tableColumn(nil), info.Columns...)
			for j := range cols {
				if cols[j].Name == "bin" {
					cols[j].Type = "RAW"
				}
			}
			i = tableInfo{Table: "people", PrimaryKey: info.PrimaryKey, Columns: cols}
		}
		if _, err := buildChange("sqlite", i, c.ch); err == nil {
			t.Errorf("%s: expected error", c.name)
		} else if c.want != "" && !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %q lacks %q", c.name, err.Error(), c.want)
		}
	}
	// checkValue direct.
	if _, err := checkValue(info, "nope", 1); err == nil {
		t.Fatal("unknown column must fail")
	}
	if _, err := checkValue(info, "name", nil); err == nil {
		t.Fatal("NULL on NOT NULL must fail")
	}
	if _, err := checkValue(info, "city", nil); err != nil {
		t.Fatalf("NULL on nullable = %v", err)
	}
	if sqlLiteral(nil) != "NULL" || sqlLiteral("a'b") != "'a''b'" || sqlLiteral(true) != "TRUE" || sqlLiteral(false) != "FALSE" || sqlLiteral(7) != "7" {
		t.Fatal("sqlLiteral wrong")
	}

	// splitSchemaTable.
	if s, tb := splitSchemaTable("sqlserver", "", "dbo.orders"); s != "dbo" || tb != "orders" {
		t.Fatalf("sqlserver split = %q %q", s, tb)
	}
	if s, tb := splitSchemaTable("oracle", "", "HR.EMP"); s != "HR" || tb != "EMP" {
		t.Fatalf("oracle split = %q %q", s, tb)
	}

	covTableDataQuotingPlaceholdersAndValidationPart3(t)
}

// covTableDataQuotingPlaceholdersAndValidationPart3 continues TestCovTableDataQuotingPlaceholdersAndValidation with the same fixtures.
func covTableDataQuotingPlaceholdersAndValidationPart3(t *testing.T) {
	t.Helper()
	if s, tb := splitSchemaTable("sqlite", "", "main.people"); s != "" || tb != "main.people" {
		t.Fatalf("sqlite split = %q %q", s, tb)
	}
	if s, tb := splitSchemaTable("sqlserver", "app", "dbo.orders"); s != "app" || tb != "dbo.orders" {
		t.Fatalf("explicit schema split = %q %q", s, tb)
	}
	if s, tb := splitSchemaTable("sqlserver", "", "orders"); s != "" || tb != "orders" {
		t.Fatalf("no dot split = %q %q", s, tb)
	}

	// loadTableInfo errors.
	db, err := openSQLite(dbConnectionRequest{Driver: "sqlite", SQLitePath: ":memory:"})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := loadTableInfo(context.Background(), db, "informix", "", "t"); err == nil {
		t.Fatal("unsupported driver table info must fail")
	}
	if _, err := loadTableInfo(context.Background(), db, "sqlite", "", "missing"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("missing table info = %v", err)
	}

	// sqlDB handle with nil sql and unsupported connection.
	if _, _, _, err := sqlDB(dbQueryRequest{handle: &connectionHandle{driver: "mongodb"}}); err == nil || !strings.Contains(err.Error(), "not available") {
		t.Fatalf("sqlDB handle nil sql = %v", err)
	}
	managed, err := openSQLite(dbConnectionRequest{Driver: "sqlite", SQLitePath: ":memory:"})
	if err != nil {
		t.Fatal(err)
	}
	defer managed.Close()
	if got, drv, cleanup, err := sqlDB(dbQueryRequest{handle: &connectionHandle{sql: managed, driver: "sqlite"}}); err != nil || got != managed || drv != "sqlite" {
		t.Fatalf("sqlDB handle = %v %q %v", got, drv, err)
	} else {
		cleanup()
	}
	if _, _, _, err := sqlDB(dbQueryRequest{Connection: dbConnectionRequest{Driver: "nope"}}); err == nil {
		t.Fatal("sqlDB unknown driver must fail")
	}
}

func TestCovTableDataHandlersAndChangeSetConflicts(t *testing.T) {
	cfg := editFixture(t)
	dir := t.TempDir()
	// decodePost method and JSON failures on table-info.
	if w := serveDatabase(t, http.MethodGet, "/database/table-info", nil); w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("table-info GET = %d", w.Code)
	}
	if w := serveDatabase(t, http.MethodPost, "/database/table-info", "{"); w.Code != http.StatusBadRequest {
		t.Fatalf("table-info bad json = %d", w.Code)
	}
	if w := serveDatabase(t, http.MethodPost, "/database/table-info", map[string]any{"connection": cfg}); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "table is required") {
		t.Fatalf("table-info missing table = %d %s", w.Code, w.Body.String())
	}
	if w := serveDatabase(t, http.MethodPost, "/database/table-info", map[string]any{"connection": dbConnectionRequest{Driver: "mongodb"}, "table": "t"}); w.Code != http.StatusBadRequest {
		t.Fatalf("table-info unsupported driver = %d %s", w.Code, w.Body.String())
	}
	if w := serveDatabase(t, http.MethodPost, "/database/table-info", map[string]any{"connection": cfg, "table": "missing"}); w.Code != http.StatusBadRequest {
		t.Fatalf("table-info missing table db = %d", w.Code)
	}
	// Apply handler validation.
	if w := serveDatabase(t, http.MethodPost, "/database/apply", map[string]any{"connection": cfg, "table": "people"}); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "1 to 5000") {
		t.Fatalf("apply no changes = %d %s", w.Code, w.Body.String())
	}
	if w := serveDatabase(t, http.MethodPost, "/database/apply", map[string]any{"connection": cfg, "table": "people", "changes": []rowChange{{Op: "bogus"}}}); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "change 1") {
		t.Fatalf("apply invalid op = %d %s", w.Code, w.Body.String())
	}
	if w := serveDatabase(t, http.MethodPost, "/database/apply", map[string]any{"connection": cfg, "table": "logs", "changes": []rowChange{{Op: "insert", Values: map[string]any{"msg": "a"}}}}); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "no primary key") {
		t.Fatalf("apply non-editable table = %d %s", w.Code, w.Body.String())
	}
	if w := serveDatabase(t, http.MethodPost, "/database/apply", map[string]any{"connection": cfg, "table": "people", "changes": []rowChange{{Op: "delete", Key: map[string]any{"id": 99.0}}}}); w.Code != http.StatusConflict {
		t.Fatalf("apply zero-row delete = %d %s", w.Code, w.Body.String())
	}

	// runChangeSet direct: ambiguous key and SQL error and success.
	db, _, err := openDatabase(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE dup (id INTEGER, v TEXT); INSERT INTO dup VALUES (1, 'a'), (1, 'b'); CREATE TABLE nn (id INTEGER PRIMARY KEY, v TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := runChangeSet(ctx, db, []builtStatement{{op: "update", sql: `UPDATE "dup" SET "v" = ? WHERE "id" = ?`, args: []any{"c", 1}}}); err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatalf("ambiguous update = %v", err)
	}
	if _, err := runChangeSet(ctx, db, []builtStatement{{op: "delete", sql: `DELETE FROM "dup" WHERE "id" = ?`, args: []any{99}}}); err == nil || !strings.Contains(err.Error(), "changed or was deleted") {
		t.Fatalf("zero row delete = %v", err)
	}
	if _, err := runChangeSet(ctx, db, []builtStatement{{op: "insert", sql: `INSERT INTO "missing" VALUES (?)`, args: []any{1}}}); err == nil || !strings.Contains(safeDatabaseError(err), "change 1") {
		t.Fatalf("failing change = %v", err)
	}
	if _, err := runChangeSet(ctx, db, []builtStatement{{op: "insert", sql: `INSERT INTO "nn" VALUES (?, ?)`, args: []any{1, nil}}}); err == nil {
		t.Fatal("NOT NULL failure expected")
	}
	// Successful insert gets commit.
	n, err := runChangeSet(ctx, db, []builtStatement{{op: "insert", sql: `INSERT INTO "nn" VALUES (?, ?)`, args: []any{1, "ok"}}})
	if err != nil || n != 1 {
		t.Fatalf("successful change = %d %v", n, err)
	}
	// withTable timeout path through table-info with TimeoutMS.
	w := serveDatabase(t, http.MethodPost, "/database/table-info", map[string]any{"connection": cfg, "table": "people", "timeoutMs": 5000})
	if w.Code != http.StatusOK {
		t.Fatalf("table-info timeout field = %d %s", w.Code, w.Body.String())
	}
	// Read-only apply refused via API.
	ro := cfg
	ro.ReadOnly = true
	w = serveDatabase(t, http.MethodPost, "/database/apply", map[string]any{"connection": ro, "table": "people", "changes": []rowChange{{Op: "delete", Key: map[string]any{"id": 1.0}}}})
	if w.Code != http.StatusForbidden {
		t.Fatalf("apply read-only = %d", w.Code)
	}
	_ = dir
}

// ── tablebrowse.go ────────────────────────────────────────────────────────

func TestCovBrowseFiltersPagingSearchAndErrors(t *testing.T) {
	if got := likePattern("%", "a%b_c!d", "%"); got != "%a!%b!_c!!d%" {
		t.Fatalf("likePattern = %q", got)
	}
	col := tableColumn{Name: "name", Type: "TEXT"}
	var marked []any
	mark := func(_ tableColumn, v any) (string, error) {
		marked = append(marked, v)
		return "?", nil
	}
	filterCases := []struct {
		f    columnFilter
		want string
	}{
		{columnFilter{Op: "null"}, `"name" IS NULL`},
		{columnFilter{Op: "notnull"}, `"name" IS NOT NULL`},
		{columnFilter{Op: "contains", Value: "x"}, `LOWER(CAST("name" AS TEXT)) LIKE LOWER(?) ESCAPE '!'`},
		{columnFilter{Op: "starts", Value: "x"}, `LOWER(CAST("name" AS TEXT)) LIKE LOWER(?) ESCAPE '!'`},
		{columnFilter{Op: "ends", Value: "x"}, `LOWER(CAST("name" AS TEXT)) LIKE LOWER(?) ESCAPE '!'`},
		{columnFilter{Op: "=", Value: 1}, `"name" = ?`},
		{columnFilter{Op: "!=", Value: 1}, `"name" <> ?`},
		{columnFilter{Op: "<", Value: 1}, `"name" < ?`},
		{columnFilter{Op: "<=", Value: 1}, `"name" <= ?`},
		{columnFilter{Op: ">", Value: 1}, `"name" > ?`},
		{columnFilter{Op: ">=", Value: 1}, `"name" >= ?`},
		{columnFilter{Op: "between", Value: 1, Value2: 2}, `"name" BETWEEN ? AND ?`},
		{columnFilter{Op: "in", Values: []any{1, 2}}, `"name" IN (?, ?)`},
	}
	for _, c := range filterCases {
		got, err := filterSQL("sqlite", col, c.f, mark)
		if err != nil || got != c.want {
			t.Errorf("filterSQL(%+v) = %q %v want %q", c.f, got, err, c.want)
		}
	}
	if _, err := filterSQL("sqlite", col, columnFilter{Op: "="}, mark); err == nil {
		t.Fatal("nil value must fail")
	}
	if _, err := filterSQL("sqlite", col, columnFilter{Op: "in"}, mark); err == nil {
		t.Fatal("empty IN must fail")
	}
	if _, err := filterSQL("sqlite", col, columnFilter{Op: "in", Values: make([]any, 1001)}, mark); err == nil {
		t.Fatal("IN > 1000 must fail")
	}
	if _, err := filterSQL("sqlite", col, columnFilter{Op: "bogus"}, mark); err == nil {
		t.Fatal("unknown operator must fail")
	}
	failing := func(tableColumn, any) (string, error) { return "", errors.New("mark failed") }
	if _, err := filterSQL("sqlite", col, columnFilter{Op: "between", Value: 1, Value2: 2}, failing); err == nil {
		t.Fatal("between mark error must propagate")
	}
	if _, err := filterSQL("sqlite", col, columnFilter{Op: "contains", Value: "x"}, failing); err == nil {
		t.Fatal("text mark error must propagate")
	}
	if _, err := filterSQL("sqlite", col, columnFilter{Op: "=", Value: 1}, failing); err == nil {
		t.Fatal("mark error must propagate")
	}

	textExprs := map[string]string{"postgres": `"a"::text`, "mysql": `CAST("a" AS CHAR)`, "sqlserver": `CAST("a" AS NVARCHAR(4000))`, "oracle": `TO_CHAR("a")`, "sqlite": `CAST("a" AS TEXT)`}
	for d, want := range textExprs {
		if got := textExpr(d, `"a"`); got != want {
			t.Errorf("textExpr(%s) = %q want %q", d, got, want)
		}
	}
	if got := pageSQL("sqlserver", "", 10, 5); got != " ORDER BY (SELECT NULL) OFFSET 5 ROWS FETCH NEXT 10 ROWS ONLY" {
		t.Fatalf("sqlserver page no order = %q", got)
	}
	if got := pageSQL("sqlserver", " ORDER BY x", 10, 5); got != " ORDER BY x OFFSET 5 ROWS FETCH NEXT 10 ROWS ONLY" {
		t.Fatalf("sqlserver page = %q", got)
	}
	if got := pageSQL("oracle", " ORDER BY x", 10, 5); got != " ORDER BY x OFFSET 5 ROWS FETCH NEXT 10 ROWS ONLY" {
		t.Fatalf("oracle page = %q", got)
	}
	if got := pageSQL("sqlite", " ORDER BY x", 10, 5); got != " ORDER BY x LIMIT 10 OFFSET 5" {
		t.Fatalf("default page = %q", got)
	}

	info := tableInfo{Table: "people", Columns: []tableColumn{
		{Name: "id", Type: "INTEGER", PrimaryKey: true}, {Name: "name", Type: "TEXT"}, {Name: "city", Type: "TEXT"},
	}}
	if _, err := browsePredicate("sqlite", info, []columnFilter{{Column: "id", Op: "null"}}, "", mark, 9); err == nil {
		t.Fatal("depth > 8 must fail")
	}
	tooMany := make([]columnFilter, 101)
	for i := range tooMany {
		tooMany[i] = columnFilter{Column: "id", Op: "null"}
	}
	if _, err := browsePredicate("sqlite", info, tooMany, "", mark, 0); err == nil {
		t.Fatal("> 100 filters must fail")
	}
	if _, err := browsePredicate("sqlite", info, []columnFilter{{Column: "id", Op: "null"}}, "xor", mark, 0); err == nil {
		t.Fatal("invalid match must fail")
	}
	if _, err := browsePredicate("sqlite", info, []columnFilter{{Filters: []columnFilter{}}}, "", mark, 0); err == nil {
		t.Fatal("empty group must fail")
	}
	if _, err := browsePredicate("sqlite", info, []columnFilter{{Column: "nope", Op: "null"}}, "", mark, 0); err == nil {
		t.Fatal("unknown column must fail")
	}
	pred, err := browsePredicate("sqlite", info, []columnFilter{{Column: "id", Op: "null"}}, "OR", mark, 0)
	if err != nil || pred != `"id" IS NULL` {
		t.Fatalf("simple OR predicate = %q %v", pred, err)
	}
	// Nested recursion error propagates.
	nested := []columnFilter{{Filters: []columnFilter{{Filters: []columnFilter{{Column: "nope", Op: "null"}}}}}}
	if _, err := browsePredicate("sqlite", info, nested, "", mark, 0); err == nil {
		t.Fatal("nested unknown column must fail")
	}
	stmt, err := buildBrowse("sqlite", info, browseRequest{Limit: 10, Offset: 2, Sort: []columnSort{{Column: "name"}, {Column: "id", Desc: true}}}, mark)
	if err != nil || stmt != `SELECT * FROM "people" ORDER BY "name" ASC, "id" DESC LIMIT 10 OFFSET 2` {
		t.Fatalf("browse = %q %v", stmt, err)
	}
	if _, err := buildBrowse("sqlite", info, browseRequest{Sort: []columnSort{{Column: "nope"}}}, mark); err == nil {
		t.Fatal("unknown sort column must fail")
	}
	if stmt, err := buildBrowse("sqlite", info, browseRequest{Limit: 5}, mark); err != nil || stmt != `SELECT * FROM "people" LIMIT 5 OFFSET 0` {
		t.Fatalf("browse no filters = %q %v", stmt, err)
	}

	searchable := map[tableColumn]bool{
		{Type: "varchar(10)"}: true, {Type: "TEXT"}: true, {Type: "clob"}: true, {Type: "uuid"}: true,
		{Type: "uniqueidentifier"}: true, {Type: "citext"}: true, {Type: "enum"}: true,
		{Type: "integer"}: false, {Type: "blob"}: false,
	}
	for c, want := range searchable {
		if got := searchableColumn("postgres", c); got != want {
			t.Errorf("searchableColumn(%q) = %v want %v", c.Type, got, want)
		}
	}
	if searchableColumn("sqlserver", tableColumn{Type: "text"}) || searchableColumn("sqlserver", tableColumn{Type: "ntext"}) {
		t.Fatal("sqlserver text/ntext must not be searched")
	}

	covBrowseFiltersPagingSearchAndErrorsPart2(t)
}

// covBrowseFiltersPagingSearchAndErrorsPart2 continues TestCovBrowseFiltersPagingSearchAndErrors with the same fixtures.
func covBrowseFiltersPagingSearchAndErrorsPart2(t *testing.T) {
	t.Helper()

	// Search handler validation.
	cfg := editFixture(t)
	if w := serveDatabase(t, http.MethodPost, "/database/search", map[string]any{"connection": cfg, "tables": []string{"people"}, "term": "a"}); w.Code != http.StatusBadRequest {
		t.Fatalf("short term = %d", w.Code)
	}
	if w := serveDatabase(t, http.MethodPost, "/database/search", map[string]any{"connection": cfg, "term": "abc"}); w.Code != http.StatusBadRequest {
		t.Fatalf("no tables = %d", w.Code)
	}
	if w := serveDatabase(t, http.MethodPost, "/database/search", map[string]any{"connection": cfg, "term": "abc", "tables": make([]string, maxSearchTables+1)}); w.Code != http.StatusBadRequest {
		t.Fatalf("too many tables = %d", w.Code)
	}
	if w := serveDatabase(t, http.MethodPost, "/database/search", map[string]any{"connection": dbConnectionRequest{Driver: "mongodb"}, "term": "abc", "tables": []string{"t"}}); w.Code != http.StatusBadRequest {
		t.Fatalf("search unsupported driver = %d", w.Code)
	}
	if w := serveDatabase(t, http.MethodPost, "/database/search", map[string]any{"connection": cfg, "term": "ad", "tables": []string{"people"}}); w.Code != http.StatusOK {
		t.Fatalf("search happy = %d %s", w.Code, w.Body.String())
	}
	if w := serveDatabase(t, http.MethodPost, "/database/search", "{"); w.Code != http.StatusBadRequest {
		t.Fatalf("search bad json = %d", w.Code)
	}

	// searchTables: missing table skipped, no text columns ignored, limited results.
	db, _, err := openDatabase(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE nums (id INTEGER PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	res := searchTables(ctx, db, "sqlite", searchRequest{Tables: []string{"people", "nums", "missing"}, Term: "a", PerTable: 1})
	if len(res.Matches) != 1 || res.Matches[0].Table != "people" || !res.Matches[0].Limited || len(res.Skipped) != 1 || res.Searched != 3 {
		t.Fatalf("searchTables = %+v", res)
	}
	deadline, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	if res := searchTables(deadline, db, "sqlite", searchRequest{Tables: []string{"people"}, Term: "a"}); !res.TimedOut || res.Searched != 0 {
		t.Fatalf("timed out search = %+v", res)
	}
	canceled, cancel2 := context.WithCancel(context.Background())
	cancel2()
	if res := searchTables(canceled, db, "sqlite", searchRequest{Tables: []string{"people"}, Term: "a"}); res.TimedOut || res.Searched != 0 {
		t.Fatalf("cancelled search = %+v", res)
	}

	// Browse handler limit clamp/negative offset and error paths.
	w := serveDatabase(t, http.MethodPost, "/database/browse", map[string]any{"connection": cfg, "table": "people", "limit": -5, "offset": -3})
	if w.Code != http.StatusOK {
		t.Fatalf("browse clamp = %d %s", w.Code, w.Body.String())
	}
	w = serveDatabase(t, http.MethodPost, "/database/browse", map[string]any{"connection": cfg, "table": "people", "filters": []columnFilter{{Column: "name", Op: "bogus"}}})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("browse bad op = %d", w.Code)
	}
	w = serveDatabase(t, http.MethodPost, "/database/browse", map[string]any{"connection": cfg, "table": "people", "sort": []columnSort{{Column: "nope"}}})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("browse bad sort = %d", w.Code)
	}
	w = serveDatabase(t, http.MethodPost, "/database/browse", map[string]any{"connection": cfg, "table": "people", "filters": []columnFilter{{Column: "age", Op: "="}}})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("browse missing filter value = %d", w.Code)
	}
	w = serveDatabase(t, http.MethodPost, "/database/browse", "{")
	if w.Code != http.StatusBadRequest {
		t.Fatalf("browse bad json = %d", w.Code)
	}
}

// ── sync_diff.go ──────────────────────────────────────────────────────────

func TestCovSyncDiffHelpersAndApply(t *testing.T) {
	if valueText(nil) != "\x01NULL" || valueText(3) != "3" {
		t.Fatal("valueText wrong")
	}
	keys := []string{"id", "sub"}
	if got := keyText(keys, map[string]any{"id": 1, "sub": nil}); got != "1\x00\x01NULL" {
		t.Fatalf("keyText = %q", got)
	}
	if got := displayKey(keys, map[string]any{"id": 1, "sub": "x"}); got != "id=1, sub=x" {
		t.Fatalf("displayKey = %q", got)
	}
	vals := map[string]any{"id": 1, "name": "a", "city": nil}
	h1 := rowHash([]string{"id", "name", "city"}, []string{"id"}, vals)
	h2 := rowHash([]string{"name", "city"}, []string{"id"}, map[string]any{"name": "a", "city": nil})
	if h1 != h2 {
		t.Fatal("rowHash must ignore key columns")
	}
	if h1 == rowHash([]string{"id", "name", "city"}, []string{"id"}, map[string]any{"id": 1, "name": "b", "city": nil}) {
		t.Fatal("rowHash must change with values")
	}
	srcInfo := tableInfo{Table: "t", Columns: []tableColumn{{Name: "id"}, {Name: "a"}, {Name: "onlySrc"}}}
	dstInfo := tableInfo{Table: "t", Columns: []tableColumn{{Name: "id"}, {Name: "a"}, {Name: "onlyDst"}}}
	if cols := syncColumns(srcInfo, dstInfo); len(cols) != 2 || cols[0] != "id" || cols[1] != "a" {
		t.Fatalf("syncColumns = %v", cols)
	}
	if key := keyOf(rowChange{Key: map[string]any{"id": 1}, Values: map[string]any{"id": 2}}); key["id"] != 1 {
		t.Fatalf("keyOf key = %v", key)
	}
	if key := keyOf(rowChange{Values: map[string]any{"id": 2}}); key["id"] != 2 {
		t.Fatalf("keyOf values = %v", key)
	}
	if shownValue(nil) != "NULL" || shownValue("x") != "x" || !strings.HasSuffix(shownValue(strings.Repeat("a", 60)), "…") {
		t.Fatal("shownValue wrong")
	}
}

func TestCovSyncSelectRowsAndDiffTable(t *testing.T) {
	srcDB, err := openSQLite(sqliteWith(t, "src.db", `CREATE TABLE t (id INTEGER PRIMARY KEY, name TEXT, city TEXT)`,
		`INSERT INTO t VALUES (1, 'Ada', 'London'), (2, 'Linus', 'Helsinki'), (3, 'Grace', NULL)`))
	if err != nil {
		t.Fatal(err)
	}
	defer srcDB.Close()
	dstDB, err := openSQLite(sqliteWith(t, "dst.db", `CREATE TABLE t (id INTEGER PRIMARY KEY, name TEXT, city TEXT)`,
		`INSERT INTO t VALUES (1, 'Ada Old', 'London'), (2, 'Linus', 'Helsinki'), (4, 'Extra', 'X')`))
	if err != nil {
		t.Fatal(err)
	}
	defer dstDB.Close()
	ctx := context.Background()

	// selectRows collects values and propagates callback errors.
	got := map[int]string{}
	err = selectRows(ctx, srcDB, "sqlite", "", "t", []string{"id", "name"}, func(vals map[string]any) error {
		got[int(vals["id"].(int64))] = vals["name"].(string)
		return nil
	})
	if err != nil || len(got) != 3 || got[1] != "Ada" {
		t.Fatalf("selectRows = %v %v", got, err)
	}
	if err := selectRows(ctx, srcDB, "sqlite", "", "t", []string{"id"}, func(map[string]any) error { return errors.New("stop") }); err == nil || err.Error() != "stop" {
		t.Fatalf("selectRows callback error = %v", err)
	}
	if err := selectRows(ctx, srcDB, "sqlite", "", "missing", []string{"id"}, func(map[string]any) error { return nil }); err == nil {
		t.Fatal("selectRows missing table must fail")
	}

	s := &syncSides{src: srcDB, dst: dstDB, driver: "sqlite", deleteMissing: true, batchSize: 2}
	srcInfo, err := loadTableInfo(ctx, srcDB, "sqlite", "", "t")
	if err != nil {
		t.Fatal(err)
	}
	dstInfo, err := loadTableInfo(ctx, dstDB, "sqlite", "", "t")
	if err != nil {
		t.Fatal(err)
	}

	// Plan with deleteMissing: 1 insert, 1 update, 1 delete, 1 unchanged; samples populated.
	var plan syncTablePlan
	if err := diffTable(ctx, s, srcInfo, dstInfo, nil, &plan, nil, func(int64) {}); err != nil {
		t.Fatal(err)
	}
	if plan.Inserts != 1 || plan.Updates != 1 || plan.Deletes != 1 || plan.Unchanged != 1 {
		t.Fatalf("diff plan = %+v", plan)
	}
	if len(plan.Updated) != 1 || len(plan.Updated[0].Changes) == 0 || len(plan.Deleted) != 1 {
		t.Fatalf("diff samples = %+v %+v", plan.Updated, plan.Deleted)
	}
	// Without deleteMissing target extras are kept and warned.
	s.deleteMissing = false
	var keepPlan syncTablePlan
	if err := diffTable(ctx, s, srcInfo, dstInfo, nil, &keepPlan, nil, func(int64) {}); err != nil {
		t.Fatal(err)
	}
	if keepPlan.Extra != 1 || keepPlan.Deletes != 0 || len(keepPlan.Warnings) != 1 {
		t.Fatalf("keep plan = %+v", keepPlan)
	}
	// Emit path collects operations instead of samples.
	var ops []rowChange
	var emitPlan syncTablePlan
	s.deleteMissing = true
	if err := diffTable(ctx, s, srcInfo, dstInfo, nil, &emitPlan, func(ch rowChange) error { ops = append(ops, ch); return nil }, func(int64) {}); err != nil {
		t.Fatal(err)
	}
	if len(ops) != 3 {
		t.Fatalf("emitted ops = %+v", ops)
	}
	// Emit error propagates.
	if err := diffTable(ctx, s, srcInfo, dstInfo, nil, &emitPlan, func(rowChange) error { return errors.New("emit failed") }, func(int64) {}); err == nil {
		t.Fatal("emit error must propagate")
	}

	// Mismatched primary key with target rows is a conflict; empty target copies all.
	dstNoKeyDB, err := openSQLite(sqliteWith(t, "dst2.db", `CREATE TABLE t (id INTEGER, name TEXT, city TEXT)`,
		`INSERT INTO t VALUES (1, 'x', 'y')`))
	if err != nil {
		t.Fatal(err)
	}
	defer dstNoKeyDB.Close()
	s2 := &syncSides{src: srcDB, dst: dstNoKeyDB, driver: "sqlite", batchSize: 2}
	dstNoKey, _ := loadTableInfo(ctx, dstNoKeyDB, "sqlite", "", "t")
	var conflictPlan syncTablePlan
	if err := diffTable(ctx, s2, srcInfo, dstNoKey, nil, &conflictPlan, nil, func(int64) {}); err != nil || conflictPlan.Conflict == "" {
		t.Fatalf("conflict plan = %+v %v", conflictPlan, err)
	}
	emptyDB, err := openSQLite(sqliteWith(t, "dst3.db", `CREATE TABLE t (id INTEGER, name TEXT, city TEXT)`))
	if err != nil {
		t.Fatal(err)
	}
	defer emptyDB.Close()
	emptyInfo, _ := loadTableInfo(ctx, emptyDB, "sqlite", "", "t")
	s3 := &syncSides{src: srcDB, dst: emptyDB, driver: "sqlite", batchSize: 2}
	var copyPlan syncTablePlan
	if err := diffTable(ctx, s3, srcInfo, emptyInfo, nil, &copyPlan, nil, func(int64) {}); err != nil || copyPlan.Inserts != 3 {
		t.Fatalf("copyAll plan = %+v %v", copyPlan, err)
	}
	// copyAll emit path.
	var copied int
	if err := copyAll(ctx, s3, "t", []string{"id", "name", "city"}, &copyPlan, func(rowChange) error { copied++; return nil }, func(int64) {}); err != nil || copied != 3 {
		t.Fatalf("copyAll emit = %d %v", copied, err)
	}
	// copyAll count error on missing source table.
	if err := copyAll(ctx, s3, "missing", []string{"id"}, &copyPlan, nil, func(int64) {}); err == nil {
		t.Fatal("copyAll missing table must fail")
	}
}

func TestCovSyncApplierModesAndFailures(t *testing.T) {
	ctx := context.Background()
	cfgSrc := sqliteWith(t, "src.db", `CREATE TABLE t (id INTEGER PRIMARY KEY, name TEXT, city TEXT)`,
		`INSERT INTO t VALUES (1, 'Ada Updated', 'London'), (2, 'Linus', NULL), (3, NULL, NULL)`)
	cfgDst := sqliteWith(t, "dst.db", `CREATE TABLE t (id INTEGER PRIMARY KEY, name TEXT, city TEXT)`,
		`INSERT INTO t VALUES (1, 'Ada', 'London'), (2, 'Old', 'Helsinki'), (9, 'Extra', 'X')`)
	srcDB, _ := openSQLite(cfgSrc)
	defer srcDB.Close()
	dstDB, _ := openSQLite(cfgDst)
	defer dstDB.Close()
	srcInfo, _ := loadTableInfo(ctx, srcDB, "sqlite", "", "t")
	dstInfo, _ := loadTableInfo(ctx, dstDB, "sqlite", "", "t")

	s := &syncSides{src: srcDB, dst: dstDB, driver: "sqlite", deleteMissing: true, batchSize: 1}
	res := &syncTableResult{Errors: []rowFailure{}}
	ap := &applier{ctx: ctx, s: s, info: dstInfo, res: res, progress: func(int64) {}}
	if err := ap.run(srcInfo, dstInfo); err != nil {
		t.Fatal(err)
	}
	if res.Inserted != 1 || res.Updated != 2 || res.Deleted != 1 || res.Failed != 0 {
		t.Fatalf("applier result = %+v", res)
	}
	// second run is a no-op.
	res2 := &syncTableResult{Errors: []rowFailure{}}
	ap2 := &applier{ctx: ctx, s: s, info: dstInfo, res: res2, progress: func(int64) {}}
	if err := ap2.run(srcInfo, dstInfo); err != nil || res2.Inserted+res2.Updated+res2.Deleted != 0 {
		t.Fatalf("second apply = %+v %v", res2, err)
	}
	// empty flush no-op and add below batch size.
	ap3 := &applier{ctx: ctx, s: s, info: dstInfo, res: &syncTableResult{}, progress: func(int64) {}}
	ap3.s.batchSize = 5
	if err := ap3.flush(); err != nil {
		t.Fatal(err)
	}
	if err := ap3.add(rowChange{Op: "insert", Values: map[string]any{"id": int64(100), "name": "x", "city": nil}}); err != nil {
		t.Fatal(err)
	}
	if len(ap3.batch) != 1 {
		t.Fatalf("pending batch = %d", len(ap3.batch))
	}

	// Atomic mode commits or rolls back on row failure.
	badSrcCfg := sqliteWith(t, "bad-src.db", `CREATE TABLE t (id INTEGER PRIMARY KEY, name TEXT)`,
		`INSERT INTO t VALUES (1, NULL), (2, 'ok')`)
	badDstCfg := sqliteWith(t, "bad-dst.db", `CREATE TABLE t (id INTEGER PRIMARY KEY, name TEXT NOT NULL)`)
	badSrc, _ := openSQLite(badSrcCfg)
	defer badSrc.Close()
	badDst, _ := openSQLite(badDstCfg)
	defer badDst.Close()
	badSrcInfo, _ := loadTableInfo(ctx, badSrc, "sqlite", "", "t")
	badDstInfo, _ := loadTableInfo(ctx, badDst, "sqlite", "", "t")

	// Non-atomic: the bad row fails, the good row is applied via the row-by-row retry.
	sNonAtom := &syncSides{src: badSrc, dst: badDst, driver: "sqlite", batchSize: 2}
	resFail := &syncTableResult{Errors: []rowFailure{}}
	apFail := &applier{ctx: ctx, s: sNonAtom, info: badDstInfo, res: resFail, progress: func(int64) {}}
	if err := apFail.run(badSrcInfo, badDstInfo); err != nil {
		t.Fatalf("non-atomic run error = %v", err)
	}
	if resFail.Inserted != 1 || resFail.Failed != 1 || len(resFail.Errors) != 1 {
		t.Fatalf("non-atomic failure result = %+v", resFail)
	}

	// Atomic: whole table rolls back and counts reset.
	atomicSrcCfg := sqliteWith(t, "atomic-src.db", `CREATE TABLE t (id INTEGER PRIMARY KEY, name TEXT)`,
		`INSERT INTO t VALUES (1, NULL), (2, 'ok')`)
	atomicDstCfg := sqliteWith(t, "atomic-dst.db", `CREATE TABLE t (id INTEGER PRIMARY KEY, name TEXT NOT NULL)`)
	atomicSrc, _ := openSQLite(atomicSrcCfg)
	defer atomicSrc.Close()
	atomicDst, _ := openSQLite(atomicDstCfg)
	defer atomicDst.Close()
	atomicSrcInfo, _ := loadTableInfo(ctx, atomicSrc, "sqlite", "", "t")
	atomicDstInfo, _ := loadTableInfo(ctx, atomicDst, "sqlite", "", "t")
	sAtom := &syncSides{src: atomicSrc, dst: atomicDst, driver: "sqlite", atomic: true, batchSize: 2}
	resAtom := &syncTableResult{Errors: []rowFailure{}}
	apAtom := &applier{ctx: ctx, s: sAtom, info: atomicDstInfo, res: resAtom, progress: func(int64) {}}
	if err := apAtom.run(atomicSrcInfo, atomicDstInfo); err == nil || !strings.Contains(err.Error(), "rolled back") {
		t.Fatalf("atomic failure = %v", err)
	}
	if resAtom.Inserted+resAtom.Updated+resAtom.Deleted != 0 {
		t.Fatalf("atomic counts must reset = %+v", resAtom)
	}
	// Atomic conflict returns the conflict error.
	conflictDB, _ := openSQLite(sqliteWith(t, "conflict.db", `CREATE TABLE t (id INTEGER, name TEXT)`, `INSERT INTO t VALUES (1, 'x')`))
	defer conflictDB.Close()
	conflictInfo, _ := loadTableInfo(ctx, conflictDB, "sqlite", "", "t")
	sConf := &syncSides{src: badSrc, dst: conflictDB, driver: "sqlite", atomic: true, batchSize: 2}
	conflictSrcInfo, _ := loadTableInfo(ctx, badSrc, "sqlite", "", "t")
	apConf := &applier{ctx: ctx, s: sConf, info: conflictInfo, res: &syncTableResult{}, progress: func(int64) {}}
	if err := apConf.run(conflictSrcInfo, conflictInfo); err == nil || !strings.Contains(err.Error(), "primary key") {
		t.Fatalf("applier conflict = %v", err)
	}

	// count and delta helpers.
	cr := &syncTableResult{}
	ca := &applier{res: cr}
	ca.count("insert")
	ca.count("update")
	ca.count("delete")
	ca.count("other")
	if cr.Inserted != 1 || cr.Updated != 1 || cr.Deleted != 1 {
		t.Fatalf("count = %+v", cr)
	}
	// NewSync request validation via handlers.
	w := serveDatabase(t, http.MethodPost, "/database/sync/plan", map[string]any{
		"source": map[string]any{"connection": cfgSrc}, "target": map[string]any{"connection": cfgDst}, "mode": "bogus",
	})
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "mode must be") {
		t.Fatalf("bad mode = %d %s", w.Code, w.Body.String())
	}
}
