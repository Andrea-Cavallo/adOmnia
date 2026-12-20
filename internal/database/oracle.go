package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	go_ora "github.com/sijms/go-ora/v2"
	"github.com/sijms/go-ora/v2/network"
)

// go-ora is pure Go (no Instant Client), so the portable build needs nothing
// installed. It speaks the TNS protocol of Oracle 10g and later.

// oracleDSN builds an oracle:// URL. Database is the service name; "sid=ORCL"
// in Options connects to a SID instead. Other options go to go-ora unchanged
// ("TIMEOUT=10", "WALLET=/path", "SSL VERIFY=false"…).
func oracleDSN(c dbConnectionRequest) string {
	if dsn := strings.TrimSpace(c.DSN); dsn != "" {
		return dsn
	}
	host := strings.TrimSpace(c.Host)
	if host == "" {
		host = "127.0.0.1"
	}
	port := c.Port
	if port == 0 {
		port = 1521
	}
	options := map[string]string{}
	if extra := strings.TrimPrefix(strings.TrimSpace(c.Options), "?"); extra != "" {
		if parsed, err := url.ParseQuery(extra); err == nil {
			for key := range parsed {
				options[strings.ToUpper(key)] = parsed.Get(key)
			}
		}
	}
	service := strings.TrimSpace(c.Database)
	if options["SID"] != "" {
		service = ""
	}
	switch c.SSLMode {
	case "require": // TCPS without certificate checks (self-signed dev servers)
		options["SSL"], options["SSL VERIFY"] = "true", "false"
	case "verify-ca", "verify-full":
		options["SSL"] = "true"
	}
	options["PROGRAM"] = "adOmnia"
	return go_ora.BuildUrl(host, port, service, c.User, c.Password, options)
}

// A PL/SQL unit contains ';' inside its body, so it ends at a "/" line (the
// SQL*Plus rule) or at the end of the script, never at a ';'.
var (
	oracleSlashRe = regexp.MustCompile(`(?m)^[ \t]*/[ \t]*$`)
	oraclePLSQLRe = regexp.MustCompile(`(?is)^(BEGIN|DECLARE|CREATE\s+(OR\s+REPLACE\s+)?((NON)?EDITIONABLE\s+)?(PROCEDURE|FUNCTION|PACKAGE|TRIGGER|TYPE\s+BODY|TYPE)\b)`)
	oracleBindRe  = regexp.MustCompile(`(^|[^:\w"])\:([A-Za-z][\w$#]*)`)
)

func isPLSQL(stmt string) bool { return oraclePLSQLRe.MatchString(strings.TrimSpace(stmt)) }

// splitOracleScript splits a script like SQL*Plus: SQL statements end at ';',
// PL/SQL blocks at a "/" line. Strings and comments never split.
func splitOracleScript(script string) []string {
	var out []string
	for _, chunk := range oracleSlashRe.Split(script, -1) {
		masked := maskSQLNonCode(chunk, false)
		start := 0
		for start < len(chunk) {
			rest := strings.TrimSpace(chunk[start:])
			if rest == "" {
				break
			}
			if isPLSQL(rest) { // the block runs to the end of the chunk
				out = append(out, rest)
				break
			}
			end := strings.IndexByte(masked[start:], ';')
			if end < 0 {
				out = append(out, rest)
				break
			}
			if stmt := strings.TrimSpace(chunk[start : start+end]); stmt != "" {
				out = append(out, stmt)
			}
			start += end + 1
		}
	}
	return out
}

// oracleBinds turns :name placeholders into named arguments, taking the values
// from the console variables. Trigger bodies use :NEW/:OLD, which are not binds.
func oracleBinds(stmt string, vars map[string]string) ([]any, error) {
	if strings.Contains(strings.ToUpper(stmt), "TRIGGER") && isPLSQL(stmt) {
		return nil, nil
	}
	var args []any
	seen := map[string]bool{}
	for _, m := range oracleBindRe.FindAllStringSubmatch(maskSQLNonCode(stmt, false), -1) {
		name := m[2]
		if seen[strings.ToUpper(name)] {
			continue
		}
		seen[strings.ToUpper(name)] = true
		value, ok := vars[name]
		if !ok {
			return nil, serverError(fmt.Sprintf("bind variable :%s has no value: add a variable named %s to the console", name, name))
		}
		if len(value) > oracleMaxVarchar {
			args = append(args, sql.Named(name, go_ora.Clob{String: value, Valid: true}))
			continue
		}
		args = append(args, sql.Named(name, value))
	}
	return args, nil
}

// oracleMaxVarchar is the longest VARCHAR2 bind (MAX_STRING_SIZE=EXTENDED); longer text binds as a CLOB.
const oracleMaxVarchar = 32767

