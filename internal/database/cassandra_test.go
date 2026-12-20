package database

import (
	"context"
	"fmt"
	"math/big"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	gocql "github.com/apache/cassandra-gocql-driver/v2"
)

func TestCQLScriptAndValues(t *testing.T) {
	got := splitCQL("CONSISTENCY QUORUM;\nINSERT INTO t (k, v) VALUES (1, 'a;b'); // c;\nBEGIN BATCH\n  INSERT INTO t (k) VALUES (2);\n  DELETE FROM t WHERE k = 3;\nAPPLY BATCH;\nSELECT * FROM t")
	if len(got) != 4 || got[1] != "INSERT INTO t (k, v) VALUES (1, 'a;b')" || !strings.HasSuffix(got[2], "APPLY BATCH") || got[3] != "SELECT * FROM t" {
		t.Fatalf("split = %q", got)
	}
	if m := cqlConsistencyRe.FindStringSubmatch("serial consistency LOCAL_SERIAL"); m == nil || m[2] != "LOCAL_SERIAL" {
		t.Fatalf("consistency directive = %v", m)
	}
	if _, err := cqlQuery(nil, "SELECT * FROM t WHERE k = ?", nil); err == nil {
		t.Fatal("positional markers without values must be rejected")
	}
	uuid, _ := gocql.ParseUUID("6f9619ff-8b86-d011-b42d-00c04fc964ff")
	big, _ := new(big.Int).SetString("123456789012345678901234567890", 10)
	values := cqlValue(map[string]any{
		"id":   uuid,
		"n":    big,
		"tags": []string{"a", "b"},
		"m":    map[int]time.Time{1: time.Date(2026, 12, 20, 6, 0, 0, 123000000, time.UTC)},
		"blob": []byte{0xca, 0xfe},
		"huge": int64(9007199254740993),
		"null": (*string)(nil),
	})
	want := `map[blob:\xcafe huge:9007199254740993 id:6f9619ff-8b86-d011-b42d-00c04fc964ff m:map[1:2026-12-20T06:00:00.123Z] n:123456789012345678901234567890 null:<nil> tags:[a b]]`
	if fmt.Sprint(values) != want {
		t.Fatalf("values = %v", values)
	}
}

