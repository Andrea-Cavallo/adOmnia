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

// AgentQueryScoped come AgentQuery ma con scoping di progetto: se projectRoot è
// valorizzato, la connessione deve avere ProjectRoot uguale (o la connessione deve
// essere esplicitamente globale con ProjectRoot vuoto E projectRoot vuoto).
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
		if eng, err := engineFor(config.Driver); err == nil && eng.Available && eng.Capabilities.ReadOnlyTransactions {
			result = append(result, map[string]string{"id": config.ID, "driver": config.Driver})
		}
	}
	return result, nil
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
