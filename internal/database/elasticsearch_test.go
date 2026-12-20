package database

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestElasticsearchClassify(t *testing.T) {
	cases := []struct {
		method, path        string
		destructive, strict bool
	}{
		{"GET", "/logs/_search", false, false},
		{"POST", "/logs/_search?typed_keys", false, false},
		{"POST", "/logs/_count", false, false},
		{"PUT", "/logs/_doc/1", true, false},
		{"POST", "/logs/_update/1", true, false},
		{"DELETE", "/logs/_doc/1", true, true},
		{"DELETE", "/logs", true, true},
		{"POST", "/logs/_delete_by_query", true, true},
		{"POST", "/_bulk", true, true},
		{"PUT", "/logs/_mapping", true, true},
	}
	for _, c := range cases {
		if d, s := esClassify(c.method, c.path); d != c.destructive || s != c.strict {
			t.Errorf("%s %s = %v/%v", c.method, c.path, d, s)
		}
	}
}

func TestElasticsearchClientStaysOnCluster(t *testing.T) {
	client, err := openElasticsearch(dbConnectionRequest{DSN: "http://elastic:secret@127.0.0.1:9200/prefix"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(client.auth, "Basic ") {
		t.Fatal("credentials in the URL were not moved to the header")
	}
	if got, _ := client.resolve("/logs/_search?q=x"); got != "http://127.0.0.1:9200/prefix/logs/_search?q=x" {
		t.Fatalf("resolve = %q", got)
	}
	for _, bad := range []string{"http://evil/x", "//evil/x", "logs", "/a/../../x"} {
		if _, err := client.resolve(bad); err == nil {
			t.Fatalf("path %q escaped the cluster", bad)
		}
	}
	apiKey, _ := openElasticsearch(dbConnectionRequest{Host: "es", Password: "a2V5", SSLMode: "verify-full"})
	if apiKey.auth != "ApiKey a2V5" || apiKey.base.Scheme != "https" {
		t.Fatalf("api key client = %q %s", apiKey.auth, apiKey.base)
	}
}

// fakeES answers like a cluster: search hits, a bulk with one failure, a version conflict.
func fakeES(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		switch {
		case r.URL.Path == "/":
			_, _ = io.WriteString(w, `{"version":{"number":"8.15.3"}}`)
		case strings.HasSuffix(r.URL.Path, "/_search"):
			if !strings.Contains(string(body), `"size":2`) {
				t.Errorf("search without the console limit: %s", body)
			}
			_, _ = io.WriteString(w, `{"hits":{"total":{"value":3},"hits":[{"_index":"logs","_id":"1","_score":1.5,"_source":{"msg":"a","big":9007199254740993}},{"_index":"logs","_id":"2","_score":1,"_source":{"msg":"b"}}]}}`)
		case r.URL.Path == "/_bulk":
			if r.Header.Get("Content-Type") != "application/x-ndjson" || strings.Count(string(body), "\n") != 4 {
				t.Errorf("bulk body = %q", body)
			}
			_, _ = io.WriteString(w, `{"errors":true,"items":[{"index":{"_index":"logs","_id":"1","status":201,"result":"created"}},{"index":{"_index":"logs","_id":"2","status":400,"error":{"type":"mapper_parsing_exception","reason":"failed to parse field [n]"}}}]}`)
		default:
			w.WriteHeader(http.StatusConflict)
			_, _ = io.WriteString(w, `{"error":{"type":"version_conflict_engine_exception","reason":"[1]: version conflict"},"status":409}`)
		}
	}))
}

func TestElasticsearchRunnerShapesResults(t *testing.T) {
	server := fakeES(t)
	defer server.Close()
	conn := dbConnectionRequest{Driver: "elasticsearch", DSN: server.URL}
	run := func(query string, confirm bool) (dbQueryResponse, error) {
		return runElasticsearchQuery(context.Background(), dbQueryRequest{Connection: conn, Query: query, Limit: 2, Confirm: confirm})
	}

	resp, err := run(`{"method":"POST","path":"/logs/_search","body":{"query":{"match_all":{}}}}`, false)
	if err != nil || len(resp.Rows) != 2 || !resp.Limited || resp.Columns[0] != "_index" || resp.Rows[0]["big"] != "9007199254740993" {
		t.Fatalf("search = %+v, %v", resp, err)
	}

	bulk := `{"method":"POST","path":"/_bulk","body":[{"index":{"_index":"logs","_id":"1"}},{"n":1},{"index":{"_index":"logs","_id":"2"}},{"n":"x"}]}`
	var confirm confirmationError
	if _, err := run(bulk, false); !errors.As(err, &confirm) {
		t.Fatalf("bulk without confirmation: %v", err)
	}
	resp, err = run(bulk, true)
	if err != nil || resp.RowsAffected != 1 || !strings.Contains(resp.Warning, "1 of 2") || resp.Rows[1]["error"] == nil {
		t.Fatalf("bulk = %+v, %v", resp, err)
	}

	_, err = run(`{"method":"PUT","path":"/logs/_doc/1?if_seq_no=1&if_primary_term=1","body":{"n":2}}`, false)
	if msg := safeDatabaseError(err); !strings.Contains(msg, "version_conflict") || !strings.Contains(msg, "reload") {
		t.Fatalf("conflict message = %q", msg)
	}
}

