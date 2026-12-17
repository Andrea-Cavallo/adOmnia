package database

import (
	"context"
	"net"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
)

func fakeRedisConnection(t *testing.T) (*fakeRedis, dbConnectionRequest) {
	t.Helper()
	server := startFakeRedis(t)
	host, port, err := net.SplitHostPort(server.addr)
	if err != nil {
		t.Fatal(err)
	}
	portNumber, _ := strconv.Atoi(port)
	return server, dbConnectionRequest{Driver: "redis", Host: host, Port: portNumber, Database: "0"}
}

func runFakeRedis(t *testing.T, conn dbConnectionRequest, query string, confirm bool, limit int) dbQueryResponse {
	t.Helper()
	out, err := runRedisQuery(context.Background(), dbQueryRequest{Connection: conn, Query: query, Confirm: confirm, Limit: limit, TimeoutMS: 3000})
	if err != nil {
		t.Fatalf("runRedisQuery(%s) error = %v", query, err)
	}
	return out
}

func TestRedisRunnerAgainstFakeServer(t *testing.T) {
	_, conn := fakeRedisConnection(t)

	if out := runFakeRedis(t, conn, `{"command":"ping"}`, false, 20); out.Rows[0]["value"] != "PONG" || out.StatementType != "PING" {
		t.Fatalf("ping = %+v", out)
	}
	set := runFakeRedis(t, conn, `{"command":"SET","args":["s","hello"]}`, true, 20)
	if !set.Destructive || set.Rows[0]["value"] != "OK" {
		t.Fatalf("set = %+v", set)
	}
	runFakeRedis(t, conn, `{"command":"HSET","args":["h","a","1","b","2","c","3"]}`, true, 20)
	runFakeRedis(t, conn, `{"command":"RPUSH","args":["l","a","b","c"]}`, true, 20)
	runFakeRedis(t, conn, `{"command":"SADD","args":["st","a","b"]}`, true, 20)
	runFakeRedis(t, conn, `{"command":"ZADD","args":["z","1","a"]}`, true, 20)
	runFakeRedis(t, conn, `{"command":"XADD","args":["x","*","name","event"]}`, true, 20)
	runFakeRedis(t, conn, `{"command":"EXPIRE","args":["s","5"]}`, true, 20)

	cases := []struct {
		key, kind string
		ttl       int64
		limited   bool
	}{
		{"s", "string", 5000, false},
		{"h", "hash", -1, true},
		{"l", "list", -1, true},
		{"st", "set", -1, false},
		{"z", "zset", -1, false},
		{"x", "stream", -1, false},
		{"missing", "none", -2, false},
	}
	for _, tc := range cases {
		body, _ := jsonutil.Marshal(redisQuery{Operation: "inspect", Key: tc.key})
		out := runFakeRedis(t, conn, string(body), false, 2)
		row := out.Rows[0]
		if row["type"] != tc.kind || row["ttlMs"] != tc.ttl || out.Limited != tc.limited || out.StatementType != "INSPECT" {
			t.Fatalf("inspect %s = %+v (limited %v)", tc.key, row, out.Limited)
		}
		if tc.limited && out.Warning == "" {
			t.Fatalf("inspect %s: limited preview without warning", tc.key)
		}
	}
	if s := runFakeRedis(t, conn, `{"operation":"inspect","key":"s"}`, false, 2); s.Rows[0]["value"] != "hello" {
		t.Fatalf("string value = %+v", s.Rows[0])
	}
	if h := runFakeRedis(t, conn, `{"operation":"inspect","key":"h"}`, false, 1); h.Rows[0]["value"] != `["a","1"]` {
		t.Fatalf("hash preview = %+v", h.Rows[0])
	}

	scan := runFakeRedis(t, conn, `{"operation":"scan"}`, false, 2)
	if len(scan.Rows) != 2 || !scan.Limited || scan.StatementType != "SCAN" {
		t.Fatalf("scan = %+v", scan)
	}
	all := runFakeRedis(t, conn, `{"operation":"scan","pattern":"s*"}`, false, 50)
	if len(all.Rows) != 2 || all.Limited {
		t.Fatalf("scan s* = %+v", all)
	}

	list := runFakeRedis(t, conn, `{"command":"LRANGE","args":["l","0","-1"]}`, false, 2)
	if len(list.Rows) != 2 || !list.Limited {
		t.Fatalf("lrange = %+v", list)
	}
	if missing := runFakeRedis(t, conn, `{"command":"GET","args":["nope"]}`, false, 20); missing.Rows[0]["value"] != nil {
		t.Fatalf("missing GET = %+v", missing)
	}
	if size := runFakeRedis(t, conn, `{"command":"DBSIZE"}`, false, 20); size.Rows[0]["value"] != int64(6) {
		t.Fatalf("dbsize = %+v", size.Rows[0])
	}
}

