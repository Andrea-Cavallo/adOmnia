package database

import (
	"context"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/url"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"time"

	gocql "github.com/apache/cassandra-gocql-driver/v2"
)

// openCassandra connects to a cluster. Host takes a comma-separated list of
// contact points (the driver discovers the other nodes), Database is the
// default keyspace. Options: "datacenter=dc1" keeps requests in the local
// datacenter, "consistency=LOCAL_QUORUM" sets the default consistency level.
func openCassandra(c dbConnectionRequest) (*gocql.Session, error) {
	var hosts []string
	for h := range strings.SplitSeq(c.Host, ",") {
		if h = strings.TrimSpace(h); h != "" {
			hosts = append(hosts, h)
		}
	}
	if len(hosts) == 0 {
		hosts = []string{"127.0.0.1"}
	}
	cluster := gocql.NewCluster(hosts...)
	if c.Port != 0 {
		cluster.Port = c.Port
	}
	cluster.Keyspace = strings.TrimSpace(c.Database)
	cluster.ConnectTimeout = c.connectTimeout()
	cluster.Timeout = defaultQueryTimeout // per-request deadlines come from the context
	cluster.NumConns = max(1, c.poolSize()/2)
	cluster.RetryPolicy = &gocql.SimpleRetryPolicy{NumRetries: 2} // only idempotent statements are retried
	cluster.ReconnectionPolicy = &gocql.ExponentialReconnectionPolicy{MaxRetries: 8, InitialInterval: time.Second, MaxInterval: 30 * time.Second}
	opts, err := url.ParseQuery(strings.TrimPrefix(strings.TrimSpace(c.Options), "?"))
	if err != nil {
		return nil, errors.New("Cassandra options must look like datacenter=dc1&consistency=LOCAL_QUORUM")
	}
	if dc := opts.Get("datacenter"); dc != "" {
		cluster.PoolConfig.HostSelectionPolicy = gocql.TokenAwareHostPolicy(gocql.DCAwareRoundRobinPolicy(dc))
	} else {
		cluster.PoolConfig.HostSelectionPolicy = gocql.TokenAwareHostPolicy(gocql.RoundRobinHostPolicy())
	}
	if level := opts.Get("consistency"); level != "" {
		if cluster.Consistency, err = gocql.ParseConsistencyWrapper(strings.ToUpper(level)); err != nil {
			return nil, err
		}
	}
	if c.User != "" {
		cluster.Authenticator = gocql.PasswordAuthenticator{Username: c.User, Password: c.Password}
	}
	switch c.SSLMode {
	case "require": // encrypted, certificate not checked (self-signed dev clusters)
		cluster.SslOpts = &gocql.SslOptions{Config: &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: true}} // NOSONAR -- explicit "require" SSL mode; verify-ca/verify-full check the certificate
	case "verify-ca", "verify-full":
		cluster.SslOpts = &gocql.SslOptions{Config: &tls.Config{MinVersion: tls.VersionTLS12}, EnableHostVerification: true}
	}
	return cluster.CreateSession()
}

func isCassandraDriver(driver string) bool {
	d := strings.ToLower(strings.TrimSpace(driver))
	return d == "cassandra" || d == "cql"
}

// cqlSession is the pooled session of a managed connection, nil for a one-off request.
func (h *connectionHandle) cqlSession() *gocql.Session {
	if h == nil {
		return nil
	}
	return h.cql
}

func pingCassandra(ctx context.Context, s *gocql.Session) error {
	return s.Query("SELECT release_version FROM system.local").ExecContext(ctx)
}

// cqlsh directives the console understands; they are not sent to the server.
var (
	cqlConsistencyRe = regexp.MustCompile(`(?i)^(SERIAL\s+)?CONSISTENCY\s+(\w+)$`)
	cqlBindRe        = regexp.MustCompile(`(^|[^:\w])\:([A-Za-z]\w*)`)
	cqlLineCommentRe = regexp.MustCompile(`(?m)//[^\n]*`)
)

