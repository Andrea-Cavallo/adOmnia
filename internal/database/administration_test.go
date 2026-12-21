package database

import (
	"errors"
	"net/http"
	"testing"
)

func TestAdministrationPolicy(t *testing.T) {
	for _, test := range []struct{ driver, query string }{
		{"postgres", "SELECT pg_cancel_backend(123)"},
		{"postgres", "SELECT pg_terminate_backend(123)"},
		{"mysql", "KILL QUERY 123"},
		{"sqlserver", "KILL 123"},
		{"oracle", "ALTER SYSTEM KILL SESSION '123,456' IMMEDIATE"},
		{"redis", `{"command":"CLIENT","args":["KILL","ID","123"]}`},
		{"redis", `{"command":"ACL","args":["SETUSER","alice","off"]}`},
	} {
		req := dbQueryRequest{Connection: dbConnectionRequest{Driver: test.driver, ReadOnly: true}, Query: test.query, Confirm: true}
		if !errors.Is(enforcePolicy(req), errReadOnly) {
			t.Errorf("read-only allowed %s", test.query)
		}
		req.Connection.ReadOnly = false
		req.Connection.Environment = "Production"
		req.Confirm = false
		if !errors.Is(enforcePolicy(req), errSafeModeEdit) {
			t.Errorf("safe mode allowed %s", test.query)
		}
	}
	for _, query := range []string{"PRAGMA database_list", "PRAGMA page_count", "PRAGMA locking_mode"} {
		if isWriteQuery("sqlite", query) {
			t.Errorf("blocked %s", query)
		}
	}
	if !isWriteQuery("sqlite", "PRAGMA locking_mode=EXCLUSIVE") {
		t.Fatal("allowed locking change")
	}
}

func TestRedisAdministrationScope(t *testing.T) {
	for _, args := range [][]string{{"ACL", "LIST"}, {"ACL", "SETUSER", "alice", "nopass"}, {"CLIENT", "KILL", "TYPE", "normal"}, {"CLIENT", "KILL", "ID", "0"}, {"SLOWLOG", "RESET"}} {
		if ok, _ := redisQueryAllowed(args[0], args[1:]); ok {
			t.Errorf("unexpected command %v", args)
		}
	}
	for _, args := range [][]string{{"ACL", "USERS"}, {"CLIENT", "LIST"}, {"SLOWLOG", "GET", "100"}} {
		if ok, write := redisQueryAllowed(args[0], args[1:]); !ok || write {
			t.Errorf("read rejected %v", args)
		}
	}
}

func TestAdministrationSQLiteReports(t *testing.T) {
	cfg := editFixture(t)
	cfg.ReadOnly = true
	for _, query := range []string{"PRAGMA database_list", "PRAGMA page_count", "PRAGMA locking_mode"} {
		w := serveDatabase(t, http.MethodPost, "/database/query", map[string]any{"connection": cfg, "query": query, "limit": 500})
		if w.Code != 200 || len(decodeBody[dbQueryResponse](t, w.Body.String()).Rows) == 0 {
			t.Fatalf("%s: %d %s", query, w.Code, w.Body.String())
		}
	}
}
