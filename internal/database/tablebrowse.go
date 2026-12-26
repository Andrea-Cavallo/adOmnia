package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Server-side filtering, sorting and paging of one table (Database Studio §4), and
// the bounded search for a value across tables. Column names come from the table
// metadata, never from the request as SQL; every value is a bound parameter.

type columnFilter struct {
	Filters []columnFilter `json:"filters,omitempty"`
	Match   string         `json:"match,omitempty"`
	Column  string         `json:"column"`
	// Op: = != < <= > >= contains starts ends between in null notnull
	Op     string `json:"op"`
	Value  any    `json:"value,omitempty"`
	Value2 any    `json:"value2,omitempty"`
	Values []any  `json:"values,omitempty"`
}

type columnSort struct {
	Column string `json:"column"`
	Desc   bool   `json:"desc"`
}

type browseRequest struct {
	dbQueryRequest
	Schema  string         `json:"schema"`
	Table   string         `json:"table"`
	Filters []columnFilter `json:"filters"`
	// Match is "and" (default) or "or".
	Match  string       `json:"match"`
	Sort   []columnSort `json:"sort"`
	Offset int          `json:"offset"`
}

type browseResponse struct {
	dbQueryResponse
	Table tableInfo `json:"table"`
	// Statement is the SELECT with literals, shown to the user and copyable to the console.
	Statement string `json:"statement"`
	Offset    int    `json:"offset"`
}

// likePattern escapes LIKE wildcards with '!' (a backslash means something else in MySQL strings).
func likePattern(prefix, value, suffix string) string {
	r := strings.NewReplacer("!", "!!", "%", "!%", "_", "!_")
	return prefix + r.Replace(value) + suffix
}

// filterSQL builds one predicate. mark binds a value and returns its marker.
func filterSQL(driver string, col tableColumn, f columnFilter, mark func(tableColumn, any) (string, error)) (string, error) {
	q := quoteSQLIdent(driver, col.Name)
	text := func(prefix, suffix string) (string, error) {
		textCol := tableColumn{Name: col.Name, Type: "text", Nullable: true}
		if driver == "oracle" || driver == "sqlserver" {
			textCol.Type = "varchar"
		}
		p, err := mark(textCol, likePattern(prefix, fmt.Sprint(f.Value), suffix))
		if err != nil {
			return "", err
		}
		return "LOWER(" + textExpr(driver, q) + ") LIKE LOWER(" + p + ") ESCAPE '!'", nil
	}
	switch f.Op {
	case "null":
		return q + " IS NULL", nil
	case "notnull":
		return q + " IS NOT NULL", nil
	case "contains":
		return text("%", "%")
	case "starts":
		return text("", "%")
	case "ends":
		return text("%", "")
	case "=", "!=", "<", "<=", ">", ">=":
		if f.Value == nil {
			return "", fmt.Errorf("filter on %s needs a value", col.Name)
		}
		p, err := mark(col, f.Value)
		if err != nil {
			return "", err
		}
		op := f.Op
		if op == "!=" {
			op = "<>"
		}
		return q + " " + op + " " + p, nil
	case "between":
		a, err := mark(col, f.Value)
		if err != nil {
			return "", err
		}
		b, err := mark(col, f.Value2)
		if err != nil {
			return "", err
		}
		return q + " BETWEEN " + a + " AND " + b, nil
	case "in":
		if len(f.Values) == 0 || len(f.Values) > 1000 {
			return "", fmt.Errorf("IN on %s needs 1 to 1000 values", col.Name)
		}
		marks := make([]string, len(f.Values))
		for i, v := range f.Values {
			p, err := mark(col, v)
			if err != nil {
				return "", err
			}
			marks[i] = p
		}
		return q + " IN (" + strings.Join(marks, ", ") + ")", nil
	case "regex":
		// Native regex match, per engine dialect. The pattern is bound, never interpolated.
		if f.Value == nil || fmt.Sprint(f.Value) == "" {
			return "", fmt.Errorf("regex filter on %s needs a pattern", col.Name)
		}
		textCol := tableColumn{Name: col.Name, Type: "text", Nullable: true}
		p, err := mark(textCol, fmt.Sprint(f.Value))
		if err != nil {
			return "", err
		}
		switch driver {
		case "postgres":
			return textExpr(driver, q) + " ~ " + p, nil
		case "mysql":
			return textExpr(driver, q) + " REGEXP " + p, nil
		case "sqlite":
			return q + " REGEXP " + p, nil
		case "oracle":
			return "REGEXP_LIKE(" + textExpr(driver, q) + ", " + p + ")", nil
		case "sqlserver":
			return textExpr(driver, q) + " LIKE " + p, nil // SQL Server has no regex: LIKE pattern fallback
		}
		return "", fmt.Errorf("regex filter is not supported for %s", driver)
	case "fulltext":
		// Native full-text search, per engine dialect.
		if f.Value == nil || fmt.Sprint(f.Value) == "" {
			return "", fmt.Errorf("fulltext filter on %s needs a term", col.Name)
		}
		textCol := tableColumn{Name: col.Name, Type: "text", Nullable: true}
		p, err := mark(textCol, fmt.Sprint(f.Value))
		if err != nil {
			return "", err
		}
		switch driver {
		case "postgres":
			return "to_tsvector('simple', " + textExpr(driver, q) + ") @@ plainto_tsquery('simple', " + p + ")", nil
		case "mysql":
			return "MATCH(" + q + ") AGAINST (" + p + " IN NATURAL LANGUAGE MODE)", nil
		case "sqlserver":
			return "CONTAINS(" + q + ", " + p + ")", nil
		case "oracle":
			return "CONTAINS(" + q + ", " + p + ") > 0", nil
		case "sqlite":
			return q + " IN (SELECT rowid FROM " + q + "_fts WHERE " + q + "_fts MATCH " + p + ")", nil
		}
		return "", fmt.Errorf("fulltext filter is not supported for %s", driver)
	case "jsonpath":
		// JSON path extraction and comparison, per engine dialect.
		if f.Value == nil || fmt.Sprint(f.Value) == "" {
			return "", fmt.Errorf("jsonpath filter on %s needs a path", col.Name)
		}
		pathCol := tableColumn{Name: col.Name, Type: "text", Nullable: true}
		p, err := mark(pathCol, fmt.Sprint(f.Value))
		if err != nil {
			return "", err
		}
		switch driver {
		case "postgres":
			return q + " @> " + p + "::jsonb", nil
		case "mysql":
			return "JSON_CONTAINS_PATH(" + q + ", 'one', " + p + ")", nil
		case "sqlite":
			return "json_extract(" + q + ", " + p + ") IS NOT NULL", nil
		case "sqlserver":
			return "JSON_VALUE(" + q + ", " + p + ") IS NOT NULL", nil
		case "oracle":
			return "JSON_EXISTS(" + q + ", " + p + ")", nil
		}
		return "", fmt.Errorf("jsonpath filter is not supported for %s", driver)
	}
	return "", fmt.Errorf("unknown filter operator %q", f.Op)
}

