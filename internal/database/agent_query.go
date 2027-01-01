package database

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"fmt"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/storage"
)

var agentSQLWrite = regexp.MustCompile(`(?i)\b(INTO|INSERT|UPDATE|DELETE|DROP|ALTER|TRUNCATE|CREATE|REPLACE|MERGE|GRANT|REVOKE|COPY|CALL|EXEC|EXECUTE|DO|SET|PRAGMA|ATTACH|DETACH|LOCK|UNLOCK)\b`)

func validateAgentReadQuery(driver, query string) error {
	code := strings.TrimSpace(maskSQLNonCode(query, backslashEscapesStrings(driver)))
	code = strings.TrimSpace(strings.TrimSuffix(code, ";"))
	fields := strings.Fields(strings.ToUpper(code))
	// F-be88b38511: pg_cancel/pg_terminate_backend run inside a read-only
	// transaction too, so the agent gate refuses them like the console policy.
	if len(fields) == 0 || (fields[0] != "SELECT" && fields[0] != "WITH" && fields[0] != "EXPLAIN") || strings.Contains(code, ";") || agentSQLWrite.MatchString(code) || pgSessionAction.MatchString(code) {
		return fmt.Errorf("agent queries support one read-only SELECT, WITH or EXPLAIN statement")
	}
	return nil
}

// AgentQuery uses a saved connection; credentials are never part of the agent contract.
// The database transaction enforces read-only execution, including SQL functions and CTEs.
func AgentQuery(parent context.Context, connectionID, query string, limit int) (any, error) {
	return AgentQueryScoped(parent, "", connectionID, query, limit)
}

// AgentQueryScoped come AgentQuery ma con scoping di progetto. Regole di accesso:
//   - projectRoot vuoto (nessun progetto aperto): solo connessioni globali (ProjectRoot vuoto).
//   - projectRoot valorizzato: solo connessioni con ProjectRoot uguale a projectRoot.
//     Le connessioni personali (ProjectRoot vuoto) NON sono esposte all'agente di progetto.
//
// SECURITY(F-f9a4f13f25): senza scoping l'agente di un progetto leggeva tutte le
// connessioni salvate, incluse quelle personali e di altri progetti.
func AgentQueryScoped(parent context.Context, projectRoot, connectionID, query string, limit int) (any, error) {
	if strings.TrimSpace(connectionID) == "" || strings.TrimSpace(query) == "" {
		return nil, fmt.Errorf("connectionId and query are required")
	}
	config, err := savedConfig(connectionID)
	if err != nil {
		return nil, fmt.Errorf("saved connection not found")
	}
	// SECURITY(F-f9a4f13f25): verifica che la connessione appartenga al progetto
	// della sessione. Connessioni con ProjectRoot diverso (o personali quando
	// il progetto è valorizzato) vengono rifiutate.
	if !connectionAllowedForProject(config, projectRoot) {
		return nil, fmt.Errorf("connection is not shared with this project")
	}
	eng, engErr := engineFor(config.Driver)
	if engErr != nil || !eng.Available {
		return nil, fmt.Errorf("unsupported database driver: %s", config.Driver)
	}
	if eng.Kind == "sql" && !eng.Capabilities.ReadOnlyTransactions {
		return nil, fmt.Errorf("agent queries are not available for %s: read-only access cannot be enforced", eng.Label)
	}
	// NoSQL engines (document, key-value, search, wide-column) don't have
	// database/sql read-only transactions: they go through their own runner
	// with the same read-only classification as the console policy.
	if eng.Kind != "sql" {
		return agentQueryNoSQL(parent, config, eng, query, limit)
	}
	config, err = resolveCredentials(config)
	if err != nil {
		return nil, fmt.Errorf("%s", safeDatabaseError(err))
	}
	config, tunnel, err := openTunnel(parent, config)
	if err != nil {
		return nil, fmt.Errorf("%s", safeDatabaseError(err))
	}
	defer tunnel.close()
	start := time.Now()
	var auditErr error
	var auditRows int
	defer func() {
		recordOperation("agent", dbQueryRequest{Connection: config, Query: query}, dbQueryResponse{Rows: make([]map[string]any, auditRows)}, auditErr, time.Since(start))
	}()
	db, driver, err := openDatabase(config)
	if err != nil {
		return nil, fmt.Errorf("%s", safeDatabaseError(err))
	}
	defer db.Close()
	if err := validateAgentReadQuery(driver, query); err != nil {
		auditErr = policyError(err.Error())
		return nil, err
	}
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()
	conn, err := db.Conn(ctx)
	if err != nil {
		return nil, fmt.Errorf("%s", safeDatabaseError(err))
	}
	defer conn.Close()
	if driver == "oracle" {
		query = strings.TrimRight(strings.TrimSpace(query), "; \n\t") // a trailing ';' is ORA-00933
	}
	if driver == "sqlite" || driver == "sqlite3" {
		if _, err = conn.ExecContext(ctx, "PRAGMA query_only = ON"); err != nil {
			return nil, err
		}
	}
	tx, err := beginReadOnly(ctx, conn, driver)
	if err != nil {
		return nil, fmt.Errorf("%s", safeDatabaseError(err))
	}
	defer func() { _ = tx.Rollback() }()
	rows, err := tx.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("%s", safeDatabaseError(err))
	}
	defer rows.Close()
	if limit <= 0 || limit > 200 {
		limit = 200
	}
	columns, _, result, limited, err := scanRows(rows, limit)
	if err != nil {
		auditErr = err
		return nil, fmt.Errorf("%s", safeDatabaseError(err))
	}
	auditRows = len(result)
	return map[string]any{"columns": columns, "rows": result, "limited": limited}, nil
}

