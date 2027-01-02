package database

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
	"github.com/Andrea-Cavallo/adOmnia/internal/storage"
)

// TestConnectionAllowedForProjectAndPathsEqual covers the project-scoping rule
// directly: a personal (global) connection is visible only outside a project, a
// project connection only inside its own root, never inside another project.
func TestConnectionAllowedForProjectAndPathsEqual(t *testing.T) {
	root := t.TempDir()
	other := t.TempDir()
	cases := []struct {
		name       string
		configRoot string
		wantRoot   string
		want       bool
	}{
		{"global visible without project", "", "", true},
		{"global hidden inside a project", "", root, false},
		{"project visible in its root", root, root, true},
		{"project hidden without project", root, "", false},
		{"project hidden in another root", root, other, false},
		{"whitespace roots are trimmed", "  " + root + " ", " " + root, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cfg := dbConnectionRequest{ProjectRoot: c.configRoot}
			if got := connectionAllowedForProject(cfg, c.wantRoot); got != c.want {
				t.Fatalf("connectionAllowedForProject(%q, %q) = %v, want %v", c.configRoot, c.wantRoot, got, c.want)
			}
		})
	}

	if !pathsEqual(root, root) || pathsEqual(root, other) {
		t.Fatal("pathsEqual must compare resolved absolute paths")
	}
	// A relative path and its absolute form are the same location.
	abs, err := filepath.Abs(root)
	if err != nil {
		t.Fatal(err)
	}
	if !pathsEqual(root, abs) {
		t.Fatalf("pathsEqual(%q, %q) must be true", root, abs)
	}
	// Case folds only on Windows, where the filesystem is case-insensitive.
	upper := strings.ToUpper(root)
	if got := pathsEqual(root, upper); got != (runtime.GOOS == "windows") {
		t.Fatalf("pathsEqual case fold on %s = %v", runtime.GOOS, got)
	}
}

// TestAgentQueryScopedEnforcesProjectScoping runs the agent query gate against
// saved connections: personal connections stay out of a project session, project
// connections stay out of a personal session, and every refusal is clean.
func TestAgentQueryScopedEnforcesProjectScoping(t *testing.T) {
	ctx := context.Background()
	projectRoot := t.TempDir()
	globalDB := newSQLiteFile(t, "CREATE TABLE t (id INTEGER); INSERT INTO t VALUES (1), (2)")
	projectDB := newSQLiteFile(t, "CREATE TABLE p (id INTEGER); INSERT INTO p VALUES (7)")
	openSavedConnections(t,
		dbConnectionRequest{ID: "global", Driver: "sqlite", SQLitePath: globalDB, Name: "Global"},
		dbConnectionRequest{ID: "proj", Driver: "sqlite", SQLitePath: projectDB, ProjectRoot: projectRoot, Name: "Project"},
		dbConnectionRequest{ID: "other", Driver: "sqlite", SQLitePath: projectDB, ProjectRoot: t.TempDir(), Name: "Other project"},
		dbConnectionRequest{ID: "duck", Driver: "duckdb", DSN: ":memory:", Name: "Duck"},
		dbConnectionRequest{ID: "bad", Driver: "informix", Name: "Bad driver"},
		dbConnectionRequest{ID: "badvars", Driver: "sqlite", SQLitePath: globalDB, Variables: "{"},
		dbConnectionRequest{ID: "sshsql", Driver: "sqlite", SQLitePath: globalDB, SSH: sshTunnelConfig{Enabled: true, Host: "127.0.0.1", Port: 1}},
		dbConnectionRequest{ID: "pg", Driver: "postgres", Host: "127.0.0.1", Port: 1, Database: "db", User: "u", Password: "p"},
	)

	refused := []struct {
		name         string
		projectRoot  string
		connectionID string
		want         string
	}{
		{"unknown connection", "", "missing", "saved connection not found"},
		{"personal connection inside project", projectRoot, "global", "connection is not shared with this project"},
		{"project connection without project", "", "proj", "connection is not shared with this project"},
		{"project connection in another project", projectRoot, "other", "connection is not shared with this project"},
		{"unknown driver", "", "bad", "unsupported database driver: informix"},
	}
	for _, c := range refused {
		t.Run(c.name, func(t *testing.T) {
			if _, err := AgentQueryScoped(ctx, c.projectRoot, c.connectionID, "SELECT 1", 100); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("AgentQueryScoped(%q, %q) error = %v, want %q", c.projectRoot, c.connectionID, err, c.want)
			}
		})
	}

	// DuckDB cannot enforce read-only transactions: refused without the driver
	// (unavailable) and with it (no read-only mode), never queryable by the agent.
	if _, err := AgentQueryScoped(ctx, "", "duck", "SELECT 1", 100); err == nil ||
		(!strings.Contains(err.Error(), "unsupported database driver") && !strings.Contains(err.Error(), "read-only access cannot be enforced")) {
		t.Fatalf("duckdb agent query = %v", err)
	}

	// Credential resolution and tunnel failures surface as clean messages.
	if _, err := AgentQueryScoped(ctx, "", "badvars", "SELECT 1", 100); err == nil {
		t.Fatal("invalid variables must fail credential resolution")
	}
	if _, err := AgentQueryScoped(ctx, "", "sshsql", "SELECT 1", 100); err == nil {
		t.Fatal("SSH tunnel on a local SQLite file must be refused")
	}

	// An unreachable server fails at connect time with the safe message.
	if _, err := AgentQueryScoped(ctx, "", "pg", "SELECT 1", 100); err == nil {
		t.Fatal("postgres on a closed port must fail to connect")
	}

	// The scoping rules still allow the legitimate reads.
	result, err := AgentQueryScoped(ctx, "", "global", "SELECT id FROM t ORDER BY id", 100)
	if err != nil {
		t.Fatalf("global read: %v", err)
	}
	rows := result.(map[string]any)["rows"].([]map[string]any)
	if len(rows) != 2 {
		t.Fatalf("global rows = %v", rows)
	}
	result, err = AgentQueryScoped(ctx, projectRoot, "proj", "SELECT id FROM p", 100)
	if err != nil {
		t.Fatalf("project read: %v", err)
	}
	if rows := result.(map[string]any)["rows"].([]map[string]any); len(rows) != 1 || fmt.Sprint(rows[0]["id"]) != "7" {
		t.Fatalf("project rows = %v", rows)
	}
}