// Opt-in: ADOMNIA_TEST_ES_URL=http://127.0.0.1:9200 (a disposable cluster: the test creates and deletes an index).
func TestElasticsearchRealCluster(t *testing.T) {
	base := os.Getenv("ADOMNIA_TEST_ES_URL")
	if base == "" {
		t.Skip("Elasticsearch not configured")
	}
	conn := dbConnectionRequest{Driver: "elasticsearch", DSN: base}
	h := &connectionHandle{cfg: conn}
	if err := h.open(context.Background()); err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer h.close()
	run := func(query string) (dbQueryResponse, error) {
		return runElasticsearchQuery(context.Background(), dbQueryRequest{Connection: conn, handle: h, Query: query, Limit: 50, Confirm: true})
	}
	must := func(query string) dbQueryResponse {
		t.Helper()
		resp, err := run(query)
		if err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		return resp
	}
	index := fmt.Sprintf("adomnia-test-%d", os.Getpid())
	_, _ = run(`{"method":"DELETE","path":"/` + index + `"}`)
	defer func() { _, _ = run(`{"method":"DELETE","path":"/` + index + `"}`) }()
	must(`{"method":"PUT","path":"/` + index + `","body":{"mappings":{"properties":{"title":{"type":"text"},"n":{"type":"integer"},"tag":{"type":"keyword"}}},"aliases":{"` + index + `-alias":{}}}}`)

	bulk := must(`{"method":"POST","path":"/_bulk?refresh=true","body":[{"index":{"_index":"` + index + `","_id":"1"}},{"title":"quick brown fox","n":1,"tag":"a"},{"index":{"_index":"` + index + `","_id":"2"}},{"title":"lazy dog","n":"not a number","tag":"b"},{"index":{"_index":"` + index + `","_id":"3"}},{"title":"brown dog","n":3,"tag":"a"}]}`)
	if bulk.RowsAffected != 2 || !strings.Contains(bulk.Warning, "1 of 3") {
		t.Fatalf("partial bulk = %+v", bulk)
	}
	search := must(`{"method":"POST","path":"/` + index + `-alias/_search","body":{"query":{"match":{"title":"brown"}},"seq_no_primary_term":true}}`)
	if len(search.Rows) != 2 || search.Rows[0]["_seq_no"] == nil {
		t.Fatalf("full-text search = %+v", search.Rows)
	}
	page := must(`{"method":"POST","path":"/` + index + `/_search","body":{"query":{"match_all":{}},"size":1,"from":1,"sort":[{"n":"asc"}]}}`)
	if len(page.Rows) != 1 || !page.Limited || page.Rows[0]["_id"] != "3" {
		t.Fatalf("page = %+v", page.Rows)
	}
	aggs := must(`{"method":"POST","path":"/` + index + `/_search","body":{"size":0,"aggs":{"tags":{"terms":{"field":"tag"}},"total":{"sum":{"field":"n"}}}}}`)
	if len(aggs.Rows) != 2 || aggs.Rows[0]["aggregation"] != "tags" || aggs.Rows[0]["key"] != "a" {
		t.Fatalf("aggregations = %+v", aggs.Rows)
	}
	if upd := must(`{"method":"POST","path":"/` + index + `/_update/1","body":{"doc":{"n":10}}}`); upd.RowsAffected != 1 {
		t.Fatalf("update = %+v", upd)
	}
	_, err := run(`{"method":"PUT","path":"/` + index + `/_doc/1?if_seq_no=0&if_primary_term=1","body":{"n":11}}`)
	if !strings.Contains(safeDatabaseError(err), "version_conflict_engine_exception") {
		t.Fatalf("version conflict = %v", err)
	}
	_, err = run(`{"method":"PUT","path":"/` + index + `/_mapping","body":{"properties":{"n":{"type":"keyword"}}}}`)
	if !strings.Contains(safeDatabaseError(err), "illegal_argument_exception") {
		t.Fatalf("mapping change = %v", err)
	}
	if count := must(`{"method":"GET","path":"/` + index + `/_count"}`); count.Rows[0]["count"] != int64(2) {
		t.Fatalf("count = %+v", count.Rows)
	}
	cat := must(`{"method":"GET","path":"/_cat/aliases?format=json"}`)
	if len(cat.Rows) == 0 {
		t.Fatal("no aliases listed")
	}
	if mapping := must(`{"method":"GET","path":"/` + index + `/_mapping"}`); len(mapping.Rows) != 1 {
		t.Fatalf("mapping = %+v", mapping.Rows)
	}
	if del := must(`{"method":"DELETE","path":"/` + index + `/_doc/2"}`); del.Rows[0]["result"] != "not_found" || del.RowsAffected != 0 {
		t.Fatalf("delete = %+v", del)
	}
}
