package database

import (
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Table data editing (Database Studio §4): the grid never sends SQL text for an
// edit. It sends a change set of row operations; this file builds parameterized,
// dialect-quoted statements from them and runs the whole set in one transaction.

// tableColumn is one column of a base table, as the edit grid and the filter bar need it.
type tableColumn struct {
	Name       string  `json:"name"`
	Type       string  `json:"type"`
	Nullable   bool    `json:"nullable"`
	Default    *string `json:"default,omitempty"`
	PrimaryKey bool    `json:"primaryKey,omitempty"`
}

type tableInfo struct {
	Schema     string        `json:"schema,omitempty"`
	Table      string        `json:"table"`
	Columns    []tableColumn `json:"columns"`
	PrimaryKey []string      `json:"primaryKey"`
	// Editable is false when rows cannot be identified (no primary key) or the engine has no editor.
	Editable bool   `json:"editable"`
	Reason   string `json:"reason,omitempty"`
}

func (t tableInfo) column(name string) (tableColumn, bool) {
	for _, c := range t.Columns {
		if c.Name == name {
			return c, true
		}
	}
	return tableColumn{}, false
}

// editableDrivers are the database/sql engines the change set and filter builder support.
var editableDrivers = map[string]bool{"postgres": true, "mysql": true, "sqlite": true, "sqlserver": true, "oracle": true}

// quoteSQLIdent quotes one identifier for the dialect, doubling the closing quote.
func quoteSQLIdent(driver, name string) string {
	switch driver {
	case "mysql":
		return "`" + strings.ReplaceAll(name, "`", "``") + "`"
	case "sqlserver":
		return "[" + strings.ReplaceAll(name, "]", "]]") + "]"
	default:
		return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
	}
}

func qualifiedTable(driver, schema, table string) string {
	if schema == "" || driver == "sqlite" || driver == "mysql" {
		return quoteSQLIdent(driver, table)
	}
	return quoteSQLIdent(driver, schema) + "." + quoteSQLIdent(driver, table)
}

// placeholder returns the n-th (1-based) bind marker of the dialect.
func placeholder(driver string, n int) string {
	switch driver {
	case "postgres":
		return "$" + strconv.Itoa(n)
	case "sqlserver":
		return "@p" + strconv.Itoa(n)
	case "oracle":
		return ":" + strconv.Itoa(n)
	default:
		return "?"
	}
}

// tableColumnsQuery lists name, type, nullable (YES/NO or 1/0), default and pk flag.
func tableColumnsQuery(driver string) string {
	switch driver {
	case "postgres":
		return `SELECT a.attname, format_type(a.atttypid, a.atttypmod), CASE WHEN a.attnotnull THEN 'NO' ELSE 'YES' END,
  pg_get_expr(d.adbin, d.adrelid),
  CASE WHEN EXISTS (SELECT 1 FROM pg_index i WHERE i.indrelid = c.oid AND i.indisprimary AND a.attnum = ANY(i.indkey)) THEN 1 ELSE 0 END
FROM pg_attribute a
JOIN pg_class c ON c.oid = a.attrelid
JOIN pg_namespace n ON n.oid = c.relnamespace
LEFT JOIN pg_attrdef d ON d.adrelid = a.attrelid AND d.adnum = a.attnum
WHERE n.nspname = COALESCE(NULLIF($1, ''), current_schema()) AND c.relname = $2 AND a.attnum > 0 AND NOT a.attisdropped
ORDER BY a.attnum`
	case "mysql":
		return `SELECT COLUMN_NAME, COLUMN_TYPE, IS_NULLABLE, COLUMN_DEFAULT, CASE WHEN COLUMN_KEY = 'PRI' THEN 1 ELSE 0 END
FROM information_schema.COLUMNS WHERE TABLE_SCHEMA = COALESCE(NULLIF(?, ''), DATABASE()) AND TABLE_NAME = ? ORDER BY ORDINAL_POSITION`
	case "sqlite":
		return `SELECT name, type, CASE WHEN "notnull" = 1 THEN 'NO' ELSE 'YES' END, dflt_value, CASE WHEN pk > 0 THEN 1 ELSE 0 END
FROM pragma_table_info(?2) WHERE ?1 = ?1 ORDER BY cid`
	case "sqlserver":
		return `SELECT c.COLUMN_NAME, c.DATA_TYPE, c.IS_NULLABLE, c.COLUMN_DEFAULT,
  CASE WHEN EXISTS (SELECT 1 FROM INFORMATION_SCHEMA.TABLE_CONSTRAINTS tc JOIN INFORMATION_SCHEMA.KEY_COLUMN_USAGE k
    ON k.CONSTRAINT_NAME = tc.CONSTRAINT_NAME AND k.TABLE_SCHEMA = tc.TABLE_SCHEMA
    WHERE tc.CONSTRAINT_TYPE = 'PRIMARY KEY' AND tc.TABLE_SCHEMA = c.TABLE_SCHEMA AND tc.TABLE_NAME = c.TABLE_NAME AND k.COLUMN_NAME = c.COLUMN_NAME) THEN 1 ELSE 0 END
FROM INFORMATION_SCHEMA.COLUMNS c WHERE c.TABLE_SCHEMA = COALESCE(NULLIF(@p1, ''), SCHEMA_NAME()) AND c.TABLE_NAME = @p2 ORDER BY c.ORDINAL_POSITION`
	case "oracle":
		return `SELECT c.column_name, c.data_type, CASE c.nullable WHEN 'N' THEN 'NO' ELSE 'YES' END, NULL,
  CASE WHEN EXISTS (SELECT 1 FROM all_constraints k JOIN all_cons_columns kc ON kc.owner = k.owner AND kc.constraint_name = k.constraint_name
    WHERE k.constraint_type = 'P' AND k.owner = c.owner AND k.table_name = c.table_name AND kc.column_name = c.column_name) THEN 1 ELSE 0 END
FROM all_tab_columns c WHERE c.owner = COALESCE(:1, USER) AND c.table_name = :2 ORDER BY c.column_id`
	}
	return ""
}

// loadTableInfo reads columns and primary key of one base table.
func loadTableInfo(ctx context.Context, db *sql.DB, driver, schema, table string) (tableInfo, error) {
	info := tableInfo{Schema: schema, Table: table, PrimaryKey: []string{}}
	query := tableColumnsQuery(driver)
	if query == "" {
		return info, fmt.Errorf("table editing is not available for %s", driver)
	}
	var schemaArg any = schema
	if driver == "oracle" && schema == "" {
		schemaArg = nil // Oracle reads '' as NULL; make it explicit for COALESCE.
	}
	rows, err := db.QueryContext(ctx, query, schemaArg, table)
	if err != nil {
		return info, err
	}
	defer rows.Close()
	for rows.Next() {
		var c tableColumn
		var nullable string
		var def sql.NullString
		var pk int
		if err := rows.Scan(&c.Name, &c.Type, &nullable, &def, &pk); err != nil {
			return info, err
		}
		c.Nullable = !strings.EqualFold(nullable, "NO")
		if def.Valid {
			c.Default = &def.String
		}
		c.PrimaryKey = pk == 1
		if c.PrimaryKey {
			info.PrimaryKey = append(info.PrimaryKey, c.Name)
		}
		info.Columns = append(info.Columns, c)
	}
	if err := rows.Err(); err != nil {
		return info, err
	}
	if len(info.Columns) == 0 {
		return info, fmt.Errorf("table %q not found", table)
	}
	info.Editable = len(info.PrimaryKey) > 0
	if !info.Editable {
		info.Reason = "The table has no primary key, so a row cannot be identified safely. Edit it with an UPDATE in the console."
	}
	return info, nil
}

// rowChange is one operation of a change set. Key holds the primary key values of
// the row as loaded; Original the loaded values of the columns being changed, used
// to detect a concurrent change; Values the new values (update) or the row (insert).
type rowChange struct {
	Op       string         `json:"op"` // update | insert | delete
	Key      map[string]any `json:"key,omitempty"`
	Original map[string]any `json:"original,omitempty"`
	Values   map[string]any `json:"values,omitempty"`
}

type changeSetRequest struct {
	dbQueryRequest
	Schema  string      `json:"schema"`
	Table   string      `json:"table"`
	Changes []rowChange `json:"changes"`
	// Preview returns the statements without running them.
	Preview bool `json:"preview"`
}

type builtStatement struct {
	op      string
	sql     string
	args    []any
	display string
}

type changeSetResponse struct {
	Statements   []string `json:"statements"`
	RowsAffected int64    `json:"rowsAffected"`
	DurationMS   int64    `json:"durationMs"`
	Applied      bool     `json:"applied"`
}

// changeConflictError marks a row that changed or vanished since it was loaded.
type changeConflictError string

func (e changeConflictError) Error() string { return string(e) }

// sqlValue converts a JSON value from the grid into a driver argument for the column.
// PostgreSQL gets text for everything (the placeholder casts it, see bind).
func sqlValue(driver string, col tableColumn, v any) (any, error) {
	if f, ok := v.(float64); ok && f == float64(int64(f)) {
		v = int64(f)
	}
	if driver == "postgres" {
		if v == nil {
			return nil, nil
		}
		return fmt.Sprint(v), nil
	}
	s, isString := v.(string)
	if !isString {
		return v, nil
	}
	t := strings.ToLower(col.Type)
	if strings.HasPrefix(s, `\x`) && isBinaryType(t) {
		b, err := hex.DecodeString(s[2:])
		if err != nil {
			return nil, fmt.Errorf("column %s: invalid hex value", col.Name)
		}
		return b, nil
	}
	if driver != "sqlite" && (strings.Contains(t, "date") || strings.Contains(t, "time")) {
		if ts, err := time.Parse(time.RFC3339Nano, s); err == nil {
			return ts, nil
		}
	}
	return s, nil
}

// bind returns the placeholder for a value; PostgreSQL casts it from text so a
// string typed in the grid reaches any column type (integer, uuid, enum, json...).
func bind(driver string, col tableColumn, n int) string {
	p := placeholder(driver, n)
	if driver == "postgres" {
		return p + "::text::" + col.Type
	}
	return p
}

// comparableForConflict reports whether an original value can be matched exactly in
// a WHERE clause. Floats, times, binaries and LOBs are left out to avoid false conflicts.
func comparableForConflict(driver string, col tableColumn) bool {
	t := strings.ToLower(col.Type)
	if driver == "sqlserver" && strings.Contains(t, "text") {
		return false // text/ntext cannot be compared with =
	}
	for _, bad := range []string{"float", "double", "real", "date", "time", "blob", "clob", "binary", "bytea", "image", "json", "xml", "lob", "geometry", "money"} {
		if strings.Contains(t, bad) {
			return false
		}
	}
	return true
}

// buildChange renders the change twice: with bind markers to run, with literals to preview.
func buildChange(driver string, info tableInfo, ch rowChange) (builtStatement, error) {
	var args []any
	stmt, err := renderChange(driver, info, ch, func(col tableColumn, v any) (string, error) {
		arg, err := sqlValue(driver, col, v)
		if err != nil {
			return "", err
		}
		args = append(args, arg)
		return bind(driver, col, len(args)), nil
	})
	if err != nil {
		return builtStatement{}, err
	}
	display, _ := renderChange(driver, info, ch, func(_ tableColumn, v any) (string, error) { return sqlLiteral(v), nil })
	return builtStatement{op: ch.Op, sql: stmt, args: args, display: display}, nil
}

func renderChange(driver string, info tableInfo, ch rowChange, add func(tableColumn, any) (string, error)) (string, error) {
	table := qualifiedTable(driver, info.Schema, info.Table)
	where := func() (string, error) {
		var parts []string
		for _, name := range info.PrimaryKey {
			v, ok := ch.Key[name]
			if !ok || v == nil {
				return "", fmt.Errorf("primary key column %s is missing", name)
			}
			col, _ := info.column(name)
			p, err := add(col, v)
			if err != nil {
				return "", err
			}
			parts = append(parts, quoteSQLIdent(driver, name)+" = "+p)
		}
		for _, name := range sortedKeys(ch.Original) {
			col, ok := info.column(name)
			if !ok || col.PrimaryKey || !comparableForConflict(driver, col) {
				continue
			}
			if ch.Original[name] == nil {
				parts = append(parts, quoteSQLIdent(driver, name)+" IS NULL")
				continue
			}
			p, err := add(col, ch.Original[name])
			if err != nil {
				return "", err
			}
			parts = append(parts, quoteSQLIdent(driver, name)+" = "+p)
		}
		return strings.Join(parts, " AND "), nil
	}
	var stmt string
	switch ch.Op {
	case "update":
		if len(ch.Values) == 0 {
			return "", errors.New("update without values")
		}
		var sets []string
		for _, name := range sortedKeys(ch.Values) {
			col, err := checkValue(info, name, ch.Values[name])
			if err != nil {
				return "", err
			}
			p, err := add(col, ch.Values[name])
			if err != nil {
				return "", err
			}
			sets = append(sets, quoteSQLIdent(driver, name)+" = "+p)
		}
		w, err := where()
		if err != nil {
			return "", err
		}
		stmt = "UPDATE " + table + " SET " + strings.Join(sets, ", ") + " WHERE " + w
	case "delete":
		w, err := where()
		if err != nil {
			return "", err
		}
		stmt = "DELETE FROM " + table + " WHERE " + w
	case "insert":
		var cols, marks []string
		for _, name := range sortedKeys(ch.Values) {
			col, err := checkValue(info, name, ch.Values[name])
			if err != nil {
				return "", err
			}
			p, err := add(col, ch.Values[name])
			if err != nil {
				return "", err
			}
			cols = append(cols, quoteSQLIdent(driver, name))
			marks = append(marks, p)
		}
		if len(cols) == 0 {
			if driver == "mysql" {
				stmt = "INSERT INTO " + table + " () VALUES ()"
			} else {
				stmt = "INSERT INTO " + table + " DEFAULT VALUES"
			}
		} else {
			stmt = "INSERT INTO " + table + " (" + strings.Join(cols, ", ") + ") VALUES (" + strings.Join(marks, ", ") + ")"
		}
	default:
		return "", fmt.Errorf("unknown change %q", ch.Op)
	}
	return stmt, nil
}

// checkValue validates a new value against the column: it must exist and respect NOT NULL.
func checkValue(info tableInfo, name string, v any) (tableColumn, error) {
	col, ok := info.column(name)
	if !ok {
		return col, fmt.Errorf("column %s does not exist in %s", name, info.Table)
	}
	if v == nil && !col.Nullable {
		return col, fmt.Errorf("column %s cannot be NULL", name)
	}
	return col, nil
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func sqlLiteral(v any) string {
	switch t := v.(type) {
	case nil:
		return "NULL"
	case string:
		return "'" + strings.ReplaceAll(t, "'", "''") + "'"
	case bool:
		if t {
			return "TRUE"
		}
		return "FALSE"
	default:
		return fmt.Sprint(t)
	}
}

// sqlDB returns the pool for a prepared request: the saved handle or a fresh one to close.
func sqlDB(req dbQueryRequest) (*sql.DB, string, func(), error) {
	if req.handle != nil {
		if req.handle.sql == nil {
			return nil, "", nil, fmt.Errorf("table editing is not available for %s", req.handle.driver)
		}
		return req.handle.sql, req.handle.driver, func() {}, nil
	}
	db, driver, err := openDatabase(req.Connection)
	if err != nil {
		return nil, "", nil, err
	}
	return db, driver, func() { _ = db.Close() }, nil
}

// splitSchemaTable accepts "schema.table" names from the tree when schema is empty
// (SQL Server lists dbo.orders). SQLite and MySQL names are kept whole.
func splitSchemaTable(driver, schema, table string) (string, string) {
	if schema == "" && (driver == "sqlserver" || driver == "oracle") {
		if dot := strings.Index(table, "."); dot > 0 {
			return table[:dot], table[dot+1:]
		}
	}
	return schema, table
}

// withTable decodes a request, prepares the connection and loads the table metadata.
func withTable(w http.ResponseWriter, r *http.Request, req *dbQueryRequest, schema, table *string, fn func(ctx context.Context, db *sql.DB, driver string, info tableInfo)) {
	cleanup, status, err := prepareConnection(r.Context(), req)
	if err != nil {
		http.Error(w, err.Error(), status)
		return
	}
	defer cleanup()
	db, driver, closeDB, err := sqlDB(*req)
	if err != nil {
		http.Error(w, safeDatabaseError(err), http.StatusBadRequest)
		return
	}
	defer closeDB()
	if !editableDrivers[driver] {
		http.Error(w, "table editing is not available for "+driver, http.StatusBadRequest)
		return
	}
	*schema, *table = splitSchemaTable(driver, strings.TrimSpace(*schema), strings.TrimSpace(*table))
	if *table == "" {
		http.Error(w, "table is required", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), queryTimeout(req.TimeoutMS))
	defer cancel()
	info, err := loadTableInfo(ctx, db, driver, *schema, *table)
	if err != nil {
		http.Error(w, safeDatabaseError(err), http.StatusBadRequest)
		return
	}
	fn(ctx, db, driver, info)
}

func databaseTableInfoHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		dbQueryRequest
		Schema string `json:"schema"`
		Table  string `json:"table"`
	}
	if !decodePost(w, r, &req) {
		return
	}
	withTable(w, r, &req.dbQueryRequest, &req.Schema, &req.Table, func(_ context.Context, _ *sql.DB, _ string, info tableInfo) {
		dbWriteJSON(w, info)
	})
}

