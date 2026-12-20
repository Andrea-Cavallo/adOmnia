package database

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"fmt"
	"github.com/Andrea-Cavallo/adOmnia/internal/storage"
	"regexp"
	"strings"
	"time"
)

var agentSQLWrite = regexp.MustCompile(`(?i)\b(INTO|INSERT|UPDATE|DELETE|DROP|ALTER|TRUNCATE|CREATE|REPLACE|MERGE|GRANT|REVOKE|COPY|CALL|EXEC|EXECUTE|DO|SET|PRAGMA|ATTACH|DETACH|LOCK|UNLOCK)\b`)

func validateAgentReadQuery(driver, query string) error {
	code := strings.TrimSpace(maskSQLNonCode(query, backslashEscapesStrings(driver)))
	code = strings.TrimSpace(strings.TrimSuffix(code, ";"))
	fields := strings.Fields(strings.ToUpper(code))
	if len(fields) == 0 || (fields[0] != "SELECT" && fields[0] != "WITH" && fields[0] != "EXPLAIN") || strings.Contains(code, ";") || agentSQLWrite.MatchString(code) {
		return fmt.Errorf("agent queries support one read-only SELECT, WITH or EXPLAIN statement")
	}
	return nil
}

// AgentQuery uses a saved connection; credentials are never part of the agent contract.
// The database transaction enforces read-only execution, including SQL functions and CTEs.
func AgentQuery(parent context.Context, connectionID, query string, limit int) (any, error) {
	if strings.TrimSpace(connectionID) == "" || strings.TrimSpace(query) == "" {
		return nil, fmt.Errorf("connectionId and query are required")
	}
	config, err := savedConfig(connectionID)
	if err != nil {
		return nil, fmt.Errorf("saved connection not found")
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
		if eng, err := engineFor(config.Driver); err == nil && eng.Available && eng.Capabilities.ReadOnlyTransactions {
			result = append(result, map[string]string{"id": config.ID, "driver": config.Driver})
		}
	}
	return result, nil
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
