package database

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Capabilities says what one engine supports, so the UI and the agent tools
// never offer SQL features (EXPLAIN, transactions, schemas) to NoSQL engines.
type Capabilities struct {
	// QueryLanguage is "sql", "cql", "mongodb-json", "redis-json" or "elasticsearch-json".
	QueryLanguage string `json:"queryLanguage"`
	Explain       bool   `json:"explain"`
	Analyze       bool   `json:"analyze"`
	Transactions  bool   `json:"transactions"`
	// ReadOnlyTransactions: the engine enforces read-only execution, so agents (MCP) may query it.
	ReadOnlyTransactions bool `json:"readOnlyTransactions"`
	// Schemas: tables and columns can be introspected for the tree and completion.
	Schemas bool `json:"schemas"`
	Pooling bool `json:"pooling"`
	// Cancel: closing the request (Stop in the console) cancels the running statement.
	Cancel bool `json:"cancel"`
}

// engine is the contract every Database Studio engine fulfils. The connection
// lifecycle (open, ping, pool, reconnect, close) is shared in connectionHandle;
// run executes one console query under the request context and returns a
// confirmationError when the statement needs the user's explicit approval.
type engine struct {
	ID           string       `json:"id"`
	Label        string       `json:"label"`
	Kind         string       `json:"kind"` // sql | document | key-value
	Available    bool         `json:"available"`
	Note         string       `json:"note,omitempty"`
	Capabilities Capabilities `json:"capabilities"`
	aliases      []string
	run          func(context.Context, dbQueryRequest) (dbQueryResponse, error)
}

var sqlCaps = Capabilities{QueryLanguage: "sql", Explain: true, Transactions: true, ReadOnlyTransactions: true, Schemas: true, Pooling: true, Cancel: true}

func withAnalyze(c Capabilities) Capabilities { c.Analyze = true; return c }

// duckdbCaps leaves agents (MCP) out: a DuckDB SELECT can read any local file (read_csv, read_text)
// and the driver runs every statement in a string, so a read-only transaction does not contain it.
func duckdbCaps() Capabilities {
	c := withAnalyze(sqlCaps)
	c.ReadOnlyTransactions = false
	return c
}

// engines is the single registry: adding a database = one entry here plus its runner.
var engines = []engine{
	{ID: "postgres", Label: "PostgreSQL", Kind: "sql", Available: true, Capabilities: withAnalyze(sqlCaps), aliases: []string{"postgresql", "pg", "pgx"}, run: runSQLQuery},
	{ID: "mysql", Label: "MySQL / MariaDB", Kind: "sql", Available: true, Capabilities: withAnalyze(sqlCaps), aliases: []string{"mariadb"}, run: runSQLQuery},
	{ID: "sqlite", Label: "SQLite", Kind: "sql", Available: true, Capabilities: sqlCaps, aliases: []string{"sqlite3"}, run: runSQLQuery},
	{ID: "duckdb", Label: "DuckDB", Kind: "sql", Available: duckdbAvailable, Capabilities: duckdbCaps(), aliases: []string{"duck"}, run: runSQLQuery},
	{ID: "mongodb", Label: "MongoDB", Kind: "document", Available: true, aliases: []string{"mongo"}, run: runMongoQuery,
		Capabilities: Capabilities{QueryLanguage: "mongodb-json", Pooling: true, Cancel: true}},
	{ID: "redis", Label: "Redis", Kind: "key-value", Available: true, run: runRedisQuery,
		Capabilities: Capabilities{QueryLanguage: "redis-json", Pooling: true, Cancel: true}},
	{ID: "sqlserver", Label: "SQL Server", Kind: "sql", Available: true, aliases: []string{"mssql"}, run: runSQLServerQuery,
		Capabilities: Capabilities{QueryLanguage: "sql", Transactions: true, ReadOnlyTransactions: true, Schemas: true, Pooling: true, Cancel: true}},
	{ID: "elasticsearch", Label: "Elasticsearch", Kind: "search", Available: true, aliases: []string{"elastic", "es"}, run: runElasticsearchQuery,
		Capabilities: Capabilities{QueryLanguage: "elasticsearch-json", Pooling: true, Cancel: true}},
	{ID: "oracle", Label: "Oracle Database", Kind: "sql", Available: true, aliases: []string{"ora", "oracledb"}, run: runOracleQuery,
		Capabilities: Capabilities{QueryLanguage: "sql", Explain: true, Transactions: true, ReadOnlyTransactions: true, Schemas: true, Pooling: true, Cancel: true}},
	{ID: "cassandra", Label: "Apache Cassandra", Kind: "wide-column", Available: true, aliases: []string{"cql"}, run: runCassandraQuery,
		Capabilities: Capabilities{QueryLanguage: "cql", Schemas: true, Pooling: true, Cancel: true}},
	{ID: "db2", Label: "IBM Db2", Kind: "sql", aliases: []string{"ibmdb2"}, run: runSQLQuery, Capabilities: Capabilities{QueryLanguage: "sql"},
		Note: "Db2 needs IBM CLI/ODBC client libraries, not bundled in the portable build"},
}