// Opt-in: ADOMNIA_TEST_CASSANDRA_HOSTS=127.0.0.1:9042,127.0.0.1:9043 (cassandra:5.0, one datacenter "dc1").
// With two nodes the test also stops one (ADOMNIA_TEST_CASSANDRA_STOP="docker stop cass2" style is
// left to the caller): it checks that QUORUM fails cleanly and ONE keeps working.
func TestCassandraRealCluster(t *testing.T) {
	hosts := os.Getenv("ADOMNIA_TEST_CASSANDRA_HOSTS")
	if hosts == "" {
		t.Skip("Cassandra not configured")
	}
	conn := dbConnectionRequest{Driver: "cassandra", Host: hosts, Options: "datacenter=dc1"}
	h := &connectionHandle{cfg: conn}
	if err := h.open(context.Background()); err != nil {
		t.Fatalf("connection: %v", err)
	}
	defer h.close()
	vars := map[string]string{}
	exec := func(query string, limit int) (dbQueryResponse, error) {
		return runCassandraQuery(context.Background(), dbQueryRequest{Connection: conn, handle: h, Query: query, Limit: limit, Confirm: true, Variables: vars, TimeoutMS: 20000})
	}
	run := func(query string, limit int) dbQueryResponse {
		t.Helper()
		resp, err := exec(query, limit)
		if err != nil {
			t.Fatalf("%s: %v", query, safeDatabaseError(err))
		}
		return resp
	}
	ks := fmt.Sprintf("adomnia_%d", os.Getpid())
	run("CREATE KEYSPACE "+ks+" WITH replication = {'class': 'NetworkTopologyStrategy', 'dc1': 2}", 0)
	defer run("DROP KEYSPACE IF EXISTS "+ks, 0)
	run(`CREATE TYPE `+ks+`.address (street text, zip int);
CREATE TABLE `+ks+`.orders (
  customer text, placed timestamp, id uuid, total decimal, qty varint, tags set<text>,
  ship frozen<address>, note text, raw blob,
  PRIMARY KEY ((customer), placed, id)
) WITH CLUSTERING ORDER BY (placed DESC, id ASC);
CREATE INDEX orders_note ON `+ks+`.orders (note)`, 0)

	vars["who"] = "acme"
	insert := run(`CONSISTENCY QUORUM;
INSERT INTO `+ks+`.orders (customer, placed, id, total, qty, tags, ship, note, raw) VALUES (:who, '2026-12-20T06:00:00.123Z', 6f9619ff-8b86-d011-b42d-00c04fc964ff, 12345678901234567890.0123456789, 123456789012345678901234567890, {'x','y'}, {street: 'Via Roma', zip: 10100}, 'first', 0xcafe);
INSERT INTO `+ks+`.orders (customer, placed, id, note) VALUES ('acme', '2026-12-21T06:00:00Z', uuid(), 'ttl') USING TTL 3600`, 0)
	if insert.StatementType != "BATCH" {
		t.Fatalf("insert = %+v", insert)
	}
	sel := run("SELECT customer, placed, id, total, qty, tags, ship, raw, TTL(note) AS ttl FROM "+ks+".orders WHERE customer = :who", 10)
	if len(sel.Rows) != 2 {
		t.Fatalf("select = %+v", sel)
	}
	first, second := sel.Rows[1], sel.Rows[0] // clustering order is placed DESC
	if first["total"] != "12345678901234567890.0123456789" || first["qty"] != "123456789012345678901234567890" ||
		first["id"] != "6f9619ff-8b86-d011-b42d-00c04fc964ff" || first["placed"] != "2026-12-20T06:00:00.123Z" ||
		fmt.Sprint(first["tags"]) != "[x y]" || fmt.Sprint(first["ship"]) != "map[street:Via Roma zip:10100]" || first["raw"] != `\xcafe` {
		t.Fatalf("values = %#v", first)
	}
	if ttl, ok := second["ttl"].(int); !ok || ttl <= 3500 || ttl > 3600 {
		t.Fatalf("ttl = %#v", second["ttl"])
	}

	// Paging: 250 rows in one partition, read 3 pages of 100 with a cap of 120.
	var batch strings.Builder
	batch.WriteString("BEGIN UNLOGGED BATCH\n")
	for i := range 250 {
		fmt.Fprintf(&batch, "INSERT INTO %s.orders (customer, placed, id) VALUES ('bulk', '2026-01-01T00:00:00Z', %s);\n", ks, gocql.UUIDFromTime(time.Unix(int64(i), 0)))
	}
	batch.WriteString("APPLY BATCH")
	run(batch.String(), 0)
	capped := run("SELECT id FROM "+ks+".orders WHERE customer = 'bulk'", 120)
	if !capped.Limited || len(capped.Rows) != 120 {
		t.Fatalf("paging = %d rows, limited %v", len(capped.Rows), capped.Limited)
	}

	// Model limits reach the UI as the server's own message.
	if _, err := exec("SELECT * FROM "+ks+".orders WHERE note = 'first' AND placed > '2026-01-01'", 10); err == nil {
		t.Log("secondary index + clustering filter accepted")
	}
	_, err := exec("UPDATE "+ks+".orders SET note = 'x' WHERE customer = 'acme'", 0)
	if err == nil || !strings.Contains(strings.ToLower(safeDatabaseError(err)), "missing") {
		t.Fatalf("partial primary key error = %v", err)
	}
	if _, err := runCassandraQuery(context.Background(), dbQueryRequest{Connection: conn, handle: h, Query: "TRUNCATE " + ks + ".orders"}); err == nil {
		t.Fatal("TRUNCATE ran without confirmation")
	}
	lwt := run("INSERT INTO "+ks+".orders (customer, placed, id) VALUES ('acme', '2026-12-20T06:00:00.123Z', 6f9619ff-8b86-d011-b42d-00c04fc964ff) IF NOT EXISTS", 0)
	if len(lwt.Rows) != 1 || lwt.Rows[0]["[applied]"] != false {
		t.Fatalf("lwt = %+v", lwt.Rows)
	}
	schema := run("SELECT column_name, kind, type FROM system_schema.columns WHERE keyspace_name = '"+ks+"' AND table_name = 'orders'", 50)
	kinds := map[string]string{}
	for _, r := range schema.Rows {
		kinds[fmt.Sprint(r["column_name"])] = fmt.Sprint(r["kind"])
	}
	if kinds["customer"] != "partition_key" || kinds["placed"] != "clustering" || kinds["ship"] != "regular" {
		t.Fatalf("schema = %v", kinds)
	}
	if idx := run("SELECT index_name FROM system_schema.indexes WHERE keyspace_name = '"+ks+"'", 10); len(idx.Rows) != 1 {
		t.Fatalf("indexes = %+v", idx.Rows)
	}
	if udt := run("SELECT type_name, field_names FROM system_schema.types WHERE keyspace_name = '"+ks+"'", 10); len(udt.Rows) != 1 {
		t.Fatalf("types = %+v", udt.Rows)
	}

	// Timeout: a deadline shorter than the round trip ends the request with the timeout message.
	ctx, cancel := context.WithTimeout(context.Background(), time.Microsecond)
	defer cancel()
	time.Sleep(time.Millisecond)
	if _, err := runCassandraQuery(ctx, dbQueryRequest{Connection: conn, handle: h, Query: "SELECT * FROM " + ks + ".orders"}); err == nil || !strings.Contains(safeDatabaseError(err), "timed out") {
		t.Fatalf("timeout = %v", err)
	}

	stop := os.Getenv("ADOMNIA_TEST_CASSANDRA_STOP_NODE")
	if stop == "" {
		return
	}
	checkCassandraNodeFailure(t, exec, run, ks, stop)
}

