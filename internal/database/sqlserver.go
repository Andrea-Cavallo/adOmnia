package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	mssql "github.com/microsoft/go-mssqldb"
)

// sqlServerDSN builds a sqlserver:// URL from the connection fields. An empty
// user means integrated authentication: Windows SSPI on Windows (the driver
// registers it by itself), NTLM elsewhere.
func sqlServerDSN(c dbConnectionRequest) string {
	if dsn := strings.TrimSpace(c.DSN); dsn != "" {
		return dsn
	}
	host := strings.TrimSpace(c.Host)
	if host == "" {
		host = "127.0.0.1"
	}
	port := c.Port
	if port == 0 {
		port = 1433
	}
	u := &url.URL{Scheme: "sqlserver", Host: net.JoinHostPort(host, strconv.Itoa(port))}
	if c.User != "" {
		u.User = url.UserPassword(c.User, c.Password)
	}
	q := url.Values{}
	q.Set("app name", "adOmnia")
	if c.Database != "" {
		q.Set("database", c.Database)
	}
	switch c.SSLMode {
	case "disable":
		q.Set("encrypt", "disable")
	case "require": // encrypted, certificate not checked (self-signed dev servers)
		q.Set("encrypt", "true")
		q.Set("TrustServerCertificate", "true")
	case "verify-ca", "verify-full":
		q.Set("encrypt", "true")
		if c.tlsServerName != "" {
			q.Set("hostNameInCertificate", c.tlsServerName)
		}
	}
	if ca := strings.TrimSpace(c.TLSCAFile); ca != "" {
		q.Set("certificate", ca) // go-mssqldb verifies the server with this CA; it has no client certificates
	}
	if extra := strings.TrimPrefix(strings.TrimSpace(c.Options), "?"); extra != "" {
		if parsed, err := url.ParseQuery(extra); err == nil {
			maps.Copy(q, parsed)
		}
	}
	u.RawQuery = q.Encode()
	return u.String()
}

// GO is a client-side batch separator (sqlcmd, SSMS), not T-SQL: split on it.
// ponytail: a line that is only "GO" inside a string literal would split too; sqlcmd has the same rule.
var tsqlBatchRe = regexp.MustCompile(`(?im)^[ \t]*GO[ \t]*;?[ \t]*$`)

func splitTSQLBatches(query string) []string {
	var batches []string
	for _, part := range tsqlBatchRe.Split(query, -1) {
		if strings.TrimSpace(part) != "" {
			batches = append(batches, strings.TrimSpace(part))
		}
	}
	return batches
}

// tsqlReturnsRows: batches that may produce a result set go through Query,
// the others through Exec so the console can show the affected row count.
func tsqlReturnsRows(batch string) bool {
	switch statementType(batch) {
	case "SELECT", "WITH", "EXEC", "EXECUTE", "DECLARE", "SP_HELP", "SP_COLUMNS":
		return true
	}
	return false
}

// runSQLServerQuery runs T-SQL batches on one session (SET options and #temp
// tables survive between batches) and returns the last batch's result. The
// row cap is applied while reading: T-SQL has no LIMIT and rewriting the query
// with TOP would change its meaning.
func runSQLServerQuery(parent context.Context, req dbQueryRequest) (dbQueryResponse, error) {
	if req.Explain || req.Analyze {
		return dbQueryResponse{}, errors.New("SQL Server: run SET SHOWPLAN_XML ON, GO, then the query to see its plan")
	}
	destructive, strict := destructiveQuery("sqlserver", req.Query)
	if strict && !req.Confirm {
		return dbQueryResponse{}, errConfirmSQL
	}
	batches := splitTSQLBatches(req.Query)
	if len(batches) == 0 {
		return dbQueryResponse{}, errors.New("query is empty")
	}
	db, cleanup, err := sqlTarget(req)
	if err != nil {
		return dbQueryResponse{}, err
	}
	defer cleanup()
	ctx, cancel := context.WithTimeout(parent, queryTimeout(req.TimeoutMS))
	defer cancel()
	conn, err := db.Conn(ctx)
	if err != nil {
		return dbQueryResponse{}, err
	}
	defer conn.Close()
	start := time.Now()
	resp := dbQueryResponse{Driver: "sqlserver", Destructive: destructive}
	for _, batch := range batches {
		resp = dbQueryResponse{Driver: "sqlserver", Destructive: destructive, StatementType: statementType(batch)}
		if err := runSessionStatement(ctx, conn, batch, tsqlReturnsRows(batch), req.Limit, &resp); err != nil {
			return dbQueryResponse{}, err
		}
	}
	if len(batches) > 1 {
		resp.StatementType = "BATCH"
	}
	resp.DurationMS = time.Since(start).Milliseconds()
	return resp, nil
}

// sqlSession is a *sql.Conn or a *sql.Tx: one server session that keeps state between statements.
type sqlSession interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

// runSessionStatement runs one statement of a script; the row cap is applied while
// reading, so dialects without LIMIT (T-SQL, Oracle) are not rewritten.
func runSessionStatement(ctx context.Context, conn sqlSession, batch string, returnsRows bool, limit int, resp *dbQueryResponse, args ...any) error {
	if !returnsRows {
		res, err := conn.ExecContext(ctx, batch, args...) // NOSONAR -- the SQL console runs the statement the user typed on their own connection
		if err != nil {
			return err
		}
		resp.RowsAffected, _ = res.RowsAffected()
		return nil
	}
	// A truncated read must not drain the rest of a huge result: cancel first, then close.
	readCtx, stop := context.WithCancel(ctx)
	defer stop()
	rows, err := conn.QueryContext(readCtx, batch, args...) // NOSONAR -- same as above
	if err != nil {
		return err
	}
	cols, meta, out, truncated, err := scanRows(rows, limit)
	var extra []resultSet
	for err == nil && !truncated && rows.NextResultSet() {
		if len(extra) == maxResultSets {
			resp.Warning = fmt.Sprintf("The batch returned more than %d result sets; showing the first %d.", maxResultSets+1, maxResultSets+1)
			break
		}
		var set resultSet
		set.Columns, set.ColumnTypes, set.Rows, set.Limited, err = scanRows(rows, limit)
		truncated = set.Limited
		extra = append(extra, set)
	}
	if truncated {
		stop()
	}
	_ = rows.Close() // its error after a deliberate cancel is expected
	if err != nil {
		return err
	}
	resp.Columns, resp.ColumnTypes, resp.Rows, resp.Limited, resp.ResultSets = cols, meta, out, truncated && len(extra) == 0, extra
	return nil
}

// sqlTarget returns the pooled database of a managed connection, or opens a
// one-off one for an unsaved connection; cleanup closes only the one-off.
func sqlTarget(req dbQueryRequest) (*sql.DB, func(), error) {
	if req.handle != nil && req.handle.sql != nil {
		return req.handle.sql, func() {}, nil
	}
	db, _, err := openDatabase(req.Connection)
	if err != nil {
		return nil, func() {}, err
	}
	return db, func() { _ = db.Close() }, nil
}

// sqlServerGUID renders UNIQUEIDENTIFIER bytes (mixed-endian on the wire) as the GUID SQL Server shows.
func sqlServerGUID(raw []byte) (string, bool) {
	var id mssql.UniqueIdentifier
	if len(raw) != len(id) || id.Scan(raw) != nil {
		return "", false
	}
	return id.String(), true
}