func oracleReturnsRows(stmt string) bool {
	t := statementType(stmt)
	return t == "SELECT" || t == "WITH"
}

// runOracleQuery runs the script in one transaction on one session: it commits
// at the end and rolls back everything on the first error. COMMIT and ROLLBACK
// typed in the script end the transaction there and start a new one. DDL
// commits implicitly, as always in Oracle.
func runOracleQuery(parent context.Context, req dbQueryRequest) (dbQueryResponse, error) {
	if req.Analyze {
		return dbQueryResponse{}, errors.New("Oracle: use Explain for the plan; run statistics with DBMS_XPLAN.DISPLAY_CURSOR")
	}
	statements := splitOracleScript(req.Query)
	if len(statements) == 0 {
		return dbQueryResponse{}, errors.New("query is empty")
	}
	destructive, strict := false, false
	for _, stmt := range statements {
		d, s := destructiveQuery("oracle", stmt)
		if isPLSQL(stmt) && !strings.HasPrefix(strings.ToUpper(stmt), "CREATE") {
			d, s = true, true // an anonymous block can change anything
		}
		destructive, strict = destructive || d, strict || s
	}
	if strict && !req.Confirm {
		return dbQueryResponse{}, errConfirmSQL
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
	if req.Explain {
		resp, err := explainOracle(ctx, conn, statements[len(statements)-1], req.Variables)
		resp.DurationMS = time.Since(start).Milliseconds()
		return resp, oracleError(err)
	}
	resp, err := runOracleScript(ctx, conn, statements, req)
	if err != nil {
		return dbQueryResponse{}, oracleError(err)
	}
	resp.Destructive = destructive
	resp.DurationMS = time.Since(start).Milliseconds()
	return resp, nil
}

func runOracleScript(ctx context.Context, conn *sql.Conn, statements []string, req dbQueryRequest) (dbQueryResponse, error) {
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return dbQueryResponse{}, err
	}
	defer func() { _ = tx.Rollback() }() // no-op after Commit
	var resp dbQueryResponse
	for i, stmt := range statements {
		resp = dbQueryResponse{Driver: "oracle", StatementType: statementType(stmt)}
		switch strings.ToUpper(strings.Join(strings.Fields(stmt), " ")) {
		case "COMMIT", "COMMIT WORK", "ROLLBACK", "ROLLBACK WORK":
			end := tx.Commit
			if resp.StatementType == "ROLLBACK" {
				end = tx.Rollback
			}
			if err := end(); err != nil {
				return dbQueryResponse{}, err
			}
			if tx, err = conn.BeginTx(ctx, nil); err != nil {
				return dbQueryResponse{}, err
			}
			continue
		}
		args, err := oracleBinds(stmt, req.Variables)
		if err != nil {
			return dbQueryResponse{}, err
		}
		if err := runSessionStatement(ctx, tx, stmt, oracleReturnsRows(stmt), req.Limit, &resp, args...); err != nil {
			return dbQueryResponse{}, statementError(i, len(statements), oracleError(err))
		}
	}
	if err := tx.Commit(); err != nil {
		return dbQueryResponse{}, err
	}
	if len(statements) > 1 {
		resp.StatementType = "BATCH"
	}
	return resp, nil
}

// explainOracle fills PLAN_TABLE for this session and reads it back with DBMS_XPLAN.
func explainOracle(ctx context.Context, conn *sql.Conn, stmt string, vars map[string]string) (dbQueryResponse, error) {
	args, err := oracleBinds(stmt, vars)
	if err != nil {
		return dbQueryResponse{}, err
	}
	id := fmt.Sprintf("adomnia_%d", time.Now().UnixNano())
	if _, err := conn.ExecContext(ctx, "EXPLAIN PLAN SET STATEMENT_ID = '"+id+"' FOR "+stmt, args...); err != nil { // NOSONAR -- the console explains the statement the user typed; id is numeric
		return dbQueryResponse{}, err
	}
	resp := dbQueryResponse{Driver: "oracle", StatementType: "EXPLAIN", Explain: "plan"}
	err = runSessionStatement(ctx, conn, "SELECT plan_table_output AS plan FROM TABLE(DBMS_XPLAN.DISPLAY('PLAN_TABLE', '"+id+"', 'TYPICAL'))", true, 0, &resp)
	_, _ = conn.ExecContext(ctx, "DELETE FROM plan_table WHERE statement_id = '"+id+"'") // best effort: PLAN_TABLE is a session temporary table
	return resp, err
}

// oracleError keeps the ORA- message: it names the failing object or rule and
// never contains the connection string.
func oracleError(err error) error {
	if ora, ok := errors.AsType[*network.OracleError](err); ok {
		return serverError(strings.TrimSpace(ora.Error()))
	}
	return err
}