// textExpr turns a column into text for LIKE, whatever its type.
func textExpr(driver, q string) string {
	switch driver {
	case "postgres":
		return q + "::text"
	case "mysql":
		return "CAST(" + q + " AS CHAR)"
	case "sqlserver":
		return "CAST(" + q + " AS NVARCHAR(4000))"
	case "oracle":
		return "TO_CHAR(" + q + ")"
	}
	return "CAST(" + q + " AS TEXT)"
}

// pageSQL appends ORDER BY and the dialect's paging clause.
func pageSQL(driver string, orderBy string, limit, offset int) string {
	switch driver {
	case "sqlserver":
		if orderBy == "" {
			orderBy = " ORDER BY (SELECT NULL)"
		}
		return orderBy + " OFFSET " + strconv.Itoa(offset) + " ROWS FETCH NEXT " + strconv.Itoa(limit) + " ROWS ONLY"
	case "oracle":
		return orderBy + " OFFSET " + strconv.Itoa(offset) + " ROWS FETCH NEXT " + strconv.Itoa(limit) + " ROWS ONLY"
	}
	return orderBy + " LIMIT " + strconv.Itoa(limit) + " OFFSET " + strconv.Itoa(offset)
}

// Groups preserve explicit parentheses; leaf values still use bound parameters.
func browsePredicate(driver string, info tableInfo, filters []columnFilter, match string, mark func(tableColumn, any) (string, error), depth int) (string, error) {
	if depth > 8 {
		return "", errors.New("filter groups may be nested at most 8 levels")
	}
	if len(filters) > 100 {
		return "", errors.New("a filter group may contain at most 100 conditions")
	}
	if match != "" && !strings.EqualFold(match, "and") && !strings.EqualFold(match, "or") {
		return "", errors.New("filter match must be AND or OR")
	}
	var predicates []string
	for _, f := range filters {
		if f.Filters != nil {
			if len(f.Filters) == 0 {
				return "", errors.New("filter group must contain a condition")
			}
			p, err := browsePredicate(driver, info, f.Filters, f.Match, mark, depth+1)
			if err != nil {
				return "", err
			}
			predicates = append(predicates, "("+p+")")
			continue
		}
		col, ok := info.column(f.Column)
		if !ok {
			return "", fmt.Errorf("column %s does not exist in %s", f.Column, info.Table)
		}
		p, err := filterSQL(driver, col, f, mark)
		if err != nil {
			return "", err
		}
		predicates = append(predicates, p)
	}
	join := " AND "
	if strings.EqualFold(match, "or") {
		join = " OR "
	}
	return strings.Join(predicates, join), nil
}