// runCassandraQuery runs a CQL script statement by statement and returns the
// last result. Rows are read page by page up to the row limit, so a SELECT on
// a huge table never loads it whole. CQL has no multi-statement transactions:
// use BEGIN BATCH … APPLY BATCH or lightweight transactions (IF …).
func runCassandraQuery(parent context.Context, req dbQueryRequest) (dbQueryResponse, error) {
	if req.Explain || req.Analyze {
		return dbQueryResponse{}, errors.New("Cassandra has no EXPLAIN: queries must name the partition key; TRACING is available in cqlsh")
	}
	statements := splitCQL(req.Query)
	if len(statements) == 0 {
		return dbQueryResponse{}, errors.New("query is empty")
	}
	destructive, strict := destructiveQuery("cassandra", req.Query)
	if strict && !req.Confirm {
		return dbQueryResponse{}, errConfirmSQL
	}
	session := req.handle.cqlSession()
	if session == nil {
		var err error
		if session, err = openCassandra(req.Connection); err != nil {
			return dbQueryResponse{}, err
		}
		defer session.Close()
	}
	ctx, cancel := context.WithTimeout(parent, queryTimeout(req.TimeoutMS))
	defer cancel()
	start := time.Now()
	consistency, serial := gocql.Consistency(0), gocql.Consistency(0)
	var resp dbQueryResponse
	for i, stmt := range statements {
		if m := cqlConsistencyRe.FindStringSubmatch(stmt); m != nil {
			level, err := gocql.ParseConsistencyWrapper(strings.ToUpper(m[2]))
			if err != nil {
				return dbQueryResponse{}, serverError(err.Error())
			}
			if m[1] != "" {
				serial = level
			} else {
				consistency = level
			}
			resp = dbQueryResponse{Driver: "cassandra", StatementType: "CONSISTENCY"}
			continue
		}
		q, err := cqlQuery(session, stmt, req.Variables)
		if err != nil {
			return dbQueryResponse{}, err
		}
		if consistency != 0 {
			q = q.Consistency(consistency)
		}
		if serial != 0 {
			q = q.SerialConsistency(serial)
		}
		resp = dbQueryResponse{Driver: "cassandra", StatementType: statementType(stmt)}
		if err := readCQL(ctx, q, req.Limit, &resp); err != nil {
			return dbQueryResponse{}, statementError(i, len(statements), cqlError(err))
		}
	}
	if len(statements) > 1 {
		resp.StatementType = "BATCH"
	}
	resp.Destructive = destructive
	resp.DurationMS = time.Since(start).Milliseconds()
	return resp, nil
}

// splitCQL splits on ';' outside strings, $$ bodies and comments. A BATCH is
// one statement: its inner statements end with ';' too.
func splitCQL(script string) []string {
	masked := maskSQLNonCode(cqlLineCommentRe.ReplaceAllStringFunc(script, func(s string) string { return strings.Repeat(" ", len(s)) }), false)
	var out []string
	start, inBatch := 0, false
	for i := 0; i < len(masked); i++ {
		if masked[i] != ';' {
			continue
		}
		piece := strings.ToUpper(strings.Join(strings.Fields(masked[start:i]), " "))
		if strings.HasPrefix(piece, "BEGIN ") && strings.Contains(piece, "BATCH") {
			inBatch = true
		}
		if inBatch && !strings.HasSuffix(piece, "APPLY BATCH") {
			continue
		}
		inBatch = false
		if stmt := strings.TrimSpace(script[start:i]); strings.TrimSpace(masked[start:i]) != "" {
			out = append(out, stmt)
		}
		start = i + 1
	}
	if strings.TrimSpace(masked[start:]) != "" {
		out = append(out, strings.TrimSpace(script[start:]))
	}
	return out
}

// cqlQuery binds :name markers to console variables. Values are sent as text:
// the server rejects a value whose type does not match the column, so write
// non-text literals inline or cast them.
func cqlQuery(s *gocql.Session, stmt string, vars map[string]string) (*gocql.Query, error) {
	masked := maskSQLNonCode(stmt, false)
	if strings.Contains(masked, "?") {
		return nil, serverError("positional ? markers need values: use :name markers bound to console variables")
	}
	var args []any
	seen := map[string]bool{}
	for _, m := range cqlBindRe.FindAllStringSubmatch(masked, -1) {
		name := m[2]
		if seen[name] {
			continue
		}
		seen[name] = true
		value, ok := vars[name]
		if !ok {
			return nil, serverError(fmt.Sprintf("bind marker :%s has no value: add a variable named %s to the console", name, name))
		}
		args = append(args, gocql.NamedValue(name, value))
	}
	q := s.Query(stmt, args...)
	if t := statementType(stmt); t == "SELECT" || t == "INSERT" || t == "DELETE" {
		q = q.Idempotent(!strings.Contains(strings.ToUpper(masked), " IF ")) // LWTs and counters are never retried
	}
	return q, nil
}

