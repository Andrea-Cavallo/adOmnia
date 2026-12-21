package database

import (
	"encoding/json/v2"
	"net/http"
	"regexp"
	"strings"
)

// Environments a connection can be tagged with. An empty value means automatic:
// the name, host and database decide, like the sidebar does.
const (
	envProduction = "Production"
	envStaging    = "Staging"
	envTest       = "Test"
	envLocal      = "Local"
)

var (
	prodRe  = regexp.MustCompile(`(?i)(^|[^a-z])(prod(uction)?|prd)([^a-z]|$)`)
	stageRe = regexp.MustCompile(`(?i)(^|[^a-z])(stag(e|ing)|stg)([^a-z]|$)`)
	testRe  = regexp.MustCompile(`(?i)(^|[^a-z])(test|qa)([^a-z]|$)`)
)

// environment returns the connection's environment, guessing it when unset.
func (c dbConnectionRequest) environment() string {
	if env := strings.TrimSpace(c.Environment); env != "" && env != "Automatic" {
		return env
	}
	label := c.Name + " " + c.Host + " " + c.Database
	switch {
	case prodRe.MatchString(label):
		return envProduction
	case stageRe.MatchString(label):
		return envStaging
	case testRe.MatchString(label):
		return envTest
	case isSQLiteDriver(c.Driver), c.Host == "localhost", c.Host == "127.0.0.1", c.Host == "::1":
		return envLocal
	}
	return "Unspecified"
}

// safeMode is on when the connection says so, and by default on Production.
func (c dbConnectionRequest) safeMode() bool {
	if c.SafeMode != nil {
		return *c.SafeMode
	}
	return c.environment() == envProduction
}

func isSQLiteDriver(driver string) bool {
	d := strings.ToLower(strings.TrimSpace(driver))
	return d == "sqlite" || d == "sqlite3"
}

// policyError is a refusal by the connection's permissions (read-only).
type policyError string

func (e policyError) Error() string { return string(e) }

const (
	errReadOnly     = policyError("This connection is read-only: the statement would change data. Clear Read-only in the connection settings to run it.")
	errSafeModeEdit = confirmationError("Safe Mode: changing data on this connection requires confirmation")
)

// sqlReadKeywords start statements that only read. Anything else counts as a write.
var sqlReadKeywords = map[string]bool{
	"SELECT": true, "WITH": true, "EXPLAIN": true, "SHOW": true, "DESCRIBE": true, "DESC": true,
	"VALUES": true, "TABLE": true, "USE": true, "CONSISTENCY": true, "SERIAL": true,
}

// isWriteQuery reports whether a console query changes data or structure. It errs
// on the side of "write": unknown commands, Mongo runCommand outside the read list,
// aggregations with $out/$merge and Elasticsearch calls that are not searches.
var pgSessionAction = regexp.MustCompile(`(?i)\bpg_(cancel|terminate)_backend\s*\(`)

func isWriteQuery(driver, query string) bool {
	if isSQLiteDriver(driver) {
		switch strings.ToLower(strings.TrimSpace(query)) {
		case "pragma database_list", "pragma locking_mode", "pragma page_count":
			return false
		}
	}
	switch d := strings.ToLower(strings.TrimSpace(driver)); {
	case isMongoDriver(d):
		var cmd mongoQueryCommand
		if json.Unmarshal([]byte(query), &cmd) != nil {
			return true
		}
		switch strings.ToLower(strings.TrimSpace(cmd.Operation)) {
		case "find", "count", "countdocuments", "estimatedcount", "listcollections", "listdatabases":
			return false
		case "aggregate":
			for _, stage := range cmd.Pipeline {
				if s := string(stage); strings.Contains(s, `"$out"`) || strings.Contains(s, `"$merge"`) {
					return true
				}
			}
			return false
		case "runcommand":
			return !mongoReadOnlyCommand(cmd.Command)
		}
		return true
	case d == "redis":
		var q redisQuery
		if json.Unmarshal([]byte(query), &q) != nil {
			return true
		}
		if q.Operation == "scan" || q.Operation == "inspect" {
			return false
		}
		_, write := redisQueryAllowed(strings.ToUpper(strings.TrimSpace(q.Command)), q.Args)
		return write
	case isElasticsearchDriver(d):
		var cmd esCommand
		if json.Unmarshal([]byte(query), &cmd) != nil {
			return true
		}
		method := strings.ToUpper(strings.TrimSpace(cmd.Method))
		if method == "" {
			method = http.MethodGet
			if len(cmd.Body) > 0 {
				method = http.MethodPost
			}
		}
		write, _ := esClassify(method, cmd.Path)
		return write
	}
	code := batchSeparatorRe.ReplaceAllString(maskSQLNonCode(query, backslashEscapesStrings(driver)), ";")
	if pgSessionAction.MatchString(code) {
		return true
	}
	for stmt := range strings.SplitSeq(code, ";") {
		for line := range strings.SplitSeq(stmt, "\n") {
			fields := strings.Fields(strings.ToUpper(line))
			if len(fields) == 0 {
				continue
			}
			if !sqlReadKeywords[fields[0]] || (fields[0] == "WITH" && cteWriteRe.MatchString(stmt)) ||
				(fields[0] == "EXPLAIN" && explainRunsWriteRe.MatchString(stmt)) {
				return true
			}
			break // the first code line of the statement decides
		}
	}
	return false
}

// irreversibleQuery reports statements that cannot be rolled back: DROP and
// TRUNCATE, Mongo drops, Elasticsearch deletes.
func irreversibleQuery(driver, query string) bool {
	d := strings.ToLower(strings.TrimSpace(driver))
	switch {
	case isMongoDriver(d):
		q := strings.ToLower(query)
		return strings.Contains(q, `"dropcollection"`) || strings.Contains(q, `"dropdatabase"`)
	case isElasticsearchDriver(d):
		return strings.Contains(strings.ToUpper(query), `"DELETE"`)
	case d == "redis":
		q := strings.ToUpper(query)
		return strings.Contains(q, `"FLUSHDB"`) || strings.Contains(q, `"FLUSHALL"`)
	}
	return irreversibleSQLRe.MatchString(maskSQLNonCode(query, backslashEscapesStrings(driver)))
}

// T-SQL "GO" and SQL*Plus "/" lines end a batch like ";" does.
var batchSeparatorRe = regexp.MustCompile(`(?im)^[ \t]*(GO|/)[ \t]*$`)

// EXPLAIN ANALYZE executes the statement it explains.
var explainRunsWriteRe = regexp.MustCompile(`(?is)\bANALY[SZ]E\b.*\b(INSERT|UPDATE|DELETE|MERGE)\b`)

var irreversibleSQLRe = regexp.MustCompile(`(?i)\b(DROP|TRUNCATE)\b`)

// enforcePolicy applies the connection's permissions in the backend, so the
// console, scripts, AI suggestions and any other caller get the same rules:
// read-only connections never write; Safe Mode asks before every write.
func enforcePolicy(req dbQueryRequest) error {
	if !isWriteQuery(req.Connection.Driver, req.Query) {
		return nil
	}
	if req.Connection.ReadOnly {
		return errReadOnly
	}
	if req.Connection.safeMode() && !req.Confirm {
		return errSafeModeEdit
	}
	return nil
}