func databaseApplyHandler(w http.ResponseWriter, r *http.Request) {
	var req changeSetRequest
	if !decodePost(w, r, &req) {
		return
	}
	if len(req.Changes) == 0 || len(req.Changes) > 5000 {
		http.Error(w, "the change set must hold 1 to 5000 changes", http.StatusBadRequest)
		return
	}
	withTable(w, r, &req.dbQueryRequest, &req.Schema, &req.Table, func(ctx context.Context, db *sql.DB, driver string, info tableInfo) {
		applyChangeSet(ctx, w, db, driver, info, req)
	})
}

func applyChangeSet(ctx context.Context, w http.ResponseWriter, db *sql.DB, driver string, info tableInfo, req changeSetRequest) {
	if !info.Editable {
		http.Error(w, info.Reason, http.StatusBadRequest)
		return
	}
	stmts := make([]builtStatement, 0, len(req.Changes))
	resp := changeSetResponse{Statements: []string{}}
	for i, ch := range req.Changes {
		st, err := buildChange(driver, info, ch)
		if err != nil {
			http.Error(w, fmt.Sprintf("change %d: %v", i+1, err), http.StatusBadRequest)
			return
		}
		stmts = append(stmts, st)
		resp.Statements = append(resp.Statements, st.display)
	}
	if req.Preview {
		dbWriteJSON(w, resp)
		return
	}
	audit := req.dbQueryRequest
	audit.Query = strings.Join(resp.Statements, ";\n")
	if req.Connection.ReadOnly {
		recordOperation("edit", audit, dbQueryResponse{}, errReadOnly, 0)
		http.Error(w, errReadOnly.Error(), http.StatusForbidden)
		return
	}
	if req.Connection.safeMode() && !req.Confirm {
		http.Error(w, errSafeModeEdit.Error(), http.StatusConflict)
		return
	}
	start := time.Now()
	affected, err := runChangeSet(ctx, db, stmts)
	resp.RowsAffected, resp.DurationMS = affected, time.Since(start).Milliseconds()
	recordOperation("edit", audit, dbQueryResponse{RowsAffected: affected}, err, time.Since(start))
	if err != nil {
		if conflict, ok := errors.AsType[changeConflictError](err); ok {
			http.Error(w, conflict.Error(), http.StatusConflict)
			return
		}
		http.Error(w, safeDatabaseError(err), http.StatusBadRequest)
		return
	}
	resp.Applied = true
	dbWriteJSON(w, resp)
}

