package database

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/storage"
	"golang.org/x/crypto/ssh"
)

func TestIsWriteQuery(t *testing.T) {
	cases := []struct {
		driver, query string
		write         bool
	}{
		{"postgres", "SELECT * FROM t", false},
		{"postgres", "-- note\nselect 'DROP TABLE x' from t", false},
		{"postgres", "WITH d AS (DELETE FROM t RETURNING *) SELECT * FROM d", true},
		{"postgres", "EXPLAIN SELECT 1", false},
		{"postgres", "EXPLAIN ANALYZE DELETE FROM t", true},
		{"postgres", "SELECT 1; UPDATE t SET a = 1 WHERE id = 2", true},
		{"mysql", "SHOW TABLES", false},
		{"sqlserver", "SELECT 1\nGO\nINSERT INTO t VALUES (1)", true},
		{"cassandra", "CONSISTENCY QUORUM;\nSELECT * FROM ks.t", false},
		{"oracle", "BEGIN NULL; END;\n/", true},
		{"mongodb", `{"operation":"find","collection":"c"}`, false},
		{"mongodb", `{"operation":"aggregate","pipeline":[{"$match":{}},{"$out":"x"}]}`, true},
		{"mongodb", `{"operation":"deleteOne","filter":{"_id":1}}`, true},
		{"redis", `{"command":"GET","args":["k"]}`, false},
		{"redis", `{"command":"SET","args":["k","v"]}`, true},
		{"redis", `{"operation":"scan","pattern":"*"}`, false},
		{"elasticsearch", `{"method":"POST","path":"/i/_search","body":{}}`, false},
		{"elasticsearch", `{"method":"DELETE","path":"/i"}`, true},
		{"elasticsearch", `{"method":"PUT","path":"/i/_doc/1","body":{}}`, true},
	}
	for _, c := range cases {
		if got := isWriteQuery(c.driver, c.query); got != c.write {
			t.Errorf("isWriteQuery(%s, %q) = %v, want %v", c.driver, c.query, got, c.write)
		}
	}
}

func TestEnforcePolicy(t *testing.T) {
	write := "DELETE FROM t WHERE id = 1"
	on, off := true, false
	cases := []struct {
		name string
		c    dbConnectionRequest
		conf bool
		want error
	}{
		{"read-only refuses writes", dbConnectionRequest{Driver: "postgres", ReadOnly: true}, true, errReadOnly},
		{"production defaults to safe mode", dbConnectionRequest{Driver: "postgres", Name: "orders prod"}, false, errSafeModeEdit},
		{"confirmed write passes safe mode", dbConnectionRequest{Driver: "postgres", Environment: envProduction}, true, nil},
		{"safe mode can be turned off", dbConnectionRequest{Driver: "postgres", Environment: envProduction, SafeMode: &off}, false, nil},
		{"safe mode on a dev connection", dbConnectionRequest{Driver: "postgres", Environment: "Development", SafeMode: &on}, false, errSafeModeEdit},
		{"local connection runs writes", dbConnectionRequest{Driver: "postgres", Host: "localhost"}, false, nil},
	}
	for _, c := range cases {
		err := enforcePolicy(dbQueryRequest{Connection: c.c, Query: write, Confirm: c.conf})
		if !errors.Is(err, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, err, c.want)
		}
	}
	if err := enforcePolicy(dbQueryRequest{Connection: dbConnectionRequest{Driver: "postgres", ReadOnly: true}, Query: "SELECT 1"}); err != nil {
		t.Errorf("read-only must allow reads: %v", err)
	}
	if !strings.HasSuffix(errSafeModeEdit.Error(), "requires confirmation") {
		t.Error("the console re-asks only for messages ending in 'requires confirmation'")
	}
}

func TestReadOnlyRefusedByHandler(t *testing.T) {
	if err := storage.Open(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	defer storage.Close()
	conn := dbConnectionRequest{Driver: "sqlite", SQLitePath: ":memory:", ReadOnly: true}
	rec := serveDatabase(t, http.MethodPost, "/database/query", map[string]any{"connection": conn, "query": "CREATE TABLE t(a)", "confirm": true})
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "read-only") {
		t.Fatalf("got %d %s", rec.Code, rec.Body.String())
	}
	audit := serveDatabase(t, http.MethodGet, "/database/audit", nil)
	if !strings.Contains(audit.Body.String(), `"outcome":"refused"`) {
		t.Fatalf("refusal not in the audit log: %s", audit.Body.String())
	}
}

