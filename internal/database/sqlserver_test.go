package database

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
)

func TestSQLServerDSNAndBatches(t *testing.T) {
	dsn, err := url.Parse(sqlServerDSN(dbConnectionRequest{Host: "db", User: "sa", Password: "p@ss;word", Database: "shop", SSLMode: "require"}))
	if err != nil {
		t.Fatal(err)
	}
	if dsn.Host != "db:1433" || dsn.Query().Get("database") != "shop" || dsn.Query().Get("TrustServerCertificate") != "true" {
		t.Fatalf("dsn = %s", dsn.Redacted())
	}
	if pw, _ := dsn.User.Password(); pw != "p@ss;word" {
		t.Fatal("password not escaped")
	}
	if integrated := sqlServerDSN(dbConnectionRequest{Host: "db"}); strings.Contains(integrated, "@") {
		t.Fatalf("integrated auth must send no user: %s", integrated)
	}
	got := splitTSQLBatches("CREATE TABLE t (x int)\nGO\n\ngo ;\nINSERT t VALUES (1)\n  GO  \nSELECT 'GOOD'")
	if len(got) != 3 || got[2] != "SELECT 'GOOD'" {
		t.Fatalf("batches = %q", got)
	}
}

// Opt-in: ADOMNIA_TEST_MSSQL_DSN=sqlserver://sa:pw@127.0.0.1:1433?encrypt=true&TrustServerCertificate=true
func TestSQLServerRealInstance(t *testing.T) {
	dsn := os.Getenv("ADOMNIA_TEST_MSSQL_DSN")
	if dsn == "" {
		t.Skip("SQL Server not configured")
	}
	conn := dbConnectionRequest{Driver: "sqlserver", DSN: dsn}
	h := &connectionHandle{cfg: conn}
	if err := h.open(context.Background()); err != nil {
		t.Fatalf("TLS connection: %v", err)
	}
	defer h.close()
	run := func(query string, limit int) dbQueryResponse {
		t.Helper()
		resp, err := runSQLServerQuery(context.Background(), dbQueryRequest{Connection: conn, handle: h, Query: query, Limit: limit, Confirm: true})
		if err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		return resp
	}
	table := fmt.Sprintf("adomnia_test_%d", os.Getpid())
	run("IF OBJECT_ID('dbo."+table+"') IS NOT NULL DROP TABLE dbo."+table, 0)
	defer run("DROP TABLE dbo."+table, 0)
	run(`CREATE TABLE dbo.`+table+` (id INT IDENTITY(1,1) PRIMARY KEY, name NVARCHAR(50) NOT NULL, price DECIMAL(19,4), guid UNIQUEIDENTIFIER, bin VARBINARY(8), at DATETIME2(7))
GO
CREATE INDEX ix_name ON dbo.`+table+` (name)`, 0)

	insert := run(`INSERT INTO dbo.`+table+` (name, price, guid, bin, at) VALUES (N'ünïcode', 12345678901234.5678, '6F9619FF-8B86-D011-B42D-00C04FC964FF', 0xCAFE, '2026-12-20T06:00:00.1234567'), (N'b', NULL, NULL, NULL, NULL)`, 0)
	if insert.RowsAffected != 2 {
		t.Fatalf("insert affected %d", insert.RowsAffected)
	}
	sel := run("SELECT id, name, price, guid, bin, at FROM dbo."+table+" ORDER BY id", 1)
	row := sel.Rows[0]
	if !sel.Limited || len(sel.Rows) != 1 || row["name"] != "ünïcode" || row["price"] != "12345678901234.5678" ||
		row["guid"] != "6F9619FF-8B86-D011-B42D-00C04FC964FF" || row["bin"] != `\xcafe` || !strings.HasPrefix(fmt.Sprint(row["at"]), "2026-12-20T06:00:00.1234567") {
		t.Fatalf("select = %+v / %+v", sel.Rows, sel.ColumnTypes)
	}
	if upd := run("UPDATE dbo."+table+" SET name = N'c' WHERE name = N'b'", 0); upd.RowsAffected != 1 {
		t.Fatalf("update affected %d", upd.RowsAffected)
	}
	// Identity + batch + variables in one session.
	ident := run("SET IDENTITY_INSERT dbo."+table+" ON\nGO\nINSERT INTO dbo."+table+" (id, name) VALUES (100, N'x')\nGO\nSET IDENTITY_INSERT dbo."+table+" OFF\nGO\nDECLARE @n INT = 100; SELECT name FROM dbo."+table+" WHERE id = @n", 10)
	if len(ident.Rows) != 1 || ident.Rows[0]["name"] != "x" {
		t.Fatalf("identity batch = %+v", ident)
	}
	objects := run("SELECT name, type_desc FROM sys.objects WHERE parent_object_id = OBJECT_ID('dbo."+table+"') OR object_id = OBJECT_ID('dbo."+table+"')", 50)
	if len(objects.Rows) < 2 {
		t.Fatalf("introspection = %+v", objects.Rows)
	}
	if del := run("DELETE FROM dbo."+table+" WHERE id = 100", 0); del.RowsAffected != 1 {
		t.Fatalf("delete affected %d", del.RowsAffected)
	}
	if _, err := runSQLServerQuery(context.Background(), dbQueryRequest{Connection: conn, handle: h, Query: "DELETE FROM dbo." + table}); err == nil {
		t.Fatal("DELETE without WHERE ran without confirmation")
	}
}