// runChangeSet runs every statement in one transaction. An update or delete must
// touch exactly one row: zero means the row changed or vanished, more means the key
// was not unique. Either way nothing is committed.
func runChangeSet(ctx context.Context, db *sql.DB, stmts []builtStatement) (int64, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	var total int64
	for i, st := range stmts {
		res, err := tx.ExecContext(ctx, st.sql, st.args...) // NOSONAR -- identifiers are validated against the table metadata and quoted; values are bound parameters
		if err != nil {
			// The connection is up: this is the server refusing the row (constraint, type), shown verbatim.
			return 0, serverError(fmt.Sprintf("change %d: %v", i+1, err))
		}
		n, err := res.RowsAffected()
		if err != nil {
			return 0, fmt.Errorf("change %d: %w", i+1, err)
		}
		if st.op != "insert" && n == 0 {
			return 0, changeConflictError(fmt.Sprintf("change %d: the row changed or was deleted since it was loaded. Nothing was saved: reload and edit again.", i+1))
		}
		if n > 1 {
			return 0, changeConflictError(fmt.Sprintf("change %d: %d rows match the key, the edit is ambiguous. Nothing was saved.", i+1, n))
		}
		total += n
	}
	return total, tx.Commit()
}

// decodePost reads a POST JSON body; it writes the error and returns false otherwise.
func decodePost(w http.ResponseWriter, r *http.Request, out any) bool {
	if r.Method != http.MethodPost {
		http.Error(w, "POST required", http.StatusMethodNotAllowed)
		return false
	}
	if err := json.UnmarshalRead(r.Body, out); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return false
	}
	return true
}