func TestAuditStatementDropsSecrets(t *testing.T) {
	if got := auditStatement("postgres", "ALTER USER app PASSWORD 's3cret' -- token abc"); strings.Contains(got, "s3cret") || strings.Contains(got, "abc") {
		t.Fatalf("secret kept: %q", got)
	}
	if got := auditStatement("redis", `{"command":"SET","args":["api","tok-123"]}`); strings.Contains(got, "tok-123") || got != "SET" {
		t.Fatalf("redis args kept: %q", got)
	}
	if got := auditStatement("mongodb", `{"operation":"insertOne","collection":"users","document":{"pw":"x1"}}`); strings.Contains(got, "x1") {
		t.Fatalf("mongo document kept: %q", got)
	}
}

func TestIrreversibleQuery(t *testing.T) {
	if !irreversibleQuery("mysql", "TRUNCATE t") || irreversibleQuery("mysql", "SELECT 'drop'") {
		t.Fatal("SQL drop/truncate detection")
	}
	if !irreversibleQuery("mongodb", `{"operation":"dropCollection","collection":"c"}`) {
		t.Fatal("mongo drop")
	}
}

func TestSSHConfigFor(t *testing.T) {
	file := filepath.Join(t.TempDir(), "config")
	_ = os.WriteFile(file, []byte("Host bastion db-*\n  HostName 10.0.0.5\n  User ops\n  Port 2222\n  IdentityFile ~/.ssh/ops\nHost *\n  User fallback\n"), 0o600)
	got := sshConfigFor(file, "db-eu")
	if got["hostname"] != "10.0.0.5" || got["user"] != "ops" || got["port"] != "2222" || got["identityfile"] != "~/.ssh/ops" {
		t.Fatalf("got %v", got)
	}
	if other := sshConfigFor(file, "else"); other["user"] != "fallback" || other["hostname"] != "" {
		t.Fatalf("wildcard: %v", other)
	}
}

func TestHostKeyCallbackRejectsUnknownKeys(t *testing.T) {
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	key, _ := ssh.NewPublicKey(pub)
	addr := &net.TCPAddr{IP: net.IPv4(10, 0, 0, 5), Port: 22}
	unknown, _ := hostKeyCallback("", t.TempDir())
	if err := unknown("10.0.0.5:22", addr, key); err == nil || !strings.Contains(err.Error(), ssh.FingerprintSHA256(key)) {
		t.Fatalf("unknown key must be refused with its fingerprint: %v", err)
	}
	pinned, _ := hostKeyCallback(ssh.FingerprintSHA256(key), t.TempDir())
	if err := pinned("10.0.0.5:22", addr, key); err != nil {
		t.Fatalf("pinned key refused: %v", err)
	}
}

func TestOpenTunnelRejectsUnsupportedTargets(t *testing.T) {
	for _, c := range []dbConnectionRequest{
		{Driver: "sqlite", SSH: sshTunnelConfig{Enabled: true}},
		{Driver: "postgres", DSN: "postgres://x", SSH: sshTunnelConfig{Enabled: true}},
		{Driver: "cassandra", Host: "a,b", SSH: sshTunnelConfig{Enabled: true}},
	} {
		if _, _, err := openTunnel(t.Context(), c); err == nil {
			t.Errorf("%s: expected an error", c.Driver)
		}
	}
	if got, tun, err := openTunnel(t.Context(), dbConnectionRequest{Driver: "postgres", Host: "h"}); err != nil || tun != nil || got.Host != "h" {
		t.Fatal("disabled tunnel must leave the connection unchanged")
	}
}

func TestClientTLSFiles(t *testing.T) {
	c := dbConnectionRequest{TLSCAFile: filepath.Join(t.TempDir(), "missing.pem")}
	if _, err := c.clientTLS("db"); err == nil {
		t.Fatal("missing CA file must fail")
	}
	cfg, err := dbConnectionRequest{SSLMode: "verify-full", tlsServerName: "db.internal"}.clientTLS("127.0.0.1")
	if err != nil || cfg.ServerName != "db.internal" || cfg.InsecureSkipVerify {
		t.Fatalf("tunnelled TLS must verify the real host: %+v %v", cfg, err)
	}
}
