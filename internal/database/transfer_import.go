package database

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/csv"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/text/encoding/unicode"
	"golang.org/x/text/transform"
)

// CSV/JSON import (Database Studio §5): rows stream from the file, are mapped to
// the target columns, converted to the column types and written in batches. A
// batch runs in one transaction; when it fails, its rows are retried one by one
// so a bad row is reported (line + reason) without losing the good ones.

type importSource struct {
	textOptions
	File   string `json:"file"`
	Format string `json:"format"` // csv | json; empty = from the extension
}

type importRequest struct {
	dbQueryRequest
	importSource
	Schema string `json:"schema"`
	Table  string `json:"table"`
	// Mapping is target column -> source field; columns left out are not written.
	Mapping map[string]string `json:"mapping"`
	// OnConflict: error (insert, a duplicate fails the row), skip or update (by primary key).
	OnConflict  string `json:"onConflict"`
	BatchSize   int    `json:"batchSize"`
	StopOnError bool   `json:"stopOnError"`
	// Transaction runs a SQL script in one transaction (scripts only).
	Transaction bool `json:"transaction"`
}

type importPreview struct {
	Fields  []string         `json:"fields"`
	Sample  []map[string]any `json:"sample"`
	Records int64            `json:"records"`
	// Estimated is true when counting stopped early on a very large file.
	Estimated bool              `json:"estimated"`
	Size      int64             `json:"size"`
	Table     *tableInfo        `json:"table,omitempty"`
	Mapping   map[string]string `json:"mapping"`
	Warnings  []string          `json:"warnings"`
}

type rowFailure struct {
	Line   int64  `json:"line"`
	Reason string `json:"reason"`
}

type importSummary struct {
	Processed  int64        `json:"processed"`
	Inserted   int64        `json:"inserted"`
	Updated    int64        `json:"updated"`
	Skipped    int64        `json:"skipped"`
	Failed     int64        `json:"failed"`
	Errors     []rowFailure `json:"errors"`
	DurationMS int64        `json:"durationMs"`
	Stopped    bool         `json:"stopped,omitempty"`
}

const maxReportedFailures = 200

// maxImportFileBytes caps an import source file: records are read into memory one
// at a time, so the file itself must be bounded against crafted huge imports.
const maxImportFileBytes = 512 << 20

func (s *importSummary) fail(line int64, err error) {
	s.Failed++
	if len(s.Errors) < maxReportedFailures {
		s.Errors = append(s.Errors, rowFailure{Line: line, Reason: err.Error()})
	}
}

// recordReader streams the records of a CSV or JSON file.
type recordReader struct {
	fields []string
	line   int64
	next   func() (map[string]any, error) // io.EOF at the end
	close  func()
}

func (s importSource) format() string {
	if s.Format != "" {
		return s.Format
	}
	switch strings.ToLower(filepath.Ext(s.File)) {
	case ".json", ".ndjson", ".jsonl":
		return "json"
	case ".sql":
		return "sql"
	}
	return "csv"
}

func openRecords(src importSource) (*recordReader, int64, error) {
	path, size, err := sourceFile(src.File)
	if err != nil {
		return nil, 0, err
	}
	if size > maxImportFileBytes {
		return nil, 0, fmt.Errorf("import file exceeds the %d byte limit", maxImportFileBytes)
	}
	f, err := os.Open(path) // #nosec G304 -- path chosen by the user in the open dialog
	if err != nil {
		return nil, 0, err
	}
	var r *recordReader
	switch src.format() {
	case "csv":
		r, err = csvRecords(f, src.textOptions)
	case "json":
		r, err = jsonRecords(f)
	default:
		err = errors.New("import CSV or JSON files here; SQL scripts run as a script")
	}
	if err != nil {
		_ = f.Close()
		return nil, 0, err
	}
	r.close = func() { _ = f.Close() }
	return r, size, nil
}

