package database

import (
	"bufio"
	"context"
	"encoding/json/v2"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
	"github.com/Andrea-Cavallo/adOmnia/internal/storage"
)

// auditEntry is one line of the local operation log. It never holds secrets:
// SQL keeps its code with string literals and comments blanked, JSON engines
// keep only the operation (Mongo), command (Redis) or method and path (Elasticsearch).
type auditEntry struct {
	Time         time.Time `json:"time"`
	Source       string    `json:"source"` // console | agent | backup
	ConnectionID string    `json:"connectionId,omitempty"`
	Connection   string    `json:"connection,omitempty"`
	Driver       string    `json:"driver"`
	Environment  string    `json:"environment"`
	Statement    string    `json:"statement"`
	Write        bool      `json:"write"`
	Irreversible bool      `json:"irreversible,omitempty"`
	Confirmed    bool      `json:"confirmed,omitempty"`
	Outcome      string    `json:"outcome"` // ok | refused | needs-confirmation | cancelled | error
	Error        string    `json:"error,omitempty"`
	RowsAffected int64     `json:"rowsAffected,omitempty"`
	Rows         int       `json:"rows,omitempty"`
	DurationMS   int64     `json:"durationMs"`
}

const auditMaxBytes = 4 << 20 // the log rolls to .1 past 4 MiB

var auditMu sync.Mutex

func auditPath() string { return filepath.Join(storage.DataDir(), "database-audit.jsonl") }

// auditStatement is the secret-free text kept for a query.
func auditStatement(driver, query string) string {
	d := strings.ToLower(strings.TrimSpace(driver))
	var text string
	switch {
	case isMongoDriver(d):
		var cmd mongoQueryCommand
		_ = json.Unmarshal([]byte(query), &cmd)
		text = strings.TrimSpace(cmd.Operation + " " + cmd.Database + " " + cmd.Collection)
	case d == "redis":
		var q redisQuery
		_ = json.Unmarshal([]byte(query), &q)
		text = strings.TrimSpace(q.Operation + " " + strings.ToUpper(q.Command))
	case isElasticsearchDriver(d):
		var cmd esCommand
		_ = json.Unmarshal([]byte(query), &cmd)
		text = strings.ToUpper(cmd.Method) + " " + cmd.Path
	default:
		text = strings.Join(strings.Fields(maskSQLNonCode(query, backslashEscapesStrings(driver))), " ")
	}
	if len(text) > 500 {
		text = text[:500] + "…"
	}
	return text
}

func auditOutcome(err error) (string, string) {
	var confirm confirmationError
	var policy policyError
	switch {
	case err == nil:
		return "ok", ""
	case errors.As(err, &policy):
		return "refused", policy.Error()
	case errors.As(err, &confirm):
		return "needs-confirmation", ""
	case errors.Is(err, context.Canceled):
		return "cancelled", ""
	}
	return "error", safeDatabaseError(err)
}

// recordOperation appends one entry; a failing log never blocks the query.
func recordOperation(source string, req dbQueryRequest, resp dbQueryResponse, err error, took time.Duration) {
	c := req.Connection
	outcome, message := auditOutcome(err)
	entry := auditEntry{
		Time: time.Now().UTC(), Source: source, ConnectionID: c.ID, Connection: c.Name, Driver: c.Driver,
		Environment: c.environment(), Statement: auditStatement(c.Driver, req.Query),
		Write: isWriteQuery(c.Driver, req.Query), Irreversible: irreversibleQuery(c.Driver, req.Query),
		Confirmed: req.Confirm, Outcome: outcome, Error: message,
		RowsAffected: resp.RowsAffected, Rows: len(resp.Rows), DurationMS: took.Milliseconds(),
	}
	line, mErr := jsonutil.Marshal(entry)
	if mErr != nil {
		return
	}
	auditMu.Lock()
	defer auditMu.Unlock()
	path := auditPath()
	if info, statErr := os.Stat(path); statErr == nil && info.Size() > auditMaxBytes {
		_ = os.Rename(path, path+".1")
	}
	f, openErr := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if openErr != nil {
		return
	}
	defer f.Close()
	_, _ = f.Write(append(line, '\n'))
}

// databaseAuditHandler returns the newest entries first (GET ?connectionId= filters).
func databaseAuditHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "GET required", http.StatusMethodNotAllowed)
		return
	}
	id := r.URL.Query().Get("connectionId")
	entries := []auditEntry{}
	auditMu.Lock()
	f, err := os.Open(auditPath())
	if err == nil {
		scanner := bufio.NewScanner(f)
		scanner.Buffer(make([]byte, 64<<10), 1<<20)
		for scanner.Scan() {
			var e auditEntry
			if json.Unmarshal(scanner.Bytes(), &e) == nil && (id == "" || e.ConnectionID == id) {
				entries = append(entries, e)
			}
		}
		f.Close()
	}
	auditMu.Unlock()
	if len(entries) > 500 {
		entries = entries[len(entries)-500:]
	}
	for i, j := 0, len(entries)-1; i < j; i, j = i+1, j-1 {
		entries[i], entries[j] = entries[j], entries[i]
	}
	dbWriteJSON(w, entries)
}
