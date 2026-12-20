package database

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"testing"
	"time"
)

func TestEngineRegistryResolvesAliasesAndCapabilities(t *testing.T) {
	for driver, want := range map[string]string{"postgresql": "postgres", "PGX": "postgres", "mariadb": "mysql", "sqlite3": "sqlite", "mongo": "mongodb", "redis": "redis", "ibmdb2": "db2", "ora": "oracle", "CQL": "cassandra"} {
		eng, err := engineFor(driver)
		if err != nil || eng.ID != want {
			t.Fatalf("engineFor(%q) = %q, %v", driver, eng.ID, err)
		}
	}
	if _, err := engineFor("informix"); err == nil {
		t.Fatal("unknown driver accepted")
	}
	mongo, _ := engineFor("mongodb")
	if mongo.Capabilities.Explain || mongo.Capabilities.Transactions || mongo.Capabilities.Schemas || mongo.Capabilities.QueryLanguage == "sql" {
		t.Fatalf("SQL capabilities on MongoDB: %+v", mongo.Capabilities)
	}
	if cql, _ := engineFor("cassandra"); cql.Capabilities.Transactions || cql.Capabilities.Explain || cql.Capabilities.ReadOnlyTransactions || cql.Capabilities.QueryLanguage != "cql" {
		t.Fatalf("SQL capabilities on Cassandra: %+v", cql.Capabilities)
	}
	if db2, _ := engineFor("db2"); db2.Available || db2.Capabilities.ReadOnlyTransactions {
		t.Fatalf("db2 must not be offered: %+v", db2)
	}
}

func TestPoolAndTimeoutsAreClamped(t *testing.T) {
	cases := []struct {
		cfg     dbConnectionRequest
		pool    int
		connect time.Duration
	}{
		{dbConnectionRequest{}, 4, 5 * time.Second},
		{dbConnectionRequest{MaxOpenConns: 100, ConnectTimeoutMS: 10}, 32, time.Second},
		{dbConnectionRequest{MaxOpenConns: 8, ConnectTimeoutMS: 999_999}, 8, time.Minute},
	}
	for _, c := range cases {
		if c.cfg.poolSize() != c.pool || c.cfg.connectTimeout() != c.connect {
			t.Fatalf("%+v: pool %d connect %s", c.cfg, c.cfg.poolSize(), c.cfg.connectTimeout())
		}
	}
	if safeDatabaseError(fmt.Errorf("q: %w", context.DeadlineExceeded)) == safeDatabaseError(fmt.Errorf("boom")) {
		t.Fatal("timeouts need their own message")
	}
}

func TestScanRowsKeepsTypesAndDuplicateColumns(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rows, err := db.Query(`SELECT 9007199254740993 AS id, 1 AS id, 2 AS id_2, NULL AS n, x'ff00' AS raw, 1.5 AS f`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	cols, meta, out, truncated, err := scanRows(rows, 0)
	if err != nil || truncated || len(out) != 1 {
		t.Fatalf("scan: %v %v %d", err, truncated, len(out))
	}
	if fmt.Sprint(cols) != "[id id_2 id_2_2 n raw f]" {
		t.Fatalf("columns = %v", cols)
	}
	row := out[0]
	if row["id"] != "9007199254740993" || row["id_2"] != int64(1) || row["id_2_2"] != int64(2) || row["n"] != nil || row["raw"] != `\xff00` || row["f"] != 1.5 || !meta[4].Binary {
		t.Fatalf("row = %#v meta = %+v", row, meta)
	}

	when := time.Date(2026, 12, 20, 6, 0, 0, 123456789, time.UTC)
	m := columnMeta{}
	if jsonValue(when, &m) != "2026-12-20T06:00:00.123456789Z" || jsonValue(math.NaN(), &m) != "NaN" || jsonValue(math.Inf(-1), &m) != "-Inf" {
		t.Fatal("time/NaN conversion lost information")
	}
	if jsonValue([]byte("testo"), &m) != "testo" || m.Binary {
		t.Fatal("UTF-8 text must stay text")
	}
}