// checkCassandraNodeFailure stops one of two replicas: QUORUM (2) becomes unavailable,
// ONE still answers, and after the restart the pool reconnects on its own.
func checkCassandraNodeFailure(t *testing.T, exec func(string, int) (dbQueryResponse, error), run func(string, int) dbQueryResponse, ks, stop string) {
	t.Helper()
	if out, err := dockerCmd("stop", stop); err != nil {
		t.Fatalf("docker stop: %v %s", err, out)
	}
	defer dockerCmd("start", stop) //nolint:errcheck // best effort if the test fails before the restart
	time.Sleep(5 * time.Second)
	_, err := exec("CONSISTENCY QUORUM;\nSELECT * FROM "+ks+".orders WHERE customer = 'acme'", 10)
	// The coordinator answers "cannot achieve consistency", or the driver has already marked the node down.
	if msg := strings.ToLower(safeDatabaseError(err)); err == nil || (!strings.Contains(msg, "cannot achieve consistency") && !strings.Contains(msg, "replicas are up")) {
		t.Fatalf("QUORUM with a node down = %v", err)
	}
	var one dbQueryResponse
	for attempt := 0; ; attempt++ {
		if one, err = exec("CONSISTENCY ONE;\nSELECT * FROM "+ks+".orders WHERE customer = 'acme'", 10); err == nil || attempt == 10 {
			break
		}
		time.Sleep(3 * time.Second) // the pool drops the dead node's connections
	}
	if err != nil || len(one.Rows) != 2 {
		t.Fatalf("ONE with a node down = %+v, %v", one.Rows, err)
	}
	if out, err := dockerCmd("start", stop); err != nil {
		t.Fatalf("docker start: %v %s", err, out)
	}
	deadline := time.Now().Add(3 * time.Minute)
	for {
		if _, err = exec("CONSISTENCY ALL;\nSELECT * FROM "+ks+".orders WHERE customer = 'acme'", 10); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no reconnection to the restarted node: %v", safeDatabaseError(err))
		}
		time.Sleep(3 * time.Second)
	}
}

func dockerCmd(args ...string) ([]byte, error) {
	return exec.Command("docker", args...).CombinedOutput()
}

// Opt-in: ADOMNIA_TEST_CASSANDRA_AUTH_HOST=127.0.0.1:9044, a node with PasswordAuthenticator
// and the default cassandra/cassandra superuser.
func TestCassandraPasswordAuth(t *testing.T) {
	host := os.Getenv("ADOMNIA_TEST_CASSANDRA_AUTH_HOST")
	if host == "" {
		t.Skip("Cassandra with authentication not configured")
	}
	ok := &connectionHandle{cfg: dbConnectionRequest{Driver: "cassandra", Host: host, User: "cassandra", Password: "cassandra"}}
	if err := ok.open(context.Background()); err != nil {
		t.Fatalf("valid credentials: %v", err)
	}
	ok.close()
	bad := &connectionHandle{cfg: dbConnectionRequest{Driver: "cassandra", Host: host, User: "cassandra", Password: "wrong"}}
	if err := bad.open(context.Background()); err == nil || strings.Contains(err.Error(), "wrong") {
		t.Fatalf("wrong password = %v", err)
	}
	anon := &connectionHandle{cfg: dbConnectionRequest{Driver: "cassandra", Host: host}}
	if err := anon.open(context.Background()); err == nil {
		t.Fatal("anonymous login accepted by an authenticated cluster")
	}
}