func buildBrowse(driver string, info tableInfo, req browseRequest, mark func(tableColumn, any) (string, error)) (string, error) {
	predicate, err := browsePredicate(driver, info, req.Filters, req.Match, mark, 0)
	if err != nil {
		return "", err
	}
	stmt := "SELECT * FROM " + qualifiedTable(driver, info.Schema, info.Table)
	if predicate != "" {
		stmt += " WHERE " + predicate
	}
	var order []string
	for _, s := range req.Sort {
		if _, ok := info.column(s.Column); !ok {
			return "", fmt.Errorf("column %s does not exist in %s", s.Column, info.Table)
		}
		dir := " ASC"
		if s.Desc {
			dir = " DESC"
		}
		order = append(order, quoteSQLIdent(driver, s.Column)+dir)
	}
	orderBy := ""
	if len(order) > 0 {
		orderBy = " ORDER BY " + strings.Join(order, ", ")
	}
	return stmt + pageSQL(driver, orderBy, req.Limit, req.Offset), nil
}

func databaseBrowseHandler(w http.ResponseWriter, r *http.Request) {
	var req browseRequest
	if !decodePost(w, r, &req) {
		return
	}
	if req.Limit <= 0 {
		req.Limit = 200
	}
	req.Limit = min(req.Limit, 5000)
	req.Offset = max(req.Offset, 0)
	withTable(w, r, &req.dbQueryRequest, &req.Schema, &req.Table, func(ctx context.Context, db *sql.DB, driver string, info tableInfo) {
		var args []any
		stmt, err := buildBrowse(driver, info, req, func(col tableColumn, v any) (string, error) {
			arg, err := sqlValue(driver, col, v)
			if err != nil {
				return "", err
			}
			args = append(args, arg)
			return bind(driver, col, len(args)), nil
		})
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		shown, _ := buildBrowse(driver, info, req, func(_ tableColumn, v any) (string, error) { return sqlLiteral(v), nil })
		start := time.Now()
		rows, err := db.QueryContext(ctx, stmt, args...) // NOSONAR -- identifiers validated against table metadata and quoted; values bound
		if err != nil {
			// A value the column type rejects is a server message worth showing.
			http.Error(w, safeDatabaseError(serverError(err.Error())), http.StatusBadRequest)
			return
		}
		defer rows.Close()
		resp := browseResponse{Table: info, Statement: shown, Offset: req.Offset}
		resp.Driver, resp.StatementType = driver, "SELECT"
		resp.Columns, resp.ColumnTypes, resp.Rows, _, err = scanRows(rows, 0)
		if err != nil {
			http.Error(w, safeDatabaseError(err), http.StatusBadRequest)
			return
		}
		resp.Limited = len(resp.Rows) >= req.Limit
		resp.DurationMS = time.Since(start).Milliseconds()
		dbWriteJSON(w, resp)
	})
}

// ── search a value across tables ───────────────────────────────────────────

type searchRequest struct {
	dbQueryRequest
	Schema string   `json:"schema"`
	Tables []string `json:"tables"`
	Term   string   `json:"term"`
	// PerTable caps the rows returned per table (default 20, max 100).
	PerTable int `json:"perTable"`
}

type searchMatch struct {
	Table   string           `json:"table"`
	Columns []string         `json:"columns"`
	Rows    []map[string]any `json:"rows"`
	Limited bool             `json:"limited"`
}

type searchResponse struct {
	Matches  []searchMatch `json:"matches"`
	Searched int           `json:"searched"`
	Skipped  []string      `json:"skipped"`
	TimedOut bool          `json:"timedOut"`
	// DurationMS covers the whole search.
	DurationMS int64 `json:"durationMs"`
}

// maxSearchTables bounds one search, so a large catalog is never scanned whole by accident.
const maxSearchTables = 200