func csvRecords(f io.Reader, opt textOptions) (*recordReader, error) {
	delim, err := opt.delimiter()
	if err != nil {
		return nil, err
	}
	enc, err := textEncoding(opt.Encoding)
	if err != nil {
		return nil, err
	}
	var decoder transform.Transformer = transform.Nop
	if enc != nil {
		decoder = enc.NewDecoder()
	}
	in := transform.NewReader(f, unicode.BOMOverride(decoder))
	cr := csv.NewReader(bufio.NewReaderSize(in, 256<<10))
	cr.Comma, cr.FieldsPerRecord, cr.LazyQuotes = delim, -1, true
	first, err := cr.Read()
	if err != nil {
		if errors.Is(err, io.EOF) {
			return nil, errors.New("the file is empty")
		}
		return nil, err
	}
	r := &recordReader{}
	var pending []string
	if opt.NoHeader {
		for i := range first {
			r.fields = append(r.fields, "column"+strconv.Itoa(i+1))
		}
		pending = first
	} else {
		seen := map[string]bool{}
		for i, name := range first {
			name = strings.TrimSpace(name)
			if name == "" || seen[name] {
				name = "column" + strconv.Itoa(i+1)
			}
			seen[name] = true
			r.fields = append(r.fields, name)
		}
	}
	r.next = func() (map[string]any, error) {
		rec := pending
		pending = nil
		if rec == nil {
			var err error
			if rec, err = cr.Read(); err != nil {
				return nil, err
			}
		}
		line, _ := cr.FieldPos(0)
		r.line = int64(line)
		row := make(map[string]any, len(rec))
		for i, v := range rec {
			if i < len(r.fields) {
				row[r.fields[i]] = v
			}
		}
		return row, nil
	}
	return r, nil
}

// jsonRecords reads a JSON array of objects or newline-delimited objects.
// Numbers keep their exact text so big integers and decimals are not rounded.
func jsonRecords(f io.Reader) (*recordReader, error) {
	br := bufio.NewReaderSize(transform.NewReader(f, unicode.BOMOverride(transform.Nop)), 256<<10)
	dec := jsontext.NewDecoder(br)
	array := false
	if dec.PeekKind() == '[' {
		if _, err := dec.ReadToken(); err != nil {
			return nil, err
		}
		array = true
	}
	r := &recordReader{}
	r.next = func() (map[string]any, error) {
		if array && dec.PeekKind() == ']' {
			return nil, io.EOF
		}
		r.line++
		var obj map[string]jsontext.Value
		if err := json.UnmarshalDecode(dec, &obj); err != nil {
			if errors.Is(err, io.EOF) {
				return nil, io.EOF
			}
			return nil, fmt.Errorf("record %d: every record must be a JSON object: %w", r.line, err)
		}
		row := make(map[string]any, len(obj))
		for k, v := range obj {
			row[k] = jsonField(v)
		}
		return row, nil
	}
	return r, nil
}

func jsonField(v jsontext.Value) any {
	switch v.Kind() {
	case 'n':
		return nil
	case 't':
		return true
	case 'f':
		return false
	case '"':
		var s string
		if json.Unmarshal(v, &s) == nil {
			return s
		}
	case '0':
		return string(v)
	}
	return string(v) // objects and arrays go in as JSON text
}

// typeClass groups column types by the conversion an imported value needs.
func typeClass(col tableColumn) string {
	t := strings.ToLower(col.Type)
	switch {
	case isBinaryType(strings.ToUpper(t)) || strings.Contains(t, "blob") || strings.Contains(t, "bytea"):
		return "binary"
	case strings.Contains(t, "interval"), strings.Contains(t, "char"), strings.Contains(t, "text"), strings.Contains(t, "json"), strings.Contains(t, "uuid"):
		return "text"
	case strings.Contains(t, "bool"), t == "bit":
		return "bool"
	case strings.Contains(t, "int"):
		return "int"
	case strings.Contains(t, "numeric"), strings.Contains(t, "decimal"), strings.Contains(t, "number"), strings.Contains(t, "float"),
		strings.Contains(t, "double"), strings.Contains(t, "real"), strings.Contains(t, "money"):
		return "number"
	case strings.Contains(t, "date"), strings.Contains(t, "time"):
		return "time"
	}
	return "text"
}