// TestAgentQueryNoSQLReadOnlyGate runs the NoSQL branch of the agent gate
// against the fake MongoDB server: reads pass through the engine runner with
// the row cap, writes are refused by classification, and infrastructure
// failures (credentials, tunnel, server) stay clean.
func TestAgentQueryNoSQLReadOnlyGate(t *testing.T) {
	ctx := context.Background()
	fake := startFakeMongo(t)
	openSavedConnections(t,
		dbConnectionRequest{ID: "mongo", Driver: "mongodb", DSN: fake.uri(), Database: "shop", Collection: "users"},
		dbConnectionRequest{ID: "mongobadvars", Driver: "mongodb", DSN: fake.uri(), Database: "shop", Variables: "{"},
		dbConnectionRequest{ID: "mongossh", Driver: "mongodb", DSN: fake.uri(), Database: "shop", SSH: sshTunnelConfig{Enabled: true, Host: "127.0.0.1", Port: 1}},
	)
	find := `{"operation":"find","filter":{}}`

	for _, limit := range []int{100, 0, 5000} {
		result, err := AgentQuery(ctx, "mongo", find, limit)
		if err != nil {
			t.Fatalf("find with limit %d: %v", limit, err)
		}
		out := result.(map[string]any)
		if out["driver"] != "mongodb" || len(out["rows"].([]map[string]any)) != 2 {
			t.Fatalf("find with limit %d = %v", limit, out)
		}
	}

	// Writes are refused by the same classification as the console policy.
	for _, query := range []string{
		`{"operation":"insert","documents":[{"a":1}]}`,
		`{"operation":"update","filter":{},"update":{"$set":{"a":1}}}`,
		`{"operation":"dropDatabase"}`,
		`not json at all`,
	} {
		if _, err := AgentQuery(ctx, "mongo", query, 100); err == nil || !strings.Contains(err.Error(), "read-only") {
			t.Fatalf("write %s allowed: %v", query, err)
		}
	}

	// Credential and tunnel failures happen before any server round trip.
	if _, err := AgentQuery(ctx, "mongobadvars", find, 100); err == nil {
		t.Fatal("invalid variables must fail credential resolution")
	}
	if _, err := AgentQuery(ctx, "mongossh", find, 100); err == nil {
		t.Fatal("SSH tunnel with a DSN must be refused")
	}

	// A server-side failure reaches the agent as the safe message.
	fake.fail("find", "boom")
	if _, err := AgentQuery(ctx, "mongo", find, 100); err == nil {
		t.Fatal("a failing find must surface an error")
	}
}

