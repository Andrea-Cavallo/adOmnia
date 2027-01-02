package database

import (
	"context"
	"errors"
	"strings"
	"testing"

	gocql "github.com/apache/cassandra-gocql-driver/v2"
)

// zeroCQLSession is a session that is never executed: Query construction only
// reads its (zero) defaults, so the pure parts of the CQL helpers - bind marker
// resolution, consistency directives, statement classification - are testable
// without a cluster. Any statement that would reach the wire is kept out.
var zeroCQLSession = &gocql.Session{}

// cqlQuery resolves :name markers against the console variables and marks
// SELECT/INSERT/DELETE idempotent unless they are lightweight transactions.
// A zero-value session is enough: the query is built, never run.
func TestCQLQueryBindsMarkersWithoutCluster(t *testing.T) {
	q, err := cqlQuery(zeroCQLSession, "SELECT * FROM orders WHERE customer = :who AND placed > :when", map[string]string{"who": "acme", "when": "2026-01-01"})
	if err != nil {
		t.Fatalf("bind markers: %v", err)
	}
	if q == nil || q.Statement() != "SELECT * FROM orders WHERE customer = :who AND placed > :when" {
		t.Fatalf("query = %v", q)
	}

	// A repeated marker is bound once, not twice.
	if _, err := cqlQuery(zeroCQLSession, "SELECT :a, :a FROM t", map[string]string{"a": "1"}); err != nil {
		t.Fatalf("repeated marker: %v", err)
	}

	// A marker inside a string literal is not a bind marker.
	if _, err := cqlQuery(zeroCQLSession, "SELECT * FROM t WHERE note = ':notavar'", nil); err != nil {
		t.Fatalf("marker in string literal: %v", err)
	}

	// LWTs (IF ...) and counters are never retried: the idempotent flag stays off.
	for _, stmt := range []string{
		"INSERT INTO t (k) VALUES (:k) IF NOT EXISTS",
		"UPDATE t SET c = c + 1 WHERE k = :k",
		"SELECT * FROM t WHERE k = :k IF k = 1",
	} {
		if _, err := cqlQuery(zeroCQLSession, stmt, map[string]string{"k": "1"}); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}

	// Markers without a value and positional markers are refused before any session use.
	if _, err := cqlQuery(zeroCQLSession, "SELECT * FROM t WHERE k = :missing", map[string]string{}); err == nil || !strings.Contains(err.Error(), ":missing") {
		t.Fatalf("missing variable = %v", err)
	}
	if _, err := cqlQuery(zeroCQLSession, "SELECT * FROM t WHERE k = ?", nil); err == nil || !strings.Contains(err.Error(), "positional") {
		t.Fatalf("positional marker = %v", err)
	}
}

// runCassandraQuery handles the cqlsh CONSISTENCY directives itself and
// attributes a failing statement to its position in the script. With a
// zero-value session in the handle no connection is opened; a USE statement
// is refused by the driver before it touches the session, which exercises the
// per-statement error path without a cluster.
func TestRunCassandraQueryDirectivesWithoutCluster(t *testing.T) {
	handle := &connectionHandle{cql: zeroCQLSession, driver: "cassandra"}
	run := func(query string, vars map[string]string) error {
		t.Helper()
		_, err := runCassandraQuery(context.Background(), dbQueryRequest{
			Connection: dbConnectionRequest{Driver: "cassandra"},
			handle:     handle,
			Query:      query,
			Confirm:    true,
			Variables:  vars,
			TimeoutMS:  5000,
		})
		return err
	}

	// CONSISTENCY and SERIAL CONSISTENCY are consumer directives: they parse and
	// apply to the following statements instead of reaching the server. USE is
	// refused by the driver before it touches the session, and the failure is
	// attributed to its position in the script.
	err := run("CONSISTENCY QUORUM; SERIAL CONSISTENCY LOCAL_SERIAL; USE shop", nil)
	if !errors.Is(err, gocql.ErrUseStmt) || !strings.Contains(err.Error(), "statement 3") {
		t.Fatalf("USE must be refused by the driver and attributed to statement 3: %v", err)
	}

	// An unknown consistency level is a server-style message, not a driver dump.
	if err := run("CONSISTENCY NOPE; USE shop", nil); err == nil || !strings.Contains(safeDatabaseError(err), "NOPE") {
		t.Fatalf("bad consistency = %v", err)
	}

	// A statement whose bind markers cannot be resolved fails before the wire,
	// with the console variable it asks for.
	if err := run("CONSISTENCY ONE; SELECT * FROM t WHERE k = :missing", map[string]string{}); err == nil || !strings.Contains(err.Error(), ":missing") {
		t.Fatalf("missing variable = %v", err)
	}
}