// convertField turns a source value into a value for the column, or explains why not.
func convertField(driver string, col tableColumn, v any, datePreset string) (any, error) {
	s, isString := v.(string)
	if !isString {
		if b, ok := v.(bool); ok && (driver == "oracle" || typeClass(col) != "bool") {
			if b {
				return int64(1), nil
			}
			return int64(0), nil
		}
		return v, nil
	}
	class := typeClass(col)
	if class != "text" && strings.TrimSpace(s) == "" {
		return nil, nil
	}
	switch class {
	case "int":
		n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
		if err != nil {
			return nil, fmt.Errorf("%s: %q is not an integer", col.Name, s)
		}
		return n, nil
	case "number":
		t := strings.TrimSpace(s)
		if _, err := strconv.ParseFloat(t, 64); err != nil {
			return nil, fmt.Errorf("%s: %q is not a number", col.Name, s)
		}
		return t, nil // text keeps decimals exact
	case "bool":
		switch strings.ToLower(strings.TrimSpace(s)) {
		case "true", "t", "1", "yes", "y":
			if driver == "oracle" {
				return int64(1), nil
			}
			return true, nil
		case "false", "f", "0", "no", "n":
			if driver == "oracle" {
				return int64(0), nil
			}
			return false, nil
		}
		return nil, fmt.Errorf("%s: %q is not a boolean", col.Name, s)
	case "time":
		ts, ok := parseTime(s, datePreset)
		if !ok {
			return nil, fmt.Errorf("%s: %q is not a date in the chosen format", col.Name, s)
		}
		if driver == "sqlite" {
			return ts.Format("2006-01-02 15:04:05"), nil
		}
		return ts.Format(time.RFC3339Nano), nil
	}
	return s, nil
}

// mappedValues builds the column values of one record.
func mappedValues(driver string, info tableInfo, mapping map[string]string, rec map[string]any, preset string) (map[string]any, error) {
	out := make(map[string]any, len(mapping))
	for _, target := range sortedStringKeys(mapping) {
		col, _ := info.column(target)
		v, err := convertField(driver, col, rec[mapping[target]], preset)
		if err != nil {
			return nil, err
		}
		if v == nil && !col.Nullable {
			return nil, fmt.Errorf("%s cannot be empty", col.Name)
		}
		out[target] = v
	}
	return out, nil
}

func sortedStringKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// suggestMapping pairs columns and fields by name, ignoring case, '_' and spaces.
func suggestMapping(info tableInfo, fields []string) map[string]string {
	norm := func(s string) string {
		return strings.NewReplacer("_", "", " ", "", "-", "").Replace(strings.ToLower(s))
	}
	byName := map[string]string{}
	for _, f := range fields {
		byName[norm(f)] = f
	}
	out := map[string]string{}
	for _, c := range info.Columns {
		if f, ok := byName[norm(c.Name)]; ok {
			out[c.Name] = f
		}
	}
	return out
}

func databaseImportPreviewHandler(w http.ResponseWriter, r *http.Request) {
	var req importRequest
	if !decodePost(w, r, &req) {
		return
	}
	if req.format() == "sql" {
		previewSQLScript(w, r, sqlScriptRequest{dbQueryRequest: req.dbQueryRequest, File: req.File})
		return
	}
	reader, size, err := openRecords(req.importSource)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	defer reader.close()
	preview, err := samplePreview(r.Context(), reader)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	preview.Size = size
	if strings.TrimSpace(req.Table) != "" {
		withTable(w, r, &req.dbQueryRequest, &req.Schema, &req.Table, func(_ context.Context, _ *sql.DB, _ string, info tableInfo) {
			preview.Table = &info
			preview.Mapping = suggestMapping(info, preview.Fields)
			preview.Warnings = mappingWarnings(info, preview.Mapping, "")
			dbWriteJSON(w, preview)
		})
		return
	}
	dbWriteJSON(w, preview)
}

// samplePreview keeps the first 20 records and counts the rest for up to 4 s.
func samplePreview(ctx context.Context, reader *recordReader) (importPreview, error) {
	p := importPreview{Fields: slices.Clone(reader.fields), Sample: []map[string]any{}, Mapping: map[string]string{}, Warnings: []string{}}
	seen := map[string]bool{}
	for _, f := range p.Fields {
		seen[f] = true
	}
	deadline := time.Now().Add(4 * time.Second)
	for {
		rec, err := reader.next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return p, err
		}
		p.Records++
		if len(p.Sample) < 20 {
			p.Sample = append(p.Sample, rec)
		}
		if p.Records <= 200 && reader.fields == nil { // JSON: fields are the keys seen in the first records
			for _, k := range sortedKeys(rec) {
				if !seen[k] {
					seen[k] = true
					p.Fields = append(p.Fields, k)
				}
			}
		}
		if p.Records%1000 == 0 && (time.Now().After(deadline) || ctx.Err() != nil) {
			p.Estimated = true
			break
		}
	}
	return p, nil
}

