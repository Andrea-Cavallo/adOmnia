package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// SQL script/dump import (Database Studio §5): the file is split with the same
// dialect rules as the console (';', Oracle "/" blocks, T-SQL GO batches) and
// run statement by statement, optionally in one transaction.

type sqlScriptRequest struct {
	dbQueryRequest
	File string `json:"file"`
	// Transaction runs every statement in one transaction: the first error rolls back all.
	Transaction bool `json:"transaction"`
	StopOnError bool `json:"stopOnError"`
}

type scriptPreview struct {
	Statements int      `json:"statements"`
	First      []string `json:"first"`
	Size       int64    `json:"size"`
	Warnings   []string `json:"warnings"`
	Script     bool     `json:"script"`
}

type statementFailure struct {
	Index     int    `json:"index"`
	Statement string `json:"statement"`
	Reason    string `json:"reason"`
}

type scriptSummary struct {
	Statements int                `json:"statements"`
	Executed   int                `json:"executed"`
	Failed     int                `json:"failed"`
	RolledBack bool               `json:"rolledBack,omitempty"`
	Stopped    bool               `json:"stopped,omitempty"`
	Errors     []statementFailure `json:"errors"`
	DurationMS int64              `json:"durationMs"`
}

// maxScriptBytes bounds the script held in memory.
// ponytail: whole file in memory; stream the splitter when dumps over 256 MB are a real need.
const maxScriptBytes = 256 << 20

func readScript(path string) (string, int64, error) {
	path, size, err := sourceFile(path)
	if err != nil {
		return "", 0, err
	}
	if size > maxScriptBytes {
		return "", size, errors.New("the script is larger than 256 MB: split it or import the data as CSV")
	}
	data, err := os.ReadFile(path) // #nosec G304 -- path chosen by the user in the open dialog
	if err != nil {
		return "", size, err
	}
	return strings.TrimPrefix(string(data), "\ufeff"), size, nil
}

// splitScript splits a script into statements for the dialect.
func splitScript(driver, script string) []string {
	switch driver {
	case "oracle":
		return splitOracleScript(script)
	case "sqlserver":
		return splitTSQLBatches(script)
	}
	masked := maskSQLNonCode(script, backslashEscapesStrings(driver))
	var out []string
	start := 0
	emit := func(end int) {
		if strings.TrimSpace(masked[start:end]) != "" {
			out = append(out, strings.TrimSpace(script[start:end]))
		}
	}
	for i := 0; i < len(masked); i++ {
		if masked[i] == ';' {
			emit(i)
			start = i + 1
		}
	}
	emit(len(masked))
	return out
}

var (
	copyStdinRe   = regexp.MustCompile(`(?i)\bCOPY\b[^;]*\bFROM\s+stdin\b`)
	psqlMetaRe    = regexp.MustCompile(`(?m)^\\[a-z]`)
	mysqlEngineRe = regexp.MustCompile("(?i)\\bENGINE\\s*=|`")
	tsqlGoRe      = regexp.MustCompile(`(?im)^[ \t]*GO[ \t]*$`)
	pragmaRe      = regexp.MustCompile(`(?im)^\s*PRAGMA\b`)
)

// scriptWarnings flags dumps written for another engine or tool.
func scriptWarnings(driver, script string) []string {
	out := []string{}
	if copyStdinRe.MatchString(script) {
		out = append(out, "The dump uses COPY … FROM stdin, which only psql can feed: dump again with pg_dump --inserts.")
	}
	if psqlMetaRe.MatchString(script) {
		out = append(out, "The script has psql meta-commands (lines starting with \\): they will fail here.")
	}
	if driver != "mysql" && mysqlEngineRe.MatchString(script) {
		out = append(out, "The script looks written for MySQL (ENGINE= or `backticks`).")
	}
	if driver != "sqlserver" && tsqlGoRe.MatchString(script) {
		out = append(out, "The script has GO batch separators, a SQL Server convention.")
	}
	if driver != "sqlite" && pragmaRe.MatchString(script) {
		out = append(out, "The script has SQLite PRAGMA statements.")
	}
	return out
}

func previewSQLScript(w http.ResponseWriter, r *http.Request, req sqlScriptRequest) {
	script, size, err := readScript(req.File)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	db, driver, cleanup, status, err := openSQL(r.Context(), &req.dbQueryRequest)
	if err != nil {
		http.Error(w, err.Error(), status)
		return
	}
	_ = db
	cleanup()
	stmts := splitScript(driver, script)
	p := scriptPreview{Statements: len(stmts), Size: size, Warnings: scriptWarnings(driver, script), Script: true, First: []string{}}
	for _, s := range stmts[:min(5, len(stmts))] {
		p.First = append(p.First, clip(s, 300))
	}
	dbWriteJSON(w, p)
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

func runSQLScriptHandler(w http.ResponseWriter, r *http.Request, req sqlScriptRequest) {
	script, _, err := readScript(req.File)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	db, driver, cleanup, status, err := openSQL(r.Context(), &req.dbQueryRequest)
	if err != nil {
		http.Error(w, err.Error(), status)
		return
	}
	defer cleanup()
	stmts := splitScript(driver, script)
	if len(stmts) == 0 {
		http.Error(w, "the script has no statements", http.StatusBadRequest)
		return
	}
	audit := req.dbQueryRequest
	audit.Query = fmt.Sprintf("-- script %s (%d statements)\n%s", filepath.Base(req.File), len(stmts), clip(stmts[0], 500))
	if status, err := writePolicy(req.dbQueryRequest); err != nil {
		recordOperation("import", audit, dbQueryResponse{}, err, 0)
		http.Error(w, err.Error(), status)
		return
	}
	stream := newJobStream(w)
	start := time.Now()
	sum, err := runScript(r.Context(), db, stmts, req, func(done int) {
		stream.progress(map[string]int{"done": done, "total": len(stmts)}, false)
	})
	sum.DurationMS = time.Since(start).Milliseconds()
	recordOperation("import", audit, dbQueryResponse{RowsAffected: int64(sum.Executed)}, err, time.Since(start))
	if err != nil {
		stream.fail(err)
		return
	}
	stream.done(sum)
}

// sqlExecer is a pool or a transaction.
type sqlExecer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func runScript(ctx context.Context, db *sql.DB, stmts []string, req sqlScriptRequest, progress func(int)) (scriptSummary, error) {
	sum := scriptSummary{Statements: len(stmts), Errors: []statementFailure{}}
	var exec sqlExecer = db
	var tx *sql.Tx
	if req.Transaction {
		var err error
		if tx, err = db.BeginTx(ctx, nil); err != nil {
			return sum, err
		}
		defer func() { _ = tx.Rollback() }()
		exec = tx
	}
	for i, stmt := range stmts {
		if err := ctx.Err(); err != nil {
			return sum, err
		}
		if _, err := exec.ExecContext(ctx, stmt); err != nil { // NOSONAR -- the user's own script, run on their explicit request
			if ctx.Err() != nil {
				return sum, ctx.Err()
			}
			sum.Failed++
			if len(sum.Errors) < maxReportedFailures {
				sum.Errors = append(sum.Errors, statementFailure{Index: i + 1, Statement: clip(stmt, 200), Reason: err.Error()})
			}
			if req.Transaction {
				sum.RolledBack, sum.Executed = true, 0
				return sum, nil
			}
			if req.StopOnError {
				sum.Stopped = true
				return sum, nil
			}
		} else {
			sum.Executed++
		}
		progress(i + 1)
	}
	if tx != nil {
		if err := tx.Commit(); err != nil {
			return sum, err
		}
	}
	return sum, nil
}
