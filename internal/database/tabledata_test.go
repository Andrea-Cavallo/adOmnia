package database

import (
	"encoding/json/v2"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
)

func editFixture(t *testing.T) dbConnectionRequest {
	t.Helper()
	path := filepath.Join(t.TempDir(), "edit.db")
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
		`CREATE TABLE people (id INTEGER PRIMARY KEY, name TEXT NOT NULL, city TEXT, age INTEGER)`,
		`INSERT INTO people VALUES (1, 'Ada', 'London', 36), (2, 'Linus', 'Helsinki', 54), (3, 'Grace', NULL, 85), (4, 'O''Hara_100%', 'Dublin', 40)`,
		`CREATE TABLE logs (msg TEXT)`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	return cfg
}

func decodeBody[T any](t *testing.T, body string) T {
	t.Helper()
	var out T
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatalf("decode %q: %v", body, err)
	}
	return out
}

func TestTableInfoReportsKeysAndRefusesTablesWithoutOne(t *testing.T) {
	cfg := editFixture(t)
	w := serveDatabase(t, http.MethodPost, "/database/table-info", map[string]any{"connection": cfg, "table": "people"})
	info := decodeBody[tableInfo](t, w.Body.String())
	if !info.Editable || len(info.PrimaryKey) != 1 || info.PrimaryKey[0] != "id" {
		t.Fatalf("people: %+v", info)
	}
	if c, _ := info.column("name"); c.Nullable {
		t.Fatal("name is NOT NULL")
	}
	w = serveDatabase(t, http.MethodPost, "/database/table-info", map[string]any{"connection": cfg, "table": "logs"})
	if info := decodeBody[tableInfo](t, w.Body.String()); info.Editable || info.Reason == "" {
		t.Fatalf("logs has no key, must not be editable: %+v", info)
	}
}

func TestApplyChangeSetPreviewCommitAndConflict(t *testing.T) {
	cfg := editFixture(t)
	changes := []rowChange{
		{Op: "update", Key: map[string]any{"id": 1.0}, Original: map[string]any{"city": "London"}, Values: map[string]any{"city": "Cambridge"}},
		{Op: "insert", Values: map[string]any{"name": "Barbara", "age": "70"}},
		{Op: "delete", Key: map[string]any{"id": 2.0}},
	}
	w := serveDatabase(t, http.MethodPost, "/database/apply", map[string]any{"connection": cfg, "table": "people", "changes": changes, "preview": true})
	preview := decodeBody[changeSetResponse](t, w.Body.String())
	if preview.Applied || len(preview.Statements) != 3 ||
		preview.Statements[0] != `UPDATE "people" SET "city" = 'Cambridge' WHERE "id" = 1 AND "city" = 'London'` {
		t.Fatalf("preview: %+v", preview)
	}
	w = serveDatabase(t, http.MethodPost, "/database/apply", map[string]any{"connection": cfg, "table": "people", "changes": changes})
	if w.Code != 200 {
		t.Fatalf("apply HTTP %d: %s", w.Code, w.Body.String())
	}
	if res := decodeBody[changeSetResponse](t, w.Body.String()); !res.Applied || res.RowsAffected != 3 {
		t.Fatalf("apply: %+v", res)
	}
	// The same update again: the loaded city no longer matches, so nothing is written.
	w = serveDatabase(t, http.MethodPost, "/database/apply", map[string]any{"connection": cfg, "table": "people", "changes": changes[:1]})
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "changed or was deleted") {
		t.Fatalf("stale edit: HTTP %d %s", w.Code, w.Body.String())
	}
	// A failing change rolls back the ones before it.
	bad := []rowChange{
		{Op: "update", Key: map[string]any{"id": 3.0}, Values: map[string]any{"city": "Arlington"}},
		{Op: "update", Key: map[string]any{"id": 3.0}, Values: map[string]any{"name": nil}},
	}
	w = serveDatabase(t, http.MethodPost, "/database/apply", map[string]any{"connection": cfg, "table": "people", "changes": bad})
	if w.Code != 400 || !strings.Contains(w.Body.String(), "cannot be NULL") {
		t.Fatalf("NOT NULL: HTTP %d %s", w.Code, w.Body.String())
	}
	w = serveDatabase(t, http.MethodPost, "/database/browse", map[string]any{"connection": cfg, "table": "people", "filters": []columnFilter{{Column: "id", Op: "=", Value: 3.0}}})
	if res := decodeBody[browseResponse](t, w.Body.String()); len(res.Rows) != 1 || res.Rows[0]["city"] != nil {
		t.Fatalf("rollback: %+v", res.Rows)
	}
}