func engineFor(driver string) (engine, error) {
	name := strings.ToLower(strings.TrimSpace(driver))
	for _, e := range engines {
		if e.ID == name || slices.Contains(e.aliases, name) {
			return e, nil
		}
	}
	return engine{}, fmt.Errorf("unsupported database driver: %s", driver)
}

// confirmationError is the one error whose text reaches the UI verbatim (HTTP 409):
// the console shows it and re-sends the statement with confirm: true.
type confirmationError string

func (e confirmationError) Error() string { return string(e) }

const (
	errConfirmSQL   = confirmationError("dangerous query requires confirmation")
	errConfirmMongo = confirmationError("dangerous MongoDB operation requires confirmation")
	errConfirmRedis = confirmationError("Redis write requires confirmation")
	errConfirmES    = confirmationError("dangerous Elasticsearch operation requires confirmation")
)

// serverError is a database server message that names the failing object or
// rule (ORA-00942, a CQL "partition key parts missing") and carries no
// connection string or credential: it reaches the UI verbatim.
type serverError string

func (e serverError) Error() string { return string(e) }

// statementError says which statement of a script failed, keeping a server message visible.
func statementError(index, total int, err error) error {
	if total < 2 {
		return err
	}
	if msg, ok := errors.AsType[serverError](err); ok {
		return serverError(fmt.Sprintf("statement %d: %s", index+1, msg))
	}
	return fmt.Errorf("statement %d: %w", index+1, err)
}

// Pool and timeout knobs per connection; zero means the default.
const (
	defaultPoolSize       = 4
	maxPoolSize           = 32
	defaultConnectTimeout = 5 * time.Second
	maxConnectTimeout     = 60 * time.Second
	defaultQueryTimeout   = 30 * time.Second
)

func (c dbConnectionRequest) poolSize() int {
	if c.MaxOpenConns <= 0 {
		return defaultPoolSize
	}
	return min(c.MaxOpenConns, maxPoolSize)
}

func (c dbConnectionRequest) connectTimeout() time.Duration {
	if c.ConnectTimeoutMS <= 0 {
		return defaultConnectTimeout
	}
	return min(max(time.Duration(c.ConnectTimeoutMS)*time.Millisecond, time.Second), maxConnectTimeout)
}

func queryTimeout(ms int) time.Duration {
	if ms <= 0 {
		return defaultQueryTimeout
	}
	return time.Duration(ms) * time.Millisecond
}

// Drivers sometimes echo URIs/DSNs (including credentials). Error responses
// expose only our own confirmation, timeout and cancellation messages.
func safeDatabaseError(err error) string {
	var confirm confirmationError
	var cluster esError
	var server serverError
	switch {
	case errors.As(err, &confirm):
		return confirm.Error()
	case errors.As(err, &server):
		return server.Error()
	case errors.As(err, &cluster):
		return cluster.Error()
	case errors.Is(err, context.DeadlineExceeded):
		return "Database operation timed out. Raise the timeout or narrow the query."
	case errors.Is(err, context.Canceled):
		return "Database operation cancelled."
	}
	return "Database operation failed. Check the connection settings, query and server availability."
}