// agentQueryNoSQL runs a read-only query on a NoSQL engine (MongoDB, Redis,
// Elasticsearch, Cassandra) through the engine's own runner. The query is
// classified with the same rules as the console policy: only read operations
// are allowed, and the result is capped at 200 rows/documents.
func agentQueryNoSQL(parent context.Context, config dbConnectionRequest, eng engine, query string, limit int) (any, error) {
	if isWriteQuery(eng.ID, query) {
		return nil, fmt.Errorf("agent queries support read-only operations only")
	}
	resolved, err := resolveCredentials(config)
	if err != nil {
		return nil, fmt.Errorf("%s", safeDatabaseError(err))
	}
	resolved, tunnel, err := openTunnel(parent, resolved)
	if err != nil {
		return nil, fmt.Errorf("%s", safeDatabaseError(err))
	}
	defer tunnel.close()
	start := time.Now()
	var auditErr error
	defer func() {
		recordOperation("agent", dbQueryRequest{Connection: resolved, Query: query}, dbQueryResponse{}, auditErr, time.Since(start))
	}()
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()
	if limit <= 0 || limit > 200 {
		limit = 200
	}
	req := dbQueryRequest{Connection: resolved, Query: query, Limit: limit, TimeoutMS: 10000}
	resp, err := eng.run(ctx, req)
	if err != nil {
		auditErr = err
		return nil, fmt.Errorf("%s", safeDatabaseError(err))
	}
	return map[string]any{
		"columns":   resp.Columns,
		"rows":      resp.Rows,
		"limited":   resp.Limited,
		"driver":    resp.Driver,
		"documents": resp.Documents,
	}, nil
}

// AgentConnections returns identifiers and driver names, never connection strings or credentials.
func AgentConnections() (any, error) {
	return AgentConnectionsScoped("")
}

// AgentConnectionsScoped come AgentConnections ma filtra per projectRoot.
// SECURITY(F-f9a4f13f25): vede solo le connessioni condivise con il progetto.
func AgentConnectionsScoped(projectRoot string) (any, error) {
	raw, err := storage.Get("database", "connections")
	if err != nil {
		return nil, err
	}
	var configs []dbConnectionRequest
	if err = json.Unmarshal(raw, &configs); err != nil {
		return nil, fmt.Errorf("saved connections unavailable")
	}
	result := []map[string]string{}
	for _, config := range configs {
		if !connectionAllowedForProject(config, projectRoot) {
			continue
		}
		eng, err := engineFor(config.Driver)
		if err != nil || !eng.Available {
			continue
		}
		// SQL engines need read-only transactions; NoSQL engines are read-only
		// by classification (isWriteQuery) in agentQueryNoSQL.
		if !eng.Capabilities.ReadOnlyTransactions && eng.Kind == "sql" {
			continue
		}
		result = append(result, map[string]string{
			"id":          config.ID,
			"driver":      config.Driver,
			"name":        config.Name,
			"environment": config.environment(),
			"database":    config.Database,
			"kind":        eng.Kind,
		})
	}
	return result, nil
}

// AgentSchema returns the tables, columns and keys of a saved connection.
// It runs the same catalog queries as the Schema Explorer, read-only.
func AgentSchema(parent context.Context, connectionID, schema string) (any, error) {
	return AgentSchemaScoped(parent, "", connectionID, schema)
}