// agentSchemaView is the JSON shape the agent schema tool returns: the local
// result types are unexported, so the test reads the serialized contract.
type agentSchemaView struct {
	ConnectionID string `json:"connectionId"`
	Driver       string `json:"driver"`
	Tables       []struct {
		Name    string `json:"name"`
		Columns []struct {
			Name       string `json:"name"`
			Type       string `json:"type"`
			Nullable   bool   `json:"nullable"`
			PrimaryKey bool   `json:"primaryKey"`
		} `json:"columns"`
	} `json:"tables"`
}

func decodeAgentSchema(t *testing.T, result any) agentSchemaView {
	t.Helper()
	raw, err := jsonutil.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	var out agentSchemaView
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// TestAgentSchemaScopedListsSQLiteCatalog reads the schema tool against a real
// SQLite file and walks every refusal branch: missing connection, wrong project,
// engines without schema support, credential, tunnel and connect failures.
func TestAgentSchemaScopedListsSQLiteCatalog(t *testing.T) {
	ctx := context.Background()
	projectRoot := t.TempDir()
	dbPath := newSQLiteFile(t, `
CREATE TABLE people (id INTEGER PRIMARY KEY, name TEXT NOT NULL, city TEXT);
INSERT INTO people VALUES (1, 'Ada', 'London');
CREATE TABLE logs (msg TEXT);
`)
	openSavedConnections(t,
		dbConnectionRequest{ID: "sch", Driver: "sqlite", SQLitePath: dbPath},
		dbConnectionRequest{ID: "schproj", Driver: "sqlite", SQLitePath: dbPath, ProjectRoot: projectRoot},
		dbConnectionRequest{ID: "schredis", Driver: "redis", Host: "127.0.0.1"},
		dbConnectionRequest{ID: "schcass", Driver: "cassandra", Host: "127.0.0.1", Port: 1},
		dbConnectionRequest{ID: "schbadvars", Driver: "sqlite", SQLitePath: dbPath, Variables: "{"},
		dbConnectionRequest{ID: "schssh", Driver: "sqlite", SQLitePath: dbPath, SSH: sshTunnelConfig{Enabled: true, Host: "127.0.0.1", Port: 1}},
		dbConnectionRequest{ID: "schpg", Driver: "postgres", Host: "127.0.0.1", Port: 1, Database: "db"},
	)

	result, err := AgentSchema(ctx, "sch", "")
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	out := decodeAgentSchema(t, result)
	if out.ConnectionID != "sch" || out.Driver != "sqlite" {
		t.Fatalf("schema meta = %+v", out)
	}
	if len(out.Tables) != 2 || out.Tables[0].Name != "logs" || out.Tables[1].Name != "people" {
		t.Fatalf("tables = %+v", out.Tables)
	}
	people := out.Tables[1]
	if len(people.Columns) != 3 || !people.Columns[0].PrimaryKey || people.Columns[0].Name != "id" || people.Columns[1].Nullable {
		t.Fatalf("people columns = %+v", people.Columns)
	}

	// The same connection is visible inside its project scope.
	if _, err := AgentSchemaScoped(ctx, projectRoot, "schproj", ""); err != nil {
		t.Fatalf("project schema: %v", err)
	}

	refused := []struct {
		name         string
		projectRoot  string
		connectionID string
		want         string
	}{
		{"empty connection id", "", "", "connectionId is required"},
		{"unknown connection", "", "missing", "saved connection not found"},
		{"personal connection inside project", projectRoot, "sch", "connection is not shared with this project"},
		{"engine without schemas", "", "schredis", "schema reading is not available for redis"},
	}
	for _, c := range refused {
		t.Run(c.name, func(t *testing.T) {
			if _, err := AgentSchemaScoped(ctx, c.projectRoot, c.connectionID, ""); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("AgentSchemaScoped(%q, %q) error = %v, want %q", c.projectRoot, c.connectionID, err, c.want)
			}
		})
	}

	// Credential, tunnel and connect failures all surface as errors.
	for _, id := range []string{"schbadvars", "schssh", "schcass", "schpg"} {
		if _, err := AgentSchema(ctx, id, ""); err == nil {
			t.Fatalf("%s must fail", id)
		}
	}
}

