package database

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ---------- elasticsearch_result.go ----------

//nolint:gocyclo // linear list of independent assertions
func TestCov2ElasticsearchResultShapes(t *testing.T) {
	// esDecode / esNumbers / esInt.
	if v, err := esDecode([]byte("  ")); err != nil || v != nil {
		t.Fatalf("esDecode blank = %v %v", v, err)
	}
	if _, err := esDecode([]byte("{bad")); err == nil || !strings.Contains(err.Error(), "invalid JSON") {
		t.Fatalf("esDecode bad = %v", err)
	}
	decoded, err := esDecode([]byte(`{"i":42,"f":1.5,"big":9007199254740993,"arr":[1,"x"],"nested":{"n":2}}`))
	if err != nil {
		t.Fatal(err)
	}
	m := decoded.(map[string]any)
	if m["i"] != int64(42) || m["f"] != 1.5 || m["big"] != "9007199254740993" {
		t.Fatalf("esDecode numbers = %#v", m)
	}
	if esInt(int64(3)) != 3 || esInt(float64(4.9)) != 4 || esInt("12") != 12 || esInt("nope") != 0 || esInt(nil) != 0 {
		t.Fatal("esInt variants wrong")
	}
	if esNumbers(json.Number("not-a-number")) != "not-a-number" {
		t.Fatal("esNumbers unparsable number should keep text")
	}

	// esShape: HEAD/nil answer.
	var resp dbQueryResponse
	if err := esShape(nil, http.StatusNoContent, &resp); err != nil || len(resp.Rows) != 1 || resp.Rows[0]["status"] != int64(204) {
		t.Fatalf("esShape nil = %+v %v", resp.Rows, err)
	}
	if len(resp.Columns) != 1 || resp.Columns[0] != "status" {
		t.Fatalf("esShape nil columns = %v", resp.Columns)
	}
	// _cat/... array with a non-object entry skipped.
	resp = dbQueryResponse{}
	if err := esShape([]byte(`[{"index":"a"},2,{"index":"b"}]`), 200, &resp); err != nil || len(resp.Rows) != 2 || resp.Columns[0] != "index" {
		t.Fatalf("esShape cat = %+v %v", resp, err)
	}
	// invalid JSON propagates.
	resp = dbQueryResponse{}
	if err := esShape([]byte("{bad"), 200, &resp); err == nil {
		t.Fatal("esShape bad JSON must fail")
	}

	// Aggregations: bucket aggregation + metric aggregation, sorted by name.
	resp = dbQueryResponse{}
	agg := `{"took":1,"hits":{"total":{"value":0},"hits":[]},"aggregations":{"tags":{"buckets":[{"key":"a","doc_count":2},{"key":"b","doc_count":1}]},"total":{"value":5}}}`
	if err := esShape([]byte(agg), 200, &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Rows) != 3 || resp.Rows[0]["aggregation"] != "tags" || resp.Rows[0]["key"] != "a" || resp.Rows[2]["aggregation"] != "total" || resp.Rows[2]["value"] != int64(5) {
		t.Fatalf("aggregation rows = %+v", resp.Rows)
	}
	if len(resp.Columns) == 0 || resp.Columns[0] != "aggregation" {
		t.Fatalf("aggregation columns = %v", resp.Columns)
	}

	// Search hits with metadata, fields, highlight and source override protection.
	resp = dbQueryResponse{}
	hits := `{"hits":{"total":5,"hits":[{"_index":"logs","_id":"1","_score":1.5,"_version":2,"_seq_no":9,"_primary_term":1,"_source":{"_id":"evil","msg":"a"},"fields":{"n":[1]},"highlight":{"msg":["<em>a</em>"]}}]}}`
	if err := esShape([]byte(hits), 200, &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Rows) != 1 || !resp.Limited {
		t.Fatalf("hit rows = %+v limited=%v", resp.Rows, resp.Limited)
	}
	row := resp.Rows[0]
	if row["_id"] != "1" || row["msg"] != "a" || row["fields"] == nil || row["highlight"] == nil || row["_seq_no"] != int64(9) {
		t.Fatalf("hit row = %#v", row)
	}

	// Same hits with total as object and no artificial limit.
	resp = dbQueryResponse{}
	totalObj := `{"hits":{"total":{"value":1,"relation":"eq"},"hits":[{"_index":"x","_id":"1"}]}}`
	if err := esShape([]byte(totalObj), 200, &resp); err != nil || resp.Limited || len(resp.Rows) != 1 {
		t.Fatalf("total object = %+v limited=%v err=%v", resp.Rows, resp.Limited, err)
	}

	// _bulk with an error item and errors=false (still warns because failed > 0).
	resp = dbQueryResponse{}
	bulk := `{"errors":false,"items":[{"index":{"_index":"logs","_id":"1","status":201,"result":"created"}},{"delete":{"_index":"logs","_id":"2","status":404,"error":{"type":"not_found","reason":"missing"}}}]}`
	if err := esShape([]byte(bulk), 200, &resp); err != nil {
		t.Fatal(err)
	}
	if resp.RowsAffected != 1 || !strings.Contains(resp.Warning, "1 of 2") || len(resp.Rows) != 2 || resp.Rows[1]["error"] != "not_found: missing" {
		t.Fatalf("bulk = %+v", resp)
	}

	// _bulk fully successful with errors=true warns.
	resp = dbQueryResponse{}
	if err := esShape([]byte(`{"errors":true,"items":[{"index":{"_index":"i","_id":"1","status":201,"result":"created"}}]}`), 200, &resp); err != nil || resp.RowsAffected != 1 || !strings.Contains(resp.Warning, "0 of 1") {
		t.Fatalf("bulk success errors flag = %+v %v", resp, err)
	}

	// _count with _shards.
	resp = dbQueryResponse{}
	if err := esShape([]byte(`{"count":7,"_shards":{"total":1}}`), 200, &resp); err != nil || len(resp.Rows) != 1 || resp.Rows[0]["count"] != int64(7) {
		t.Fatalf("count = %+v %v", resp, err)
	}

	// Single-document write results.
	for _, result := range []string{"created", "updated", "deleted"} {
		resp = dbQueryResponse{}
		if err := esShape([]byte(`{"result":"`+result+`","_id":"1"}`), 200, &resp); err != nil || resp.RowsAffected != 1 {
			t.Fatalf("result %s = %+v %v", result, resp, err)
		}
	}
	resp = dbQueryResponse{}
	if err := esShape([]byte(`{"result":"noop"}`), 200, &resp); err != nil || resp.RowsAffected != 0 {
		t.Fatalf("result noop = %+v %v", resp, err)
	}

	// _delete_by_query with failures.
	resp = dbQueryResponse{}
	if err := esShape([]byte(`{"deleted":3,"updated":1,"failures":[{"cause":"conflict"}]}`), 200, &resp); err != nil || resp.RowsAffected != 4 || !strings.Contains(resp.Warning, "1 documents failed") {
		t.Fatalf("delete_by_query = %+v %v", resp, err)
	}

	// Raw object answer: columns ordered with metadata first, rest sorted.
	resp = dbQueryResponse{}
	if err := esShape([]byte(`{"z":1,"_index":"i","name":"n","action":"a"}`), 200, &resp); err != nil {
		t.Fatal(err)
	}
	wantCols := []string{"action", "_index", "name", "z"}
	if len(resp.Columns) != len(wantCols) {
		t.Fatalf("raw columns = %v", resp.Columns)
	}
	for i, c := range wantCols {
		if resp.Columns[i] != c {
			t.Fatalf("raw columns = %v want %v", resp.Columns, wantCols)
		}
	}
}