func TestApplyRespectsReadOnlyAndSafeMode(t *testing.T) {
	cfg := editFixture(t)
	change := []rowChange{{Op: "delete", Key: map[string]any{"id": 1.0}}}
	ro := cfg
	ro.ReadOnly = true
	if w := serveDatabase(t, http.MethodPost, "/database/apply", map[string]any{"connection": ro, "table": "people", "changes": change}); w.Code != http.StatusForbidden {
		t.Fatalf("read-only: HTTP %d", w.Code)
	}
	on := true
	safe := cfg
	safe.SafeMode = &on
	if w := serveDatabase(t, http.MethodPost, "/database/apply", map[string]any{"connection": safe, "table": "people", "changes": change}); w.Code != http.StatusConflict {
		t.Fatalf("safe mode: HTTP %d", w.Code)
	}
	if w := serveDatabase(t, http.MethodPost, "/database/apply", map[string]any{"connection": safe, "table": "people", "changes": change, "confirm": true}); w.Code != 200 {
		t.Fatalf("confirmed: HTTP %d %s", w.Code, w.Body.String())
	}
}

func TestBrowseFiltersSortPagesAndRejectsUnknownColumns(t *testing.T) {
	cfg := editFixture(t)
	browse := func(body map[string]any) browseResponse {
		t.Helper()
		body["connection"], body["table"] = cfg, "people"
		w := serveDatabase(t, http.MethodPost, "/database/browse", body)
		if w.Code != 200 {
			t.Fatalf("HTTP %d: %s", w.Code, w.Body.String())
		}
		return decodeBody[browseResponse](t, w.Body.String())
	}
	or := browse(map[string]any{"match": "or", "filters": []columnFilter{{Column: "age", Op: ">", Value: 80.0}, {Column: "city", Op: "starts", Value: "lon"}}, "sort": []columnSort{{Column: "age", Desc: true}}})
	if len(or.Rows) != 2 || or.Rows[0]["name"] != "Grace" || !or.Table.Editable {
		t.Fatalf("or: %+v %s", or.Rows, or.Statement)
	}
	// Wildcards in the term are literal: 100% matches only the row that contains it.
	lit := browse(map[string]any{"filters": []columnFilter{{Column: "name", Op: "contains", Value: "100%"}}})
	if len(lit.Rows) != 1 {
		t.Fatalf("literal %%: %+v", lit.Rows)
	}
	page := browse(map[string]any{"filters": []columnFilter{{Column: "city", Op: "notnull"}}, "sort": []columnSort{{Column: "id"}}, "limit": 2, "offset": 1})
	if len(page.Rows) != 2 || page.Rows[0]["id"] != 2.0 || !strings.Contains(page.Statement, "LIMIT 2 OFFSET 1") {
		t.Fatalf("page: %+v %s", page.Rows, page.Statement)
	}
	injected := serveDatabase(t, http.MethodPost, "/database/browse", map[string]any{"connection": cfg, "table": "people", "sort": []columnSort{{Column: "id; DROP TABLE people"}}})
	if injected.Code != 400 {
		t.Fatalf("unknown sort column accepted: %d", injected.Code)
	}
	quoted := browse(map[string]any{"filters": []columnFilter{{Column: "name", Op: "=", Value: "x' OR '1'='1"}}})
	if len(quoted.Rows) != 0 {
		t.Fatal("a value must never become SQL")
	}
}

func TestSearchAcrossTablesIsBounded(t *testing.T) {
	cfg := editFixture(t)
	w := serveDatabase(t, http.MethodPost, "/database/search", map[string]any{"connection": cfg, "tables": []string{"people", "logs", "missing"}, "term": "HELS"})
	res := decodeBody[searchResponse](t, w.Body.String())
	if res.Searched != 3 || len(res.Matches) != 1 || res.Matches[0].Table != "people" || len(res.Skipped) != 1 {
		t.Fatalf("search: %+v", res)
	}
	if w := serveDatabase(t, http.MethodPost, "/database/search", map[string]any{"connection": cfg, "tables": []string{"people"}, "term": "a"}); w.Code != 400 {
		t.Fatal("a one-letter term must be refused")
	}
}

func TestBrowseNestedGroups(t *testing.T) {
	cfg := editFixture(t)
	body := map[string]any{"connection": cfg, "table": "people", "match": "and", "filters": []columnFilter{
		{Column: "age", Op: ">", Value: 50},
		{Match: "or", Filters: []columnFilter{{Column: "city", Op: "=", Value: "London"}, {Column: "city", Op: "null"}}},
	}}
	w := serveDatabase(t, http.MethodPost, "/database/browse", body)
	if w.Code != 200 {
		t.Fatalf("HTTP %d: %s", w.Code, w.Body.String())
	}
	result := decodeBody[browseResponse](t, w.Body.String())
	if len(result.Rows) != 1 || result.Rows[0]["name"] != "Grace" {
		t.Fatalf("groups lost precedence: %+v", result.Rows)
	}
	for _, group := range []columnFilter{
		{Match: "or", Filters: []columnFilter{}},
		{Match: "xor", Filters: []columnFilter{{Column: "age", Op: "=", Value: 10}}},
		{Match: "and", Filters: []columnFilter{{Column: "missing", Op: "null"}}},
	} {
		body["filters"] = []columnFilter{group}
		w = serveDatabase(t, http.MethodPost, "/database/browse", body)
		if w.Code != 400 {
			t.Fatalf("invalid group accepted: HTTP %d: %s", w.Code, w.Body.String())
		}
	}
}