// searchableColumn: only textual columns are scanned, so numeric indexes are not
// defeated by casts and LOBs that cannot be compared are left alone.
func searchableColumn(driver string, col tableColumn) bool {
	t := strings.ToLower(col.Type)
	if driver == "sqlserver" && (t == "text" || t == "ntext") {
		return false
	}
	for _, ok := range []string{"char", "text", "string", "clob", "uuid", "uniqueidentifier", "citext", "enum"} {
		if strings.Contains(t, ok) {
			return true
		}
	}
	return false
}

func databaseSearchHandler(w http.ResponseWriter, r *http.Request) {
	var req searchRequest
	if !decodePost(w, r, &req) {
		return
	}
	req.Term = strings.TrimSpace(req.Term)
	if len(req.Term) < 2 {
		http.Error(w, "type at least 2 characters to search", http.StatusBadRequest)
		return
	}
	if len(req.Tables) == 0 || len(req.Tables) > maxSearchTables {
		http.Error(w, fmt.Sprintf("choose 1 to %d tables to search", maxSearchTables), http.StatusBadRequest)
		return
	}
	if req.PerTable <= 0 {
		req.PerTable = 20
	}
	req.PerTable = min(req.PerTable, 100)
	cleanup, status, err := prepareConnection(r.Context(), &req.dbQueryRequest)
	if err != nil {
		http.Error(w, err.Error(), status)
		return
	}
	defer cleanup()
	db, driver, closeDB, err := sqlDB(req.dbQueryRequest)
	if err != nil {
		http.Error(w, safeDatabaseError(err), http.StatusBadRequest)
		return
	}
	defer closeDB()
	if !editableDrivers[driver] {
		http.Error(w, "value search is not available for "+driver, http.StatusBadRequest)
		return
	}
	// One deadline for the whole search; the request context also stops it when the user cancels.
	ctx, cancel := context.WithTimeout(r.Context(), queryTimeout(req.TimeoutMS))
	defer cancel()
	dbWriteJSON(w, searchTables(ctx, db, driver, req))
}

func searchTables(ctx context.Context, db *sql.DB, driver string, req searchRequest) searchResponse {
	start := time.Now()
	resp := searchResponse{Matches: []searchMatch{}, Skipped: []string{}}
	for _, name := range req.Tables {
		if ctx.Err() != nil {
			resp.TimedOut = errors.Is(ctx.Err(), context.DeadlineExceeded)
			break
		}
		schema, table := splitSchemaTable(driver, req.Schema, name)
		match, err := searchTable(ctx, db, driver, schema, table, req.Term, req.PerTable)
		resp.Searched++
		if err != nil {
			if ctx.Err() != nil {
				resp.TimedOut = errors.Is(ctx.Err(), context.DeadlineExceeded)
				break
			}
			resp.Skipped = append(resp.Skipped, name+": "+safeDatabaseError(err))
			continue
		}
		if match != nil {
			match.Table = name
			resp.Matches = append(resp.Matches, *match)
		}
	}
	resp.DurationMS = time.Since(start).Milliseconds()
	return resp
}

func searchTable(ctx context.Context, db *sql.DB, driver, schema, table, term string, perTable int) (*searchMatch, error) {
	info, err := loadTableInfo(ctx, db, driver, schema, table)
	if err != nil {
		return nil, err
	}
	var preds, hit []string
	var args []any
	for _, col := range info.Columns {
		if !searchableColumn(driver, col) {
			continue
		}
		args = append(args, likePattern("%", strings.ToLower(term), "%"))
		p := placeholder(driver, len(args))
		if driver == "postgres" {
			p += "::text"
		}
		preds = append(preds, "LOWER("+textExpr(driver, quoteSQLIdent(driver, col.Name))+") LIKE "+p+" ESCAPE '!'")
		hit = append(hit, col.Name)
	}
	if len(preds) == 0 {
		return nil, nil
	}
	stmt := "SELECT * FROM " + qualifiedTable(driver, info.Schema, info.Table) + " WHERE " + strings.Join(preds, " OR ") + pageSQL(driver, "", perTable+1, 0)
	rows, err := db.QueryContext(ctx, stmt, args...) // NOSONAR -- identifiers from table metadata, quoted; the term is bound
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	_, _, out, _, err := scanRows(rows, 0)
	if err != nil || len(out) == 0 {
		return nil, err
	}
	m := &searchMatch{Columns: hit, Rows: out, Limited: len(out) > perTable}
	if m.Limited {
		m.Rows = out[:perTable]
	}
	return m, nil
}