// mappingWarnings flags NOT NULL columns without default left unmapped and keys
// missing for skip/update.
func mappingWarnings(info tableInfo, mapping map[string]string, onConflict string) []string {
	out := []string{}
	for _, c := range info.Columns {
		if _, ok := mapping[c.Name]; !ok && !c.Nullable && c.Default == nil && (!c.PrimaryKey || len(info.PrimaryKey) != 1) {
			out = append(out, "Column "+c.Name+" is NOT NULL without a default: map a field to it or every row will fail.")
		}
	}
	if onConflict == "skip" || onConflict == "update" {
		for _, k := range info.PrimaryKey {
			if _, ok := mapping[k]; !ok {
				out = append(out, "Map the primary key column "+k+" to find duplicates.")
			}
		}
	}
	return out
}

func databaseImportHandler(w http.ResponseWriter, r *http.Request) {
	var req importRequest
	if !decodePost(w, r, &req) {
		return
	}
	if req.format() == "sql" {
		runSQLScriptHandler(w, r, sqlScriptRequest{dbQueryRequest: req.dbQueryRequest, File: req.File, Transaction: req.Transaction, StopOnError: req.StopOnError})
		return
	}
	if req.BatchSize <= 0 || req.BatchSize > 5000 {
		req.BatchSize = 500
	}
	if !slices.Contains([]string{"", "error", "skip", "update"}, req.OnConflict) {
		http.Error(w, "onConflict must be error, skip or update", http.StatusBadRequest)
		return
	}
	db, driver, cleanup, status, err := openSQL(r.Context(), &req.dbQueryRequest)
	if err != nil {
		http.Error(w, err.Error(), status)
		return
	}
	defer cleanup()
	schema, table := splitSchemaTable(driver, strings.TrimSpace(req.Schema), strings.TrimSpace(req.Table))
	info, err := loadTableInfo(r.Context(), db, driver, schema, table)
	if err != nil {
		http.Error(w, safeDatabaseError(err), http.StatusBadRequest)
		return
	}
	if err := checkMapping(info, req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	audit := req.dbQueryRequest
	audit.Query = fmt.Sprintf("INSERT INTO %s -- import of %s", qualifiedTable(driver, schema, table), filepath.Base(req.File))
	if status, err := writePolicy(req.dbQueryRequest); err != nil {
		recordOperation("import", audit, dbQueryResponse{}, err, 0)
		http.Error(w, err.Error(), status)
		return
	}
	reader, _, err := openRecords(req.importSource)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	defer reader.close()
	stream := newJobStream(w)
	start := time.Now()
	sum, err := runImport(r.Context(), db, driver, info, reader, req, func(s importSummary) { stream.progress(s, false) })
	sum.DurationMS = time.Since(start).Milliseconds()
	recordOperation("import", audit, dbQueryResponse{RowsAffected: sum.Inserted + sum.Updated}, err, time.Since(start))
	if err != nil {
		stream.fail(err)
		return
	}
	stream.done(sum)
}

func checkMapping(info tableInfo, req importRequest) error {
	if len(req.Mapping) == 0 {
		return errors.New("map at least one field to a column")
	}
	for target := range req.Mapping {
		if _, ok := info.column(target); !ok {
			return fmt.Errorf("column %s does not exist in %s", target, info.Table)
		}
	}
	if req.OnConflict == "skip" || req.OnConflict == "update" {
		if len(info.PrimaryKey) == 0 {
			return errors.New("skipping or updating duplicates needs a primary key on the table")
		}
		for _, k := range info.PrimaryKey {
			if _, ok := req.Mapping[k]; !ok {
				return fmt.Errorf("map the primary key column %s to skip or update duplicates", k)
			}
		}
	}
	return nil
}

type importRow struct {
	line   int64
	values map[string]any
}

func runImport(ctx context.Context, db *sql.DB, driver string, info tableInfo, reader *recordReader, req importRequest, progress func(importSummary)) (importSummary, error) {
	sum := importSummary{Errors: []rowFailure{}}
	batch := make([]importRow, 0, req.BatchSize)
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		err := importBatch(ctx, db, driver, info, req.OnConflict, batch, &sum)
		batch = batch[:0]
		progress(sum)
		return err
	}
	for {
		if err := ctx.Err(); err != nil {
			return sum, err
		}
		rec, err := reader.next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return sum, err
		}
		sum.Processed++
		values, err := mappedValues(driver, info, req.Mapping, rec, req.DateFormat)
		if err != nil {
			sum.fail(reader.line, err)
		} else {
			batch = append(batch, importRow{line: reader.line, values: values})
		}
		if req.StopOnError && sum.Failed > 0 {
			sum.Stopped = true
			break
		}
		if len(batch) == req.BatchSize {
			if err := flush(); err != nil {
				return sum, err
			}
			if req.StopOnError && sum.Failed > 0 {
				sum.Stopped = true
				return sum, nil
			}
		}
	}
	if sum.Stopped {
		return sum, nil
	}
	return sum, flush()
}