func TestRedisRunnerRejectsInvalidRequests(t *testing.T) {
	_, conn := fakeRedisConnection(t)
	ctx := context.Background()
	cases := []struct {
		name string
		req  dbQueryRequest
		want string
	}{
		{"not JSON", dbQueryRequest{Connection: conn, Query: "GET x"}, "must be JSON"},
		{"explain", dbQueryRequest{Connection: conn, Query: `{"command":"GET"}`, Explain: true}, "EXPLAIN"},
		{"inspect without key", dbQueryRequest{Connection: conn, Query: `{"operation":"inspect"}`}, "key is required"},
		{"bad connection", dbQueryRequest{Connection: dbConnectionRequest{Driver: "redis"}, Query: `{"command":"PING"}`}, "host is required"},
		{"server error", dbQueryRequest{Connection: conn, Query: `{"command":"HGET","args":["h","f"]}`}, "unknown command"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := runRedisQuery(ctx, tc.req); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want %q", err, tc.want)
			}
		})
	}
	if got := redisPageLimit(0); got != 200 {
		t.Fatalf("redisPageLimit(0) = %d", got)
	}
	if got := redisPageLimit(9999); got != 5000 {
		t.Fatalf("redisPageLimit(9999) = %d", got)
	}
}

func TestRedisHandlersAgainstFakeServer(t *testing.T) {
	_, conn := fakeRedisConnection(t)

	ping := serveDatabase(t, http.MethodPost, "/database/test", conn)
	if ping.Code != http.StatusOK || !strings.Contains(ping.Body.String(), `"driver":"redis"`) {
		t.Fatalf("test = %d %q", ping.Code, ping.Body.String())
	}

	// A managed connection keeps one client open across queries.
	managed := conn
	managed.ID = "redis-" + t.Name()
	t.Cleanup(func() { connections.disconnect(managed.ID) })
	for range 2 {
		out := decodeQueryResponse(t, serveDatabase(t, http.MethodPost, "/database/query", dbQueryRequest{Connection: managed, Query: `{"command":"PING"}`}))
		if out.Driver != "redis" || out.Rows[0]["value"] != "PONG" {
			t.Fatalf("managed query = %+v", out)
		}
	}
	if connections.status(managed.ID).State != "connected" {
		t.Fatalf("status = %+v", connections.status(managed.ID))
	}
	bad := serveDatabase(t, http.MethodPost, "/database/query", dbQueryRequest{Connection: conn, Query: `{"command":"CONFIG"}`})
	if bad.Code != http.StatusBadRequest {
		t.Fatalf("unsupported command = %d", bad.Code)
	}

	closed := dbConnectionRequest{Driver: "redis", Host: "127.0.0.1", Port: 1}
	if got := serveDatabase(t, http.MethodPost, "/database/test", closed); got.Code != http.StatusBadRequest {
		t.Fatalf("closed port test = %d", got.Code)
	}
}