// TestAgentSchemaCapsTableList verifies the agent schema tool never returns
// more than 500 tables, however many the database holds.
func TestAgentSchemaCapsTableList(t *testing.T) {
	var setup strings.Builder
	for i := range 501 {
		fmt.Fprintf(&setup, "CREATE TABLE t%03d (id INTEGER PRIMARY KEY, v TEXT);\n", i)
	}
	dbPath := newSQLiteFile(t, setup.String())
	openSavedConnections(t, dbConnectionRequest{ID: "many", Driver: "sqlite", SQLitePath: dbPath})

	result, err := AgentSchema(context.Background(), "many", "")
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	if tables := decodeAgentSchema(t, result).Tables; len(tables) != 500 {
		t.Fatalf("tables = %d, want the 500 cap", len(tables))
	}
}

// TestAgentConnectionsScopedFilters lists only the connections an agent session
// may see: global connections outside a project, project connections inside
// their root, and never engines that cannot enforce read-only access.
func TestAgentConnectionsScopedFilters(t *testing.T) {
	// With the store closed the listing fails cleanly instead of panicking.
	storage.Close()
	if _, err := AgentConnectionsScoped(""); err == nil {
		t.Fatal("AgentConnectionsScoped without an open store must fail")
	}

	projectRoot := t.TempDir()
	dbPath := newSQLiteFile(t, "CREATE TABLE t (id INTEGER)")
	openSavedConnections(t,
		dbConnectionRequest{ID: "g1", Driver: "sqlite", SQLitePath: dbPath, Name: "Global SQL", Database: "main"},
		dbConnectionRequest{ID: "g2", Driver: "redis", Host: "127.0.0.1", Name: "Global Redis"},
		dbConnectionRequest{ID: "g3", Driver: "duckdb", DSN: ":memory:", Name: "Global Duck"},
		dbConnectionRequest{ID: "g4", Driver: "informix", Name: "Unknown"},
		dbConnectionRequest{ID: "p1", Driver: "sqlite", SQLitePath: dbPath, ProjectRoot: projectRoot, Name: "Project SQL"},
	)

	ids := func(result any) map[string]map[string]string {
		t.Helper()
		out := map[string]map[string]string{}
		for _, entry := range result.([]map[string]string) {
			out[entry["id"]] = entry
		}
		return out
	}

	global := ids(mustAgentConnections(t, ""))
	if len(global) != 2 || global["g1"] == nil || global["g2"] == nil {
		t.Fatalf("global connections = %v", global)
	}
	if global["g1"]["kind"] != "sql" || global["g1"]["driver"] != "sqlite" || global["g1"]["name"] != "Global SQL" || global["g1"]["database"] != "main" {
		t.Fatalf("g1 entry = %v", global["g1"])
	}
	if global["g2"]["kind"] != "key-value" {
		t.Fatalf("g2 entry = %v", global["g2"])
	}

	project := ids(mustAgentConnections(t, projectRoot))
	if len(project) != 1 || project["p1"] == nil {
		t.Fatalf("project connections = %v", project)
	}
}

func mustAgentConnections(t *testing.T, projectRoot string) any {
	t.Helper()
	result, err := AgentConnectionsScoped(projectRoot)
	if err != nil {
		t.Fatalf("AgentConnectionsScoped(%q): %v", projectRoot, err)
	}
	return result
}

// TestBeginReadOnlyOracleFailureRollsBack verifies the Oracle branch of
// beginReadOnly: when the SET TRANSACTION READ ONLY statement is refused, the
// transaction is rolled back and the error returned instead of a writable tx.
// A SQLite connection stands in for the server: it refuses the Oracle statement.
func TestBeginReadOnlyOracleFailureRollsBack(t *testing.T) {
	ctx := context.Background()
	db, _, err := openDatabase(dbConnectionRequest{Driver: "sqlite", SQLitePath: ":memory:"})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	conn, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	if tx, err := beginReadOnly(ctx, conn, "oracle"); err == nil || tx != nil {
		t.Fatalf("oracle branch on a refusing server = tx %v, err %v", tx, err)
	}

	// The standard branch still opens a read-only transaction.
	tx, err := beginReadOnly(ctx, conn, "sqlite")
	if err != nil {
		t.Fatalf("sqlite read-only tx: %v", err)
	}
	_ = tx.Rollback()
}