// importBatch writes the batch in one transaction; on a row error it rolls back
// and retries each row in its own transaction to isolate the failing ones.
// Only a cancelled context or a lost connection is returned as an error.
func importBatch(ctx context.Context, db *sql.DB, driver string, info tableInfo, mode string, batch []importRow, sum *importSummary) error {
	outcomes := make([]string, 0, len(batch))
	err := inTx(ctx, db, func(tx *sql.Tx) error {
		for _, row := range batch {
			outcome, err := importOne(ctx, tx, driver, info, mode, row.values)
			if err != nil {
				return err
			}
			outcomes = append(outcomes, outcome)
		}
		return nil
	})
	if err == nil {
		for _, o := range outcomes {
			sum.count(o)
		}
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	for _, row := range batch {
		var outcome string
		err := inTx(ctx, db, func(tx *sql.Tx) error {
			var err error
			outcome, err = importOne(ctx, tx, driver, info, mode, row.values)
			return err
		})
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			sum.fail(row.line, errors.New(safeDatabaseError(err)))
			continue
		}
		sum.count(outcome)
	}
	return nil
}

func (s *importSummary) count(outcome string) {
	switch outcome {
	case "inserted":
		s.Inserted++
	case "updated":
		s.Updated++
	case "skipped":
		s.Skipped++
	}
}

func inTx(ctx context.Context, db *sql.DB, fn func(*sql.Tx) error) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// importOne writes one row according to the duplicate strategy.
func importOne(ctx context.Context, tx *sql.Tx, driver string, info tableInfo, mode string, values map[string]any) (string, error) {
	if mode == "skip" || mode == "update" {
		key := map[string]any{}
		for _, k := range info.PrimaryKey {
			key[k] = values[k]
		}
		exists, err := rowExists(ctx, tx, driver, info, key)
		if err != nil {
			return "", err
		}
		if exists {
			if mode == "skip" {
				return "skipped", nil
			}
			rest := map[string]any{}
			for k, v := range values {
				if !slices.Contains(info.PrimaryKey, k) {
					rest[k] = v
				}
			}
			if len(rest) == 0 {
				return "skipped", nil
			}
			return "updated", execChange(ctx, tx, driver, info, rowChange{Op: "update", Key: key, Values: rest})
		}
	}
	return "inserted", execChange(ctx, tx, driver, info, rowChange{Op: "insert", Values: values})
}

func execChange(ctx context.Context, tx *sql.Tx, driver string, info tableInfo, ch rowChange) error {
	st, err := buildChange(driver, info, ch)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, st.sql, st.args...) // NOSONAR -- identifiers from the catalog, values bound
	return err
}

func rowExists(ctx context.Context, tx *sql.Tx, driver string, info tableInfo, key map[string]any) (bool, error) {
	var parts []string
	var args []any
	for _, k := range info.PrimaryKey {
		col, _ := info.column(k)
		v, err := sqlValue(driver, col, key[k])
		if err != nil {
			return false, err
		}
		args = append(args, v)
		parts = append(parts, quoteSQLIdent(driver, k)+" = "+bind(driver, col, len(args)))
	}
	q := "SELECT 1 FROM " + qualifiedTable(driver, info.Schema, info.Table) + " WHERE " + strings.Join(parts, " AND ")
	var one int
	err := tx.QueryRowContext(ctx, q, args...).Scan(&one) // NOSONAR -- identifiers from the catalog, values bound
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}
