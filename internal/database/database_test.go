package database

import (
	"bytes"
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestSanitizeSQLitePathRejectsRelativeTraversal(t *testing.T) {
	if _, err := SanitizeSQLitePath(filepath.Join("..", "..", "etc", "hosts")); err == nil {
		t.Fatal("expected relative traversal path to be rejected")
	}
}

func TestSanitizeSQLitePathRejectsURI(t *testing.T) {
	if _, err := SanitizeSQLitePath("file:../../etc/hosts?mode=ro"); err == nil {
		t.Fatal("expected SQLite URI DSN to be rejected")
	}
}

func TestSanitizeSQLitePathAllowsAbsolutePath(t *testing.T) {
	input := filepath.Join(t.TempDir(), "app.db")
	got, err := SanitizeSQLitePath(input)
	if err != nil {
		t.Fatalf("expected absolute path to be accepted: %v", err)
	}
	if got != filepath.Clean(input) {
		t.Fatalf("expected cleaned path %q, got %q", filepath.Clean(input), got)
	}
}

func TestSanitizeSQLitePathAllowsInMemory(t *testing.T) {
	got, err := SanitizeSQLitePath(":memory:")
	if err != nil {
		t.Fatalf("expected :memory: to be accepted: %v", err)
	}
	if got != ":memory:" {
		t.Fatalf("expected :memory:, got %q", got)
	}
}

func TestCreateLocalSQLiteCreatesPersistentDatabase(t *testing.T) {
	path, err := createLocalSQLite(t.TempDir(), "project-data")
	if err != nil {
		t.Fatalf("create local SQLite: %v", err)
	}
	if filepath.Base(path) != "project-data.db" {
		t.Fatalf("unexpected database path %q", path)
	}
	db, _, err := openDatabase(dbConnectionRequest{Driver: "sqlite", SQLitePath: path})
	if err != nil {
		t.Fatalf("created database should be openable: %v", err)
	}
	_ = db.Close()
}

func TestCreateLocalSQLiteRejectsUnsafeName(t *testing.T) {
	if _, err := createLocalSQLite(t.TempDir(), "../outside"); err == nil {
		t.Fatal("expected unsafe database name to be rejected")
	}
}

func TestSQLiteQueryHandlerEndToEnd(t *testing.T) {
	path := filepath.Join(t.TempDir(), "studio.db")
	if _, err := createSQLiteFile(path); err != nil {
		t.Fatal(err)
	}
	connection := dbConnectionRequest{Driver: "sqlite", SQLitePath: path}

	run := func(query string, limit int) dbQueryResponse {
		t.Helper()
		body, err := jsonutil.Marshal(dbQueryRequest{Connection: connection, Query: query, Limit: limit, TimeoutMS: 5000, Confirm: true})
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "/database/query", bytes.NewReader(body))
		res := httptest.NewRecorder()
		databaseQueryHandler(res, req)
		if res.Code != http.StatusOK {
			t.Fatalf("query %q failed: %s", query, res.Body.String())
		}
		var result dbQueryResponse
		if err := json.Unmarshal(res.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result
	}

	run(`CREATE TABLE users (id INTEGER PRIMARY KEY, name TEXT NOT NULL)`, 200)
	run(`INSERT INTO users (name) VALUES ('Lorem'), ('Ipsum')`, 200)
	result := run(`SELECT id, name FROM users ORDER BY id`, 1)
	if len(result.Rows) != 1 || result.Rows[0]["name"] != "Lorem" {
		t.Fatalf("expected one limited row, got %#v", result.Rows)
	}
	if !result.Limited {
		t.Fatal("expected auto limit to be reported")
	}
}

func TestMongoRawDocRoundTripKeepsOrderAndTypes(t *testing.T) {
	in := `{"_id":{"$oid":"65a1b2c3d4e5f60718293a4b"},"z":1,"a":{"$numberLong":"7"},"d":{"$numberDouble":"1.0"},"at":{"$date":"2024-01-02T03:04:05Z"}}`
	doc, err := mongoRawDoc(jsonv1.RawMessage(in), nil)
	if err != nil {
		t.Fatal(err)
	}
	out, err := bson.MarshalExtJSON(doc, true, false)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"_id":{"$oid":"65a1b2c3d4e5f60718293a4b"},"z":{"$numberInt":"1"},"a":{"$numberLong":"7"},"d":{"$numberDouble":"1.0"},"at":{"$date":{"$numberLong":"1704164645000"}}}`
	if string(out) != want {
		t.Fatalf("round trip changed document:\n got %s\nwant %s", out, want)
	}
}

func TestExplainQueryModes(t *testing.T) {
	cases := []struct {
		driver, query string
		analyze       bool
		want          string
		wantErr       bool
	}{
		{"postgres", "SELECT 1;", false, "EXPLAIN (FORMAT JSON) SELECT 1", false},
		{"postgres", "select * from t", true, "EXPLAIN (ANALYZE, BUFFERS, FORMAT JSON) select * from t", false},
		{"postgres", "DELETE FROM t WHERE id=1", true, "", true},
		{"mysql", "SELECT 1", true, "EXPLAIN ANALYZE SELECT 1", false},
		{"sqlite", "SELECT 1", false, "EXPLAIN QUERY PLAN SELECT 1", false},
		{"sqlite", "SELECT 1", true, "", true},
	}
	for _, c := range cases {
		got, err := explainQuery(c.driver, c.query, c.analyze)
		if (err != nil) != c.wantErr || got != c.want {
			t.Errorf("explainQuery(%s,%q,%v) = %q, %v", c.driver, c.query, c.analyze, got, err)
		}
	}
}