func readCQL(ctx context.Context, q *gocql.Query, limit int, resp *dbQueryResponse) error {
	if limit <= 0 {
		limit = 200
	}
	iter := q.PageSize(min(limit, 1000)).IterContext(ctx)
	cols := iter.Columns()
	resp.Columns = make([]string, len(cols))
	resp.ColumnTypes = make([]columnMeta, len(cols))
	for i, col := range cols {
		resp.Columns[i] = col.Name
		resp.ColumnTypes[i] = columnMeta{Name: col.Name, Type: fmt.Sprint(col.TypeInfo)}
	}
	resp.Rows = []map[string]any{}
	for {
		row := map[string]any{}
		if !iter.MapScan(row) {
			break
		}
		if len(resp.Rows) == limit {
			resp.Limited = true
			break
		}
		for key, value := range row {
			row[key] = cqlValue(value)
		}
		resp.Rows = append(resp.Rows, row)
	}
	if warnings := iter.Warnings(); len(warnings) > 0 {
		resp.Warning = strings.Join(warnings, " ")
	}
	if resp.Limited {
		_ = iter.Close() // ponytail: the next page was fetched only to know that more rows exist
		return nil
	}
	return iter.Close()
}

// cqlValue makes a CQL value JSON-safe without losing information: UUIDs,
// varints, decimals and inet addresses become their text form, blobs hex,
// collections, tuples and user-defined types nested JSON.
func cqlValue(value any) any {
	switch v := value.(type) {
	case nil:
		return nil
	case []byte:
		return `\x` + hex.EncodeToString(v)
	case time.Time:
		if v.IsZero() {
			return nil
		}
		return v.Format(time.RFC3339Nano)
	case gocql.UUID:
		return v.String()
	case net.IP:
		return v.String()
	case gocql.Duration:
		return fmt.Sprintf("%dmo%dd%dns", v.Months, v.Days, v.Nanoseconds)
	case fmt.Stringer: // *big.Int (varint), *inf.Dec (decimal)
		return v.String()
	case int64:
		if v > maxSafeJSONInt || v < -maxSafeJSONInt {
			return strconv.FormatInt(v, 10)
		}
		return v
	}
	return cqlCollection(reflect.ValueOf(value))
}

func cqlCollection(rv reflect.Value) any {
	switch rv.Kind() {
	case reflect.Pointer:
		if rv.IsNil() {
			return nil
		}
		return cqlValue(rv.Elem().Interface())
	case reflect.Slice, reflect.Array:
		out := make([]any, rv.Len())
		for i := range out {
			out[i] = cqlValue(rv.Index(i).Interface())
		}
		return out
	case reflect.Map:
		out := make(map[string]any, rv.Len())
		iter := rv.MapRange()
		for iter.Next() {
			out[fmt.Sprint(cqlValue(iter.Key().Interface()))] = cqlValue(iter.Value().Interface())
		}
		return out
	case reflect.Float32, reflect.Float64:
		return jsonValue(rv.Interface(), &columnMeta{})
	}
	return rv.Interface()
}

// cqlError keeps the server's message (invalid query, unavailable replicas,
// timeouts with the consistency reached): it explains the data-model rule.
func cqlError(err error) error {
	if req, ok := errors.AsType[gocql.RequestError](err); ok {
		return serverError(req.Message())
	}
	if errors.Is(err, gocql.ErrNoConnections) || errors.Is(err, gocql.ErrUnavailable) {
		return serverError("No Cassandra node can serve this request right now: check that the replicas are up, or lower the consistency (CONSISTENCY ONE).")
	}
	return err
}