// ---------- elasticsearch.go ----------

func TestCov2ElasticsearchPingAndErrors(t *testing.T) {
	// esError formatting.
	plain := esError{Status: 500}.Error()
	if plain != "Elasticsearch 500" {
		t.Fatalf("plain esError = %q", plain)
	}
	withType := esError{Status: 400, Type: "bad_request"}.Error()
	if withType != "Elasticsearch 400 bad_request" {
		t.Fatalf("typed esError = %q", withType)
	}
	mapping := esError{Status: 400, Type: "illegal_argument_exception", Reason: "mapper [n] cannot change"}.Error()
	if !strings.Contains(mapping, "cannot change type") {
		t.Fatalf("mapping esError = %q", mapping)
	}
	otherArg := esError{Status: 400, Type: "illegal_argument_exception", Reason: "other"}.Error()
	if strings.Contains(otherArg, "cannot change type") {
		t.Fatalf("non-mapping illegal_argument = %q", otherArg)
	}
	conflict := esError{Status: 409, Type: "version_conflict_engine_exception"}.Error()
	if !strings.Contains(conflict, "reload it") {
		t.Fatalf("conflict esError = %q", conflict)
	}

	// esErrorFrom: old plain-string error.
	err := esErrorFrom(400, []byte(`{"error":"plain error"}`))
	var ee esError
	if !errors.As(err, &ee) || ee.Reason != "plain error" {
		t.Fatalf("plain error body = %v", err)
	}
	err = esErrorFrom(500, []byte(`not json`))
	if !errors.As(err, &ee) || ee.Status != 500 {
		t.Fatalf("non-json error body = %v", err)
	}

	// ping variants against a local server.
	mux := http.NewServeMux()
	var pingBody string
	var pingStatus int
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			w.WriteHeader(http.StatusUnauthorized)
		}
		if pingStatus != 0 {
			w.WriteHeader(pingStatus)
		}
		_, _ = io.WriteString(w, pingBody)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	client, err := openElasticsearch(dbConnectionRequest{DSN: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	pingBody, pingStatus = `{"version":{"number":"8.15.3"}}`, 0
	if err := client.ping(ctx); err != nil {
		t.Fatalf("ping 8.x = %v", err)
	}
	pingBody = `{"version":{"number":"6.8.0"}}`
	if err := client.ping(ctx); err == nil || !strings.Contains(err.Error(), "not supported") {
		t.Fatalf("ping old = %v", err)
	}
	pingBody = `{"version":{"number":"7.10.0","distribution":"opensearch"}}`
	if err := client.ping(ctx); err == nil || !strings.Contains(err.Error(), "not supported") {
		t.Fatalf("ping opensearch = %v", err)
	}
	pingBody = `not json`
	if err := client.ping(ctx); err == nil || !strings.Contains(err.Error(), "did not answer") {
		t.Fatalf("ping invalid = %v", err)
	}
	pingBody, pingStatus = `{"error":{"type":"server_error","reason":"boom"}}`, http.StatusInternalServerError
	if err := client.ping(ctx); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("ping 500 = %v", err)
	}

	// do: 404 without error object is an answer; 404 with error object fails.
	pingStatus = http.StatusNotFound
	pingBody = `{"result":"not_found"}`
	if status, data, err := client.do(ctx, http.MethodDelete, "/idx/_doc/1", nil, false); err != nil || status != 404 || !strings.Contains(string(data), "not_found") {
		t.Fatalf("do 404 answer = %d %q %v", status, data, err)
	}
	pingBody = `{"error":{"type":"index_not_found_exception","reason":"no such index"}}`
	if _, _, err := client.do(ctx, http.MethodGet, "/idx/_doc/1", nil, false); err == nil || !strings.Contains(err.Error(), "index_not_found") {
		t.Fatalf("do 404 error = %v", err)
	}
	if _, _, err := client.do(ctx, http.MethodGet, "/bad\npath", nil, false); err == nil {
		t.Fatal("invalid method/path must fail")
	}
	// do with auth header, JSON body and NDJSON body.
	pingStatus = 0
	pingBody = `{}`
	if _, _, err := client.do(ctx, http.MethodPost, "/idx/_search", []byte(`{"a":1}`), false); err != nil {
		t.Fatal(err)
	}
	if _, _, err := client.do(ctx, http.MethodPost, "/_bulk", []byte("{}\n"), true); err != nil {
		t.Fatal(err)
	}
	// Unreachable server returns transport error.
	closed := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	closed.Close()
	badClient, _ := openElasticsearch(dbConnectionRequest{DSN: closed.URL})
	if _, _, err := badClient.do(ctx, http.MethodGet, "/", nil, false); err == nil {
		t.Fatal("closed server must fail")
	}

	// openElasticsearch error branches.
	if _, err := openElasticsearch(dbConnectionRequest{DSN: "ftp://x"}); err == nil {
		t.Fatal("ftp scheme must fail")
	}
	if _, err := openElasticsearch(dbConnectionRequest{DSN: "http://"}); err == nil {
		t.Fatal("empty host must fail")
	}
	if _, err := openElasticsearch(dbConnectionRequest{Host: "127.0.0.1", Port: 1, SSLMode: "require", TLSCAFile: filepath.Join(t.TempDir(), "missing.pem")}); err == nil {
		t.Fatal("missing TLS file must fail")
	}
	defaults, err := openElasticsearch(dbConnectionRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if defaults.base.Host != "127.0.0.1:9200" || defaults.base.Scheme != "http" {
		t.Fatalf("default es base = %s", defaults.base)
	}
}

func TestCov2ElasticsearchBodyAndRunPaths(t *testing.T) {
	// esBody variants.
	body, ndjson, err := esBody(nil, true, 50)
	if err != nil || ndjson || string(body) != `{"size":50}` {
		t.Fatalf("esBody empty search = %q %v %v", body, ndjson, err)
	}
	body, ndjson, err = esBody([]byte(`null`), false, 50)
	if err != nil || ndjson || body != nil {
		t.Fatalf("esBody null = %q %v %v", body, ndjson, err)
	}
	body, ndjson, err = esBody([]byte(`[{"index":{"_id":"1"}},{"a":1}]`), false, 0)
	if err != nil || !ndjson || strings.Count(string(body), "\n") != 2 {
		t.Fatalf("esBody array = %q %v %v", body, ndjson, err)
	}
	if _, _, err := esBody([]byte(`[{bad`), false, 0); err == nil {
		t.Fatal("esBody bad array must fail")
	}
	body, ndjson, err = esBody([]byte(`{"query":{"match_all":{}}}`), true, 10)
	if err != nil || ndjson || !strings.Contains(string(body), `"size":10`) {
		t.Fatalf("esBody search default size = %s %v %v", body, ndjson, err)
	}
	body, _, err = esBody([]byte(`{"size":2}`), true, 10)
	if err != nil || strings.Contains(string(body), `"size":10`) {
		t.Fatalf("esBody explicit size = %s %v", body, err)
	}
	if _, _, err := esBody([]byte(`"not-an-object"`), true, 10); err == nil {
		t.Fatal("esBody non-object search body must fail")
	}

	ctx := context.Background()
	// runElasticsearchQuery validation paths.
	if _, err := runElasticsearchQuery(ctx, dbQueryRequest{Query: "{bad"}); err == nil || !strings.Contains(err.Error(), "queries are JSON") {
		t.Fatalf("bad query JSON = %v", err)
	}
	if _, err := runElasticsearchQuery(ctx, dbQueryRequest{Query: `{"path":"/_search"}`, Explain: true}); err == nil || !strings.Contains(err.Error(), "profile") {
		t.Fatalf("explain = %v", err)
	}
	if _, err := runElasticsearchQuery(ctx, dbQueryRequest{Query: `{"method":"POST","path":"/_bulk"}`}); !errors.Is(err, errConfirmES) {
		t.Fatalf("strict without confirm = %v", err)
	}
	if _, err := runElasticsearchQuery(ctx, dbQueryRequest{Query: `{"path":"/a/_search"}`, Connection: dbConnectionRequest{DSN: "ftp://x"}}); err == nil {
		t.Fatal("bad target must fail")
	}

	var calls []string
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path+" ct="+r.Header.Get("Content-Type"))
		_, _ = io.WriteString(w, `{"result":"deleted"}`)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	client, err := openElasticsearch(dbConnectionRequest{DSN: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	h := &connectionHandle{es: client}

	// Empty method with body defaults to POST; handle is reused.
	resp, err := runElasticsearchQuery(ctx, dbQueryRequest{handle: h, Query: `{"path":"/idx/_doc/1","body":{"a":1}}`})
	if err != nil || resp.StatementType != "ES POST" || resp.RowsAffected != 1 {
		t.Fatalf("default POST = %+v %v", resp, err)
	}
	// Empty method without body defaults to GET.
	if resp, err = runElasticsearchQuery(ctx, dbQueryRequest{handle: h, Query: `{"path":"/idx/_doc/1"}`}); err != nil || resp.StatementType != "ES GET" {
		t.Fatalf("default GET = %+v %v", resp, err)
	}
	// Mapping write adds warning.
	resp, err = runElasticsearchQuery(ctx, dbQueryRequest{handle: h, Confirm: true, Query: `{"method":"PUT","path":"/idx/_mapping","body":{"properties":{}}}`})
	if err != nil || resp.Warning == "" {
		t.Fatalf("mapping warning = %+v %v", resp, err)
	}
	if len(calls) != 3 || !strings.Contains(calls[0], "ct=application/json") {
		t.Fatalf("calls = %v", calls)
	}
}

// ---------- oracle.go via sqlite stand-in + helpers ----------

func TestCov2OracleHelpersAndScriptViaSQLite(t *testing.T) {
	// DSN edge cases.
	u := oracleDSN(dbConnectionRequest{DSN: " custom://dsn "})
	if u != "custom://dsn" {
		t.Fatalf("dsn passthrough = %q", u)
	}
	parsed, err := url.Parse(oracleDSN(dbConnectionRequest{}))
	if err != nil || parsed.Host != "127.0.0.1:1521" {
		t.Fatalf("default oracle dsn = %v %v", parsed, err)
	}
	parsed, _ = url.Parse(oracleDSN(dbConnectionRequest{Host: "db", Port: 1522, Database: "svc", SSLMode: "verify-full", Options: "?foo=bar"}))
	if parsed.Query().Get("SSL") != "true" || parsed.Query().Get("FOO") != "bar" || parsed.Query().Get("SSL VERIFY") != "" {
		t.Fatalf("verify-full dsn = %s", parsed.Redacted())
	}
	parsed, _ = url.Parse(oracleDSN(dbConnectionRequest{Host: "db", Database: "svc", SSLMode: "require"}))
	if parsed.Query().Get("SSL") != "true" || parsed.Query().Get("SSL VERIFY") != "false" {
		t.Fatalf("require dsn = %s", parsed.Redacted())
	}
	// SID empties the service name; malformed options are ignored.
	sid, _ := url.Parse(oracleDSN(dbConnectionRequest{Host: "db", Database: "svc", Options: "SID=ORCL&foo=bar"}))
	if !strings.Contains(sid.Redacted(), "SID=ORCL") || sid.Path != "/" || sid.Query().Get("FOO") != "bar" {
		t.Fatalf("sid options = %s", sid.Redacted())
	}
	badOpts, _ := url.Parse(oracleDSN(dbConnectionRequest{Host: "db", Database: "svc", Options: "bad=%zz"}))
	if badOpts.Query().Get("PROGRAM") != "adOmnia" || badOpts.Query().Get("BAD") != "" {
		t.Fatalf("malformed options should be ignored: %s", badOpts.Redacted())
	}

	// splitOracleScript edge cases.
	if got := splitOracleScript("  ;  "); len(got) != 0 {
		t.Fatalf("empty script = %q", got)
	}
	got := splitOracleScript("SELECT 1;\nSELECT 2\n/\nBEGIN NULL; END;\n/\n")
	if len(got) != 3 || got[1] != "SELECT 2" || got[2] != "BEGIN NULL; END;" {
		t.Fatalf("split edge = %q", got)
	}
	if !isPLSQL("declare x number; begin null; end;") || isPLSQL("SELECT 1 FROM dual") {
		t.Fatal("isPLSQL wrong")
	}
	// Trigger returns no binds; duplicate case-insensitive bind is only emitted once.
	if args, err := oracleBinds("CREATE OR REPLACE TRIGGER t BEFORE INSERT ON x BEGIN :NEW.a := 1; END;", nil); err != nil || args != nil {
		t.Fatalf("trigger binds = %v %v", args, err)
	}
	args, err := oracleBinds("SELECT :x, :X FROM dual", map[string]string{"x": "1"})
	if err != nil || len(args) != 1 {
		t.Fatalf("case-insensitive dedupe = %v %v", args, err)
	}

	// runOracleScript / runSessionStatement through a SQLite connection.
	cfg := sqliteWith(t, "oracle_standin.db")
	resp, err := runOracleQuery(context.Background(), dbQueryRequest{
		Connection: cfg, Confirm: true, TimeoutMS: 5000,
		Query: `CREATE TABLE t (id INTEGER, name TEXT);
INSERT INTO t VALUES (1, 'a');
SELECT id, name FROM t;
COMMIT;
INSERT INTO t VALUES (2, 'b');
ROLLBACK;
SELECT id, name FROM t ORDER BY id`,
	})
	if err != nil {
		t.Fatalf("oracle script on sqlite = %v", err)
	}
	if resp.Driver != "oracle" || resp.StatementType != "BATCH" || len(resp.Rows) != 1 || resp.Rows[0]["name"] != "a" {
		t.Fatalf("oracle script resp = %+v", resp)
	}

	// Single statement keeps its own type, DML RowsAffected is reported.
	resp, err = runOracleQuery(context.Background(), dbQueryRequest{Connection: cfg, Confirm: true, Query: "INSERT INTO t VALUES (3, 'c')"})
	if err != nil || resp.StatementType != "INSERT" || resp.RowsAffected != 1 {
		t.Fatalf("single insert = %+v %v", resp, err)
	}
	// Statement error is annotated with its 1-based index in a multi-statement script.
	if _, err := runOracleQuery(context.Background(), dbQueryRequest{Connection: cfg, Confirm: true, Query: "SELECT 1;\nSELECT * FROM missing_table"}); err == nil || !strings.Contains(err.Error(), "statement 2") {
		t.Fatalf("multi statement error = %v", err)
	}
	if _, err := runOracleQuery(context.Background(), dbQueryRequest{Connection: cfg, Confirm: true, Query: "SELECT * FROM missing_table"}); err == nil {
		t.Fatal("single statement error must fail")
	}
	// Explain path returns the driver error from the EXPLAIN PLAN statement (sqlite does not support it).
	if resp, err := runOracleQuery(context.Background(), dbQueryRequest{Connection: cfg, Query: "SELECT 1", Explain: true}); err == nil {
		t.Fatalf("explain on sqlite unexpectedly succeeded: +%v", resp)
	}
	// A closed local Oracle port fails at db.Conn without a server.
	if _, err := runOracleQuery(context.Background(), dbQueryRequest{
		Connection: dbConnectionRequest{Driver: "oracle", Host: "127.0.0.1", Port: 1, Database: "svc", User: "u", Password: "p", Options: "TIMEOUT=1"},
		Query:      "SELECT 1 FROM dual", Confirm: true, TimeoutMS: 2000,
	}); err == nil {
		t.Fatal("oracle unreachable must fail")
	}
}

// ---------- sqlite.go ----------

func TestCov2SQLiteDSNBackupAndHandler(t *testing.T) {
	if got := sqliteDSN(":memory:", false); !strings.HasPrefix(got, ":memory:?") {
		t.Fatalf("memory dsn = %q", got)
	}
	if got := sqliteDSN(":memory:", true); !strings.Contains(got, "mode=ro") || !strings.Contains(got, "query_only") {
		t.Fatalf("memory ro dsn = %q", got)
	}
	if got := sqliteDSN("relative/file.db", false); !strings.HasPrefix(got, "file:///") {
		t.Fatalf("relative dsn = %q", got)
	}

	if _, err := createSQLiteFile(":memory:"); err == nil {
		t.Fatal("memory path cannot be created as file")
	}
	if _, err := createSQLiteFile("relative.db"); err == nil {
		t.Fatal("relative path must fail")
	}
	nested := filepath.Join(t.TempDir(), "a", "b", "nested.db")
	if p, err := createSQLiteFile(nested); err != nil || p != filepath.Clean(nested) {
		t.Fatalf("nested create = %q %v", p, err)
	}

	src := sqliteWith(t, "source.db", `CREATE TABLE items (id INTEGER)`, `INSERT INTO items VALUES (1)`)
	// Invalid backup targets.
	if _, err := backupSQLite(src, "relative.db"); err == nil {
		t.Fatal("relative backup target must fail")
	}
	if _, err := backupSQLite(src, ":memory:"); err == nil {
		t.Fatal("memory backup target must fail")
	}
	if _, err := backupSQLite(src, filepath.Join(t.TempDir(), "backup.txt")); err == nil {
		t.Fatal("wrong extension must fail")
	}
	targetDup := filepath.Join(t.TempDir(), "exists.db")
	if err := os.WriteFile(targetDup, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := backupSQLite(src, targetDup); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("existing backup target = %v", err)
	}
	// DSN fallback source.
	dsnCfg := dbConnectionRequest{SQLitePath: "", DSN: src.SQLitePath}
	if out, err := backupSQLite(dsnCfg, ""); err != nil || !strings.Contains(filepath.Base(out), "-backup-") {
		t.Fatalf("dsn fallback default name = %q %v", out, err)
	}
	if _, err := backupSQLite(dbConnectionRequest{SQLitePath: "relative.db"}, filepath.Join(t.TempDir(), "x.db")); err == nil {
		t.Fatal("invalid source must fail")
	}
	if _, err := backupSQLite(dbConnectionRequest{SQLitePath: filepath.Join(t.TempDir(), "missing.db")}, filepath.Join(t.TempDir(), "x.db")); err == nil {
		t.Fatal("missing source must fail")
	}

	// databaseSQLiteBackupHandler.
	openSavedConnections(t)
	w := serveDatabase(t, http.MethodGet, "/database/sqlite/backup", nil)
	if w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("backup handler GET = %d", w.Code)
	}
	w = serveDatabase(t, http.MethodPost, "/database/sqlite/backup", "{")
	if w.Code != http.StatusBadRequest {
		t.Fatalf("backup handler bad json = %d", w.Code)
	}
	w = serveDatabase(t, http.MethodPost, "/database/sqlite/backup", map[string]any{"connectionId": "missing"})
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "saved connection not found") {
		t.Fatalf("backup handler missing saved = %d %s", w.Code, w.Body.String())
	}
	w = serveDatabase(t, http.MethodPost, "/database/sqlite/backup", map[string]any{"connection": dbConnectionRequest{Driver: "postgres"}})
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "SQLite connections") {
		t.Fatalf("backup handler non-sqlite = %d %s", w.Code, w.Body.String())
	}
	backupTarget := filepath.Join(t.TempDir(), "handler-backup.db")
	w = serveDatabase(t, http.MethodPost, "/database/sqlite/backup", map[string]any{"connection": src, "target": backupTarget})
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"ok":true`) {
		t.Fatalf("backup handler success = %d %s", w.Code, w.Body.String())
	}
	if _, err := os.Stat(backupTarget); err != nil {
		t.Fatalf("backup file missing: %v", err)
	}
	w = serveDatabase(t, http.MethodPost, "/database/sqlite/backup", map[string]any{"connection": src, "target": backupTarget})
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "already exists") {
		t.Fatalf("backup handler duplicate target = %d %s", w.Code, w.Body.String())
	}
}

// ---------- database.go handlers ----------

func TestCov2DatabaseQueryHandlerAndStreaming(t *testing.T) {
	openSavedConnections(t)
	cfg := sqliteWith(t, "handler.db", `CREATE TABLE t (id INTEGER, name TEXT)`, `INSERT INTO t VALUES (1, 'a')`,
		`WITH RECURSIVE n(x) AS (SELECT 1 UNION ALL SELECT x+1 FROM n WHERE x < 99) INSERT INTO t SELECT x, 'row' FROM n`)

	w := serveDatabase(t, http.MethodGet, "/database/query", nil)
	if w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("query GET = %d", w.Code)
	}
	w = serveDatabase(t, http.MethodPost, "/database/query", "{")
	if w.Code != http.StatusBadRequest {
		t.Fatalf("query bad json = %d", w.Code)
	}
	w = serveDatabase(t, http.MethodPost, "/database/query", map[string]any{"connection": cfg, "query": "   "})
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "query is empty") {
		t.Fatalf("query empty = %d %s", w.Code, w.Body.String())
	}
	w = serveDatabase(t, http.MethodPost, "/database/query", map[string]any{"connection": dbConnectionRequest{Driver: "nope"}, "query": "SELECT 1"})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("query bad engine = %d", w.Code)
	}
	w = serveDatabase(t, http.MethodPost, "/database/query", map[string]any{"connectionId": "missing", "query": "SELECT 1"})
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "saved connection not found") {
		t.Fatalf("query missing saved = %d %s", w.Code, w.Body.String())
	}
	// Invalid variables JSON is rejected by prepareConnection.
	w = serveDatabase(t, http.MethodPost, "/database/query", map[string]any{
		"connection": dbConnectionRequest{Driver: "sqlite", SQLitePath: cfg.SQLitePath, Variables: "{bad"},
		"query":      "SELECT 1",
	})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("query invalid variables = %d %s", w.Code, w.Body.String())
	}
	// Safe Mode confirmation is a 409.
	w = serveDatabase(t, http.MethodPost, "/database/query", map[string]any{"connection": cfg, "query": "DROP TABLE t"})
	if w.Code != http.StatusConflict {
		t.Fatalf("query confirmation = %d %s", w.Code, w.Body.String())
	}
	// Read-only connection refuses writes with 403.
	ro := cfg
	ro.ReadOnly = true
	w = serveDatabase(t, http.MethodPost, "/database/query", map[string]any{"connection": ro, "query": "INSERT INTO t VALUES (2, 'b')"})
	if w.Code != http.StatusForbidden {
		t.Fatalf("query read-only = %d %s", w.Code, w.Body.String())
	}
	// Variables are merged into the connection.
	w = serveDatabase(t, http.MethodPost, "/database/query", map[string]any{"connection": cfg, "query": "SELECT * FROM t", "variables": map[string]string{"a": "b"}})
	if w.Code != http.StatusOK {
		t.Fatalf("query with variables = %d %s", w.Code, w.Body.String())
	}

	// Streaming success.
	reqBody := strings.NewReader(`{"connection":{"driver":"sqlite","sqlitePath":` + quoteJSON(cfg.SQLitePath) + `},"query":"SELECT * FROM t"}`)
	req := httptest.NewRequest(http.MethodPost, "/database/query", reqBody)
	req.Header.Set("Accept", "application/x-ndjson")
	rec := httptest.NewRecorder()
	mux := http.NewServeMux()
	RegisterHandlers(mux)
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/x-ndjson" {
		t.Fatalf("streaming status = %d ct=%q body=%s", rec.Code, rec.Header().Get("Content-Type"), rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"done"`) || !strings.Contains(rec.Body.String(), `"rows"`) {
		t.Fatalf("streaming body = %s", rec.Body.String())
	}

	// Streaming query that fails before the first batch falls back to a plain error response.
	req = httptest.NewRequest(http.MethodPost, "/database/query", strings.NewReader(`{"connection":{"driver":"sqlite","sqlitePath":`+quoteJSON(cfg.SQLitePath)+`},"query":"SELECT * FROM missing_table"}`))
	req.Header.Set("Accept", "application/x-ndjson")
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("streaming error status = %d %s", rec.Code, rec.Body.String())
	}

	// runSQLQuery analyze/explain on sqlite.
	if resp, err := runSQLQuery(context.Background(), dbQueryRequest{Connection: cfg, Query: "SELECT * FROM t", Explain: true}); err != nil || resp.Explain != "plan" {
		t.Fatalf("sqlite explain = %+v %v", resp, err)
	}

	// databaseCreateLocalSQLiteHandler branches.
	if w := serveDatabase(t, http.MethodGet, "/database/sqlite/create-local", nil); w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("create-local GET = %d", w.Code)
	}
	if w := serveDatabase(t, http.MethodPost, "/database/sqlite/create-local", "{"); w.Code != http.StatusBadRequest {
		t.Fatalf("create-local bad json = %d", w.Code)
	}
	if w := serveDatabase(t, http.MethodPost, "/database/sqlite/create-local", map[string]any{"path": "relative.db"}); w.Code != http.StatusBadRequest {
		t.Fatalf("create-local relative = %d", w.Code)
	}
	newPath := filepath.Join(t.TempDir(), "created.db")
	if w := serveDatabase(t, http.MethodPost, "/database/sqlite/create-local", map[string]any{"path": newPath}); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"ok":true`) {
		t.Fatalf("create-local path = %d %s", w.Code, w.Body.String())
	}
	if w := serveDatabase(t, http.MethodPost, "/database/sqlite/create-local", map[string]any{"name": "bad name!"}); w.Code != http.StatusBadRequest {
		t.Fatalf("create-local invalid name = %d %s", w.Code, w.Body.String())
	}
}

func quoteJSON(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// ---------- backup.go extra paths ----------

func TestCov2BackupLogicalAndNativeSQLite(t *testing.T) {
	ctx := context.Background()
	cfg := editFixture(t)
	folder := t.TempDir()

	// Logical backup with real tables exercises logicalDump / dumpRows / DDL.
	res, err := runBackup(ctx, dbQueryRequest{Connection: cfg}, "logical-full", backupOptions{Folder: folder, Kind: "logical"})
	if err != nil || res.Path == "" || res.Manifest.Tables < 2 || res.Manifest.SHA256 == "" {
		t.Fatalf("logical backup = %+v %v", res, err)
	}
	content := string(mustRead(t, res.Path))
	if !strings.Contains(content, "INSERT INTO") || !strings.Contains(content, "people") {
		t.Fatalf("logical dump content = %s", content)
	}
	man, err := readManifest(res.Path)
	if err != nil || man.Kind != "logical" || man.Tables < 2 {
		t.Fatalf("logical manifest = %+v %v", man, err)
	}

	// Native SQLite backup (uncompressed -> integrity_check verified).
	res, err = runBackup(ctx, dbQueryRequest{Connection: cfg}, "native-plain", backupOptions{Folder: folder, Kind: "native"})
	if err != nil || !strings.Contains(res.Verified, "integrity_check") || !strings.Contains(res.Verified, "SHA-256") {
		t.Fatalf("native sqlite backup = %+v %v", res, err)
	}
	// Native SQLite backup compressed.
	res, err = runBackup(ctx, dbQueryRequest{Connection: cfg}, "native-gz", backupOptions{Folder: folder, Kind: "native", Compress: true})
	if err != nil || !strings.Contains(res.Verified, "gzip stream") || !strings.HasSuffix(res.Path, ".db.gz") {
		t.Fatalf("compressed native sqlite backup = %+v %v", res, err)
	}

	// Retention removes older files matching the same prefix.
	retFolder := t.TempDir()
	old := filepath.Join(retFolder, "ret-20200101-000000.sql")
	if err := os.WriteFile(old, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeManifest(old, backupManifest{File: filepath.Base(old)}); err != nil {
		t.Fatal(err)
	}
	res, err = runBackup(ctx, dbQueryRequest{Connection: cfg}, "ret", backupOptions{Folder: retFolder, Kind: "logical", Retention: 1})
	if err != nil || len(res.Removed) != 1 || res.Removed[0] != filepath.Base(old) {
		t.Fatalf("retention backup = %+v %v", res, err)
	}

	// cliConfig: invalid stored variables fail safely.
	if _, _, err := cliConfig(ctx, dbQueryRequest{Connection: dbConnectionRequest{Driver: "sqlite", Variables: "{bad"}}); err == nil {
		t.Fatal("cliConfig invalid variables must fail")
	}
	if _, closeFn, err := cliConfig(ctx, dbQueryRequest{Connection: cfg}); err != nil {
		t.Fatalf("cliConfig sqlite = %v", err)
	} else {
		closeFn()
	}
	// runBackup error: resolve credentials fails before writing.
	if _, err := runBackup(ctx, dbQueryRequest{Connection: dbConnectionRequest{Driver: "sqlite", Variables: "{bad"}}, "x", backupOptions{Folder: folder}); err == nil {
		t.Fatal("runBackup with bad variables must fail")
	}
	// Empty folder fails.
	if _, err := runBackup(ctx, dbQueryRequest{Connection: cfg}, "x", backupOptions{Folder: ""}); err == nil {
		t.Fatal("empty folder must fail")
	}
	// serverVersion on a broken connection is best effort empty.
	if got := serverVersion(ctx, dbQueryRequest{Connection: dbConnectionRequest{Driver: "sqlite", SQLitePath: filepath.Join(t.TempDir(), "missing.db")}}, "sqlite"); got != "" {
		t.Fatalf("broken serverVersion = %q", got)
	}
	// estimateSize on missing sqlite file returns 0.
	if got := estimateSize(ctx, dbQueryRequest{}, dbConnectionRequest{SQLitePath: filepath.Join(t.TempDir(), "missing.db")}, "sqlite"); got != 0 {
		t.Fatalf("missing estimateSize = %d", got)
	}
	// verifyBackup checksum mismatch.
	badTarget := filepath.Join(t.TempDir(), "tampered.sql")
	if err := os.WriteFile(badTarget, []byte("SELECT 1;\n-- adOmnia backup completed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	size, sum, _ := fileDigest(badTarget)
	if _, err := verifyBackup(ctx, badTarget, backupManifest{Kind: "logical", Size: size + 1, SHA256: sum}); err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Fatalf("checksum mismatch = %v", err)
	}
	// applyRetention with unreadable/missing backup still cleans the manifest and reports nothing.
	retDir2 := t.TempDir()
	strayManifest := filepath.Join(retDir2, "p-20200101-000000.sql.manifest.json")
	if err := os.WriteFile(strayManifest, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if removed := applyRetention(retDir2, "p", 0); len(removed) != 0 {
		t.Fatalf("retention keep 0 = %v", removed)
	}
	// remove old one via keep=0? keep <= 0 keeps all; use keep=1 with two entries where older file is missing.
	strayManifest2 := filepath.Join(retDir2, "p-20200102-000000.sql.manifest.json")
	if err := os.WriteFile(strayManifest2, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if removed := applyRetention(retDir2, "p", 1); len(removed) != 0 {
		t.Fatalf("missing backup should not be reported removed: %v", removed)
	}
	if _, err := os.Stat(strayManifest); !os.IsNotExist(err) {
		t.Fatal("stray manifest should be removed")
	}
}

// ---------- cassandra.go extra branches ----------

func TestCov2CassandraOpenConfigErrors(t *testing.T) {
	// Exercise option branches with an unreachable local port so no server is needed.
	dead := dbConnectionRequest{
		Driver: "cassandra", Host: " 127.0.0.1 , , 127.0.0.1 ", Port: 1, Database: "ks",
		User: "u", Password: "p", Options: "?datacenter=dc1&consistency=LOCAL_QUORUM",
		ConnectTimeoutMS: 1000, SSLMode: "disable",
	}
	if _, err := openCassandra(dead); err == nil {
		t.Fatal("unreachable cassandra must fail")
	}
	dead.Options = "consistency=ONE"
	dead.Host = ""
	dead.Port = 0
	dead.ConnectTimeoutMS = 1000
	if _, err := openCassandra(dead); err == nil {
		t.Fatal("unreachable default host cassandra must fail")
	}
	if _, err := runCassandraQuery(context.Background(), dbQueryRequest{
		Connection: dead, Query: "SELECT * FROM t", TimeoutMS: 1000,
	}); err == nil {
		t.Fatal("runCassandraQuery without session must fail at connect")
	}
}