// AgentSchemaScoped come AgentSchema ma con scoping di progetto.
func AgentSchemaScoped(parent context.Context, projectRoot, connectionID, schema string) (any, error) {
	if strings.TrimSpace(connectionID) == "" {
		return nil, fmt.Errorf("connectionId is required")
	}
	config, err := savedConfig(connectionID)
	if err != nil {
		return nil, fmt.Errorf("saved connection not found")
	}
	if !connectionAllowedForProject(config, projectRoot) {
		return nil, fmt.Errorf("connection is not shared with this project")
	}
	eng, err := engineFor(config.Driver)
	if err != nil || !eng.Available || !eng.Capabilities.Schemas {
		return nil, fmt.Errorf("schema reading is not available for %s", config.Driver)
	}
	config, err = resolveCredentials(config)
	if err != nil {
		return nil, fmt.Errorf("%s", safeDatabaseError(err))
	}
	config, tunnel, err := openTunnel(parent, config)
	if err != nil {
		return nil, fmt.Errorf("%s", safeDatabaseError(err))
	}
	defer tunnel.close()
	db, driver, err := openDatabase(config)
	if err != nil {
		return nil, fmt.Errorf("%s", safeDatabaseError(err))
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()

	// List tables.
	tablesQuery := listTablesQuery(driver)
	if tablesQuery == "" {
		return nil, fmt.Errorf("schema reading is not available for %s", driver)
	}
	var schemaArg any = schema
	if driver == "oracle" && schema == "" {
		schemaArg = nil
	}
	rows, err := db.QueryContext(ctx, tablesQuery, schemaArg)
	if err != nil {
		return nil, fmt.Errorf("%s", safeDatabaseError(err))
	}
	var tables []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return nil, fmt.Errorf("%s", safeDatabaseError(err))
		}
		tables = append(tables, name)
	}
	rows.Close()
	if len(tables) > 500 {
		tables = tables[:500]
	}

	// Columns and primary keys for each table.
	type columnInfo struct {
		Name       string `json:"name"`
		Type       string `json:"type"`
		Nullable   bool   `json:"nullable"`
		PrimaryKey bool   `json:"primaryKey,omitempty"`
	}
	type tableSchema struct {
		Name    string       `json:"name"`
		Columns []columnInfo `json:"columns"`
	}
	result := make([]tableSchema, 0, len(tables))
	colsQuery := tableColumnsQuery(driver)
	for _, table := range tables {
		entry := tableSchema{Name: table, Columns: []columnInfo{}}
		if colsQuery != "" {
			crows, err := db.QueryContext(ctx, colsQuery, schemaArg, table)
			if err == nil {
				for crows.Next() {
					var c columnInfo
					var nullable string
					var def sql.NullString
					var pk int
					if err := crows.Scan(&c.Name, &c.Type, &nullable, &def, &pk); err == nil {
						c.Nullable = !strings.EqualFold(nullable, "NO")
						c.PrimaryKey = pk == 1
						entry.Columns = append(entry.Columns, c)
					}
				}
				crows.Close()
			}
		}
		result = append(result, entry)
	}
	return map[string]any{
		"connectionId": connectionID,
		"driver":       driver,
		"schema":       schema,
		"tables":       result,
	}, nil
}

// connectionAllowedForProject decide se una connessione è visibile all'agente
// per un dato projectRoot. Regole:
//   - projectRoot vuoto (contesto non di progetto): solo connessioni globali (ProjectRoot vuoto).
//   - projectRoot valorizzato: solo connessioni con ProjectRoot uguale a projectRoot.
//     Le connessioni personali/globali (ProjectRoot vuoto) NON sono esposte all'agente
//     di progetto, per evitare cross-project e personal-data leak.
func connectionAllowedForProject(config dbConnectionRequest, projectRoot string) bool {
	configRoot := strings.TrimSpace(config.ProjectRoot)
	wantRoot := strings.TrimSpace(projectRoot)
	if wantRoot == "" {
		return configRoot == ""
	}
	return configRoot != "" && pathsEqual(configRoot, wantRoot)
}

// pathsEqual confronta due path risolvendoli in assoluto (case-insensitive su Windows).
func pathsEqual(a, b string) bool {
	absA, errA := filepath.Abs(a)
	absB, errB := filepath.Abs(b)
	if errA != nil || errB != nil {
		return a == b
	}
	if runtime.GOOS == "windows" {
		return strings.EqualFold(absA, absB)
	}
	return absA == absB
}

// beginReadOnly starts a transaction the server keeps read-only. go-ora has no
// ReadOnly option, so Oracle gets SET TRANSACTION READ ONLY as its first statement.
func beginReadOnly(ctx context.Context, conn *sql.Conn, driver string) (*sql.Tx, error) {
	if driver != "oracle" {
		return conn.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	}
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, "SET TRANSACTION READ ONLY"); err != nil {
		_ = tx.Rollback()
		return nil, err
	}
	return tx, nil
}
