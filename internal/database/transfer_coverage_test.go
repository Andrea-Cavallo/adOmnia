package database

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// ── transfer.go ────────────────────────────────────────────────────────────

func TestCovTransferDelimiterEncodingAndTime(t *testing.T) {
	for _, d := range []string{"", ",", ";", "\\t", "\t", "tab", "|"} {
		opt := textOptions{Delimiter: d}
		r, err := opt.delimiter()
		if err != nil || r == 0 {
			t.Fatalf("delimiter %q: %v %q", d, r, err)
		}
	}
	for _, d := range []string{`"`, "\n", "\r", "ab"} {
		if _, err := (textOptions{Delimiter: d}).delimiter(); err == nil {
			t.Fatalf("delimiter %q must be rejected", d)
		}
	}
	for _, name := range []string{"", "utf-8", "UTF8", "utf-8-bom", "utf-16le", "utf-16", "windows-1252", "cp1252", "iso-8859-1", "latin1"} {
		if _, err := textEncoding(name); err != nil {
			t.Fatalf("encoding %q: %v", name, err)
		}
	}
	if _, err := textEncoding("klingon"); err == nil || !strings.Contains(err.Error(), "unknown encoding") {
		t.Fatalf("unknown encoding error = %v", err)
	}

	ts := time.Date(2026, 3, 4, 5, 6, 7, 123000000, time.UTC)
	if got := formatTime(ts, "unix"); got != ts.Unix() {
		t.Fatalf("unix time = %v", got)
	}
	if got := formatTime(ts, "date"); got != "2026-03-04" {
		t.Fatalf("date format = %v", got)
	}
	if got := formatTime(ts, "unknown"); got != ts.Format(time.RFC3339Nano) {
		t.Fatalf("fallback format = %v", got)
	}
	cases := []struct{ value, preset, want string }{
		{"2026-03-04T05:06:07Z", "iso", "2026-03-04T05:06:07Z"},
		{"2026-03-04 05:06:07", "datetime", "2026-03-04T05:06:07Z"},
		{"2026-03-04", "date", "2026-03-04T00:00:00Z"},
		{"04/03/2026 05:06:07", "eu", "2026-03-04T05:06:07Z"},
		{"03/04/2026 05:06:07", "us", "2026-03-04T05:06:07Z"},
		{"2026-03-04 05:06:07", "", "2026-03-04T05:06:07Z"},
	}
	for _, c := range cases {
		got, ok := parseTime(c.value, c.preset)
		if !ok || got.UTC().Format(time.RFC3339) != c.want {
			t.Fatalf("parseTime(%q,%q) = %v %v", c.value, c.preset, got, ok)
		}
	}
	if _, ok := parseTime("not a date", ""); ok {
		t.Fatal("invalid date must not parse")
	}

	dir := t.TempDir()
	abs := filepath.Join(dir, "out.csv")
	if got, err := targetFile("  " + abs + "  "); err != nil || got != abs {
		t.Fatalf("targetFile = %q %v", got, err)
	}
	if _, err := targetFile("relative.csv"); err == nil {
		t.Fatal("relative output path must be rejected")
	}
	if _, err := targetFile(filepath.Join(dir, "missing", "out.csv")); err == nil {
		t.Fatal("missing destination folder must be rejected")
	}
	src := filepath.Join(dir, "in.csv")
	if err := os.WriteFile(src, []byte("abc"), 0o600); err != nil {
		t.Fatal(err)
	}
	if p, size, err := sourceFile(src); err != nil || p != src || size != 3 {
		t.Fatalf("sourceFile = %q %d %v", p, size, err)
	}
	if _, _, err := sourceFile("relative.csv"); err == nil {
		t.Fatal("relative source must be rejected")
	}
	if _, _, err := sourceFile(dir); err == nil {
		t.Fatal("directory source must be rejected")
	}

	af, err := createAtomic(abs)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := af.WriteString("data"); err != nil {
		t.Fatal(err)
	}
	if err := af.commit(); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(abs); string(data) != "data" {
		t.Fatalf("atomic content = %q", data)
	}
	af2, err := createAtomic(abs)
	if err != nil {
		t.Fatal(err)
	}
	af2.discard()
	if _, err := os.Stat(abs + ".partial"); !os.IsNotExist(err) {
		t.Fatal("discard must remove the partial file")
	}

	var cw countingWriter
	buf := bytes.NewBuffer(nil)
	cw = countingWriter{w: buf}
	if n, err := cw.Write([]byte("hello")); n != 5 || err != nil || cw.n != 5 {
		t.Fatalf("countingWriter = %d %v %d", n, err, cw.n)
	}

	covTransferDelimiterEncodingAndTimePart2(t)
}

// covTransferDelimiterEncodingAndTimePart2 continues TestCovTransferDelimiterEncodingAndTime with the same fixtures.
func covTransferDelimiterEncodingAndTimePart2(t *testing.T) {
	t.Helper()

	// jobStream: progress throttling, failure frames, encoding failure fallback.
	rec := &covFlushRecorder{header: http.Header{}}
	js := newJobStream(rec)
	js.progress("first", false)
	js.progress("suppressed", false)
	if c := strings.Count(rec.body.String(), "progress"); c != 1 {
		t.Fatalf("throttled progress frames = %d: %s", c, rec.body.String())
	}
	js.progress("forced", true)
	js.done("ok")
	js.fail(context.Canceled)
	js.fail(errors.New("boom-secret"))
	js.send(make(chan int))
	body := rec.body.String()
	if !strings.Contains(body, `"cancelled"`) || strings.Contains(body, "boom-secret") ||
		!strings.Contains(body, `"error":"cannot encode the job state"`) {
		t.Fatalf("job frames = %s", body)
	}
	if rec.header.Get("Content-Type") != "application/x-ndjson" {
		t.Fatalf("content type = %q", rec.header.Get("Content-Type"))
	}

	// writePolicy combinations.
	if status, err := writePolicy(dbQueryRequest{Connection: dbConnectionRequest{ReadOnly: true}}); status != http.StatusForbidden || !errors.Is(err, errReadOnly) {
		t.Fatalf("read-only policy = %d %v", status, err)
	}
	on := true
	if status, err := writePolicy(dbQueryRequest{Connection: dbConnectionRequest{SafeMode: &on}}); status != http.StatusConflict || !errors.Is(err, errSafeModeEdit) {
		t.Fatalf("safe mode policy = %d %v", status, err)
	}
	if status, err := writePolicy(dbQueryRequest{Connection: dbConnectionRequest{SafeMode: &on}, Confirm: true}); status != 0 || err != nil {
		t.Fatalf("confirmed policy = %d %v", status, err)
	}

	// openSQL: missing saved connection and unsupported driver.
	if _, _, _, status, err := openSQL(context.Background(), &dbQueryRequest{ConnectionID: "nope"}); err == nil || status != http.StatusBadRequest {
		t.Fatalf("openSQL missing = %d %v", status, err)
	}
	if _, _, _, status, err := openSQL(context.Background(), &dbQueryRequest{Connection: dbConnectionRequest{Driver: "informix"}}); err == nil || status != http.StatusBadRequest {
		t.Fatalf("openSQL unsupported = %d %v", status, err)
	}
}

type covFlushRecorder struct {
	header http.Header
	body   bytes.Buffer
	code   int
}

func (r *covFlushRecorder) Header() http.Header         { return r.header }
func (r *covFlushRecorder) Write(p []byte) (int, error) { return r.body.Write(p) }
func (r *covFlushRecorder) WriteHeader(code int)        { r.code = code }
func (r *covFlushRecorder) Flush()                      {}

// ── transfer_import.go ────────────────────────────────────────────────────

type covRecordSource struct {
	rows []map[string]any
	i    int
}

func (s *covRecordSource) reader(fields []string) *recordReader {
	r := &recordReader{fields: fields}
	r.next = func() (map[string]any, error) {
		if s.i >= len(s.rows) {
			return nil, io.EOF
		}
		row := s.rows[s.i]
		s.i++
		return row, nil
	}
	return r
}

func TestCovImportSourceFormatAndRecords(t *testing.T) {
	if got := (importSource{File: "a.JSON"}).format(); got != "json" {
		t.Fatalf("json format = %q", got)
	}
	if got := (importSource{File: "a.sql"}).format(); got != "sql" {
		t.Fatalf("sql format = %q", got)
	}
	if got := (importSource{File: "a.txt"}).format(); got != "csv" {
		t.Fatalf("csv format = %q", got)
	}
	if got := (importSource{File: "a.txt", Format: "json"}).format(); got != "json" {
		t.Fatalf("explicit format = %q", got)
	}

	dir := t.TempDir()
	empty := filepath.Join(dir, "empty.csv")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := openRecords(importSource{File: empty}); err == nil || !strings.Contains(err.Error(), "empty") {
		t.Fatalf("empty CSV error = %v", err)
	}
	if _, _, err := openRecords(importSource{File: filepath.Join(dir, "missing.csv")}); err == nil {
		t.Fatal("missing file must fail")
	}
	unsupported := filepath.Join(dir, "dump.sql")
	if err := os.WriteFile(unsupported, []byte("SELECT 1;"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := openRecords(importSource{File: unsupported}); err == nil {
		t.Fatal("sql script must not open as records")
	}
	if _, _, err := openRecords(importSource{File: unsupported, Format: "xml"}); err == nil {
		t.Fatal("unknown format must fail")
	}

	// CSV with no header and duplicate/blank headers.
	noHeader := filepath.Join(dir, "noheader.csv")
	if err := os.WriteFile(noHeader, []byte("1;Ada\n2;Linus\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	r, size, err := openRecords(importSource{File: noHeader, Delimiter: ";"})
	if err != nil {
		t.Fatal(err)
	}
	if size <= 0 || len(r.fields) != 2 || r.fields[0] != "1" || r.fields[1] != "Ada" {
		t.Fatalf("header fields = %v size=%d", r.fields, size)
	}
	r.close()
	r, _, err = openRecords(importSource{File: noHeader, Delimiter: ";", NoHeader: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.fields) != 2 || r.fields[0] != "column1" || r.fields[1] != "column2" {
		t.Fatalf("no-header fields = %v", r.fields)
	}
	rec, err := r.next()
	if err != nil || rec["column1"] != "1" || rec["column2"] != "Ada" {
		t.Fatalf("first row = %v %v", rec, err)
	}
	if _, err := r.next(); err != nil {
		t.Fatal(err)
	}
	if _, err := r.next(); !errors.Is(err, io.EOF) {
		t.Fatalf("end = %v", err)
	}
	r.close()

	dupes := filepath.Join(dir, "dupes.csv")
	if err := os.WriteFile(dupes, []byte("a,a,\n1,2,3\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	r, _, err = openRecords(importSource{File: dupes})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.fields) != 3 || r.fields[0] != "a" || r.fields[1] != "column2" || r.fields[2] != "column3" {
		t.Fatalf("deduped fields = %v", r.fields)
	}
	r.close()

	badDelim := importSource{File: noHeader, Delimiter: "ab"}
	if _, _, err := openRecords(badDelim); err == nil {
		t.Fatal("bad delimiter must fail")
	}
	badEnc := importSource{File: noHeader, Format: "csv", Encoding: "bogus"}
	if _, _, err := openRecords(badEnc); err == nil {
		t.Fatal("bad encoding must fail")
	}

	// JSON array with mixed values, plus NDJSON.
	arr := filepath.Join(dir, "rows.json")
	content := `[{"s":"x","n":12345678901234567890,"b":true,"f":false,"z":null,"o":{"k":1},"a":[1,2]}]`
	if err := os.WriteFile(arr, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	r, _, err = openRecords(importSource{File: arr})
	if err != nil {
		t.Fatal(err)
	}

	covImportSourceFormatAndRecordsPart2(t, r, dir)
}

// covImportSourceFormatAndRecordsPart2 continues TestCovImportSourceFormatAndRecords with the same fixtures.
func covImportSourceFormatAndRecordsPart2(t *testing.T, r *recordReader, dir string) {
	t.Helper()
	row, err := r.next()
	if err != nil {
		t.Fatal(err)
	}
	if row["s"] != "x" || row["n"] != "12345678901234567890" || row["b"] != true || row["f"] != false || row["z"] != nil || row["o"] != `{"k":1}` || row["a"] != `[1,2]` {
		t.Fatalf("json row = %#v", row)
	}
	if _, err := r.next(); !errors.Is(err, io.EOF) {
		t.Fatalf("json array end = %v", err)
	}
	r.close()

	nd := filepath.Join(dir, "rows.ndjson")
	if err := os.WriteFile(nd, []byte("\ufeff{\"a\":1}\n{\"a\":2}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	r, _, err = openRecords(importSource{File: nd})
	if err != nil {
		t.Fatal(err)
	}
	row, err = r.next()
	if err != nil || row["a"] != "1" {
		t.Fatalf("ndjson row = %v %v", row, err)
	}
	r.close()

	broken := filepath.Join(dir, "broken.json")
	if err := os.WriteFile(broken, []byte(`[{"a":1}, nope]`), 0o600); err != nil {
		t.Fatal(err)
	}
	r, _, err = openRecords(importSource{File: broken})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = r.next(); err != nil {
		t.Fatal("first record should parse")
	}
	if _, err = r.next(); err == nil || !strings.Contains(err.Error(), "record 2") {
		t.Fatalf("malformed record error = %v", err)
	}
	r.close()
	if _, err := jsonRecords(strings.NewReader(`not json`)); err != nil {
		t.Fatal(err)
	}
}

func TestCovImportTypeClassConvertFieldAndMapping(t *testing.T) {
	classes := map[string]string{
		"BLOB": "binary", "bytea": "binary", "VARBINARY": "binary",
		"varchar2": "text", "varchar(20)": "text", "text": "text", "json": "text", "uuid": "text", "interval": "text",
		"boolean": "bool", "bit": "bool",
		"integer": "int", "bigint": "int",
		"numeric": "number", "decimal": "number", "double precision": "number", "real": "number", "money": "number",
		"date": "time", "time": "time", "datetime2": "time",
		"weird": "text",
	}
	for typ, want := range classes {
		if got := typeClass(tableColumn{Type: typ}); got != want {
			t.Errorf("typeClass(%q) = %q want %q", typ, got, want)
		}
	}

	col := func(name, typ string, nullable bool) tableColumn {
		return tableColumn{Name: name, Type: typ, Nullable: nullable}
	}
	// Non-string booleans become ints for oracle or non-bool columns; other non-strings pass through.
	if v, err := convertField("oracle", col("b", "boolean", true), true, ""); err != nil || v != int64(1) {
		t.Fatalf("oracle bool true = %#v %v", v, err)
	}
	if v, err := convertField("sqlite", col("n", "integer", true), false, ""); err != nil || v != int64(0) {
		t.Fatalf("non-bool column bool = %#v %v", v, err)
	}
	if v, err := convertField("sqlite", col("i", "integer", true), int64(7), ""); err != nil || v != int64(7) {
		t.Fatalf("non-string value = %#v %v", v, err)
	}
	if v, err := convertField("sqlite", col("s", "text", false), "", ""); err != nil || v != "" {
		t.Fatalf("empty text = %#v %v", v, err)
	}
	if v, err := convertField("sqlite", col("i", "integer", true), "  ", ""); err != nil || v != nil {
		t.Fatalf("empty int = %#v %v", v, err)
	}
	if v, err := convertField("sqlite", col("i", "integer", true), "42", ""); err != nil || v != int64(42) {
		t.Fatalf("int = %#v %v", v, err)
	}
	if _, err := convertField("sqlite", col("i", "integer", true), "x", ""); err == nil || !strings.Contains(err.Error(), "is not an integer") {
		t.Fatalf("bad int error = %v", err)
	}
	if v, err := convertField("sqlite", col("n", "decimal", true), " 12.50 ", ""); err != nil || v != "12.50" {
		t.Fatalf("number = %#v %v", v, err)
	}
	if _, err := convertField("sqlite", col("n", "decimal", true), "x", ""); err == nil || !strings.Contains(err.Error(), "is not a number") {
		t.Fatalf("bad number error = %v", err)
	}
	for _, s := range []string{"true", "T", "1", "yes", "y"} {
		if v, err := convertField("postgres", col("b", "boolean", true), s, ""); err != nil || v != true {
			t.Fatalf("bool %q = %#v %v", s, v, err)
		}
		if v, err := convertField("oracle", col("b", "boolean", true), s, ""); err != nil || v != int64(1) {
			t.Fatalf("oracle bool %q = %#v %v", s, v, err)
		}
	}
	for _, s := range []string{"false", "F", "0", "no", "n"} {
		if v, err := convertField("postgres", col("b", "boolean", true), s, ""); err != nil || v != false {
			t.Fatalf("bool %q = %#v %v", s, v, err)
		}
		if v, err := convertField("oracle", col("b", "boolean", true), s, ""); err != nil || v != int64(0) {
			t.Fatalf("oracle bool %q = %#v %v", s, v, err)
		}
	}
	if _, err := convertField("postgres", col("b", "boolean", true), "maybe", ""); err == nil {
		t.Fatal("invalid bool must fail")
	}
	if v, err := convertField("sqlite", col("d", "datetime", true), "2026-01-02 03:04:05", "datetime"); err != nil || v != "2026-01-02 03:04:05" {
		t.Fatalf("sqlite time = %#v %v", v, err)
	}
	if v, err := convertField("postgres", col("d", "timestamp", true), "2026-01-02T03:04:05Z", "iso"); err != nil || v != "2026-01-02T03:04:05Z" {
		t.Fatalf("pg time = %#v %v", v, err)
	}
	if _, err := convertField("sqlite", col("d", "datetime", true), "nope", "datetime"); err == nil {
		t.Fatal("bad date must fail")
	}

	covImportTypeClassConvertFieldAndMappingPart2(t, col)
}

// covImportTypeClassConvertFieldAndMappingPart2 continues TestCovImportTypeClassConvertFieldAndMapping with the same fixtures.
func covImportTypeClassConvertFieldAndMappingPart2(t *testing.T, col func(name string, typ string, nullable bool) tableColumn) {
	t.Helper()
	if v, err := convertField("sqlite", col("bin", "blob", true), "abc", ""); err != nil || v != "abc" {
		t.Fatalf("binary = %#v %v", v, err)
	}

	info := tableInfo{Table: "t", Columns: []tableColumn{
		col("id", "integer", false), col("name", "text", false), col("note", "text", true), col("defaulted", "text", false),
	}}
	def := "x"
	info.Columns[3].Default = &def
	info.Columns[0].PrimaryKey = true
	info.PrimaryKey = []string{"id"}

	out, err := mappedValues("sqlite", info, map[string]string{"id": "ID", "name": "Name"}, map[string]any{"ID": "1", "Name": "Ada"}, "")
	if err != nil || out["id"] != int64(1) || out["name"] != "Ada" {
		t.Fatalf("mappedValues = %#v %v", out, err)
	}
	if _, err := mappedValues("sqlite", info, map[string]string{"name": "missing"}, map[string]any{}, ""); err == nil || !strings.Contains(err.Error(), "cannot be empty") {
		t.Fatalf("required column error = %v", err)
	}
	if _, err := mappedValues("sqlite", info, map[string]string{"id": "ID"}, map[string]any{"ID": "x"}, ""); err == nil {
		t.Fatal("invalid conversion error expected")
	}

	fields := []string{"ID", "Full Name", "e-mail"}
	info.Columns = append(info.Columns, col("full_name", "text", true), col("email", "text", true))
	mapping := suggestMapping(info, fields)
	if mapping["id"] != "ID" || mapping["full_name"] != "Full Name" || mapping["email"] != "e-mail" {
		t.Fatalf("suggestMapping = %v", mapping)
	}

	warnInfo := tableInfo{Table: "t", PrimaryKey: []string{"id"}, Columns: []tableColumn{
		col("id", "integer", false), col("required", "text", false), col("opt", "text", true), col("def", "text", false),
	}}
	warnInfo.Columns[0].PrimaryKey = true
	warnInfo.Columns[3].Default = &def
	warns := mappingWarnings(warnInfo, map[string]string{}, "skip")
	if len(warns) != 2 || !strings.Contains(warns[0], "required") || !strings.Contains(warns[1], "primary key column id") {
		t.Fatalf("warnings = %v", warns)
	}
	if warns := mappingWarnings(warnInfo, map[string]string{"required": "r", "id": "i"}, "update"); len(warns) != 0 {
		t.Fatalf("no warnings expected, got %v", warns)
	}

	reqOK := importRequest{Mapping: map[string]string{"id": "ID"}, OnConflict: "skip"}
	if err := checkMapping(warnInfo, reqOK); err != nil {
		t.Fatalf("checkMapping ok = %v", err)
	}
	if err := checkMapping(warnInfo, importRequest{}); err == nil {
		t.Fatal("empty mapping must fail")
	}
	if err := checkMapping(warnInfo, importRequest{Mapping: map[string]string{"nope": "x"}}); err == nil {
		t.Fatal("unknown column must fail")
	}
	noPK := tableInfo{Table: "t", Columns: warnInfo.Columns}
	if err := checkMapping(noPK, importRequest{Mapping: map[string]string{"id": "ID"}, OnConflict: "update"}); err == nil {
		t.Fatal("conflict strategy without primary key must fail")
	}
}

func TestCovImportRunBatchesConflictAndErrors(t *testing.T) {
	cfg := editFixture(t)
	db, err := openSQLite(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	info, err := loadTableInfo(context.Background(), db, "sqlite", "", "people")
	if err != nil {
		t.Fatal(err)
	}

	// Update existing row and insert new one via runImport in skip/update mode.
	src := &covRecordSource{rows: []map[string]any{
		{"ID": "1", "Name": "Ada Lovelace", "City": "London", "Age": "37"},
		{"ID": "2", "Name": "Dup", "City": "X", "Age": "1"},
		{"ID": "20", "Name": "New", "City": "Y", "Age": "30"},
		{"ID": "21", "Name": "Bad", "City": "Y", "Age": "notanumber"},
	}}
	rr := src.reader([]string{"ID", "Name", "City", "Age"})
	req := importRequest{Mapping: map[string]string{"id": "ID", "name": "Name", "city": "City", "age": "Age"}, OnConflict: "skip", BatchSize: 2}
	rr.line = 1
	sum, err := runImport(context.Background(), db, "sqlite", info, rr, req, func(importSummary) {})
	if err != nil {
		t.Fatal(err)
	}
	if sum.Processed != 4 || sum.Skipped != 2 || sum.Inserted != 1 || sum.Failed != 1 || sum.Errors[0].Reason == "" {
		t.Fatalf("skip summary = %+v", sum)
	}

	// Update mode.
	src.i = 0
	rr = src.reader([]string{"ID", "Name", "City", "Age"})
	req.OnConflict = "update"
	req.StopOnError = true
	req.BatchSize = 1
	sum, err = runImport(context.Background(), db, "sqlite", info, rr, req, func(importSummary) {})
	if err != nil || sum.Updated != 3 || sum.Failed != 1 || sum.Stopped != true || sum.Processed != 4 {
		t.Fatalf("update stop summary = %+v err=%v", sum, err)
	}

	// Batch transaction failure retries row by row: a duplicate primary key is isolated.
	dupInfo := tableInfo{Table: "people", Columns: info.Columns, PrimaryKey: []string{"id"}}
	batch := []importRow{
		{line: 1, values: map[string]any{"id": int64(500), "name": "OK", "city": nil, "age": int64(1)}},
		{line: 2, values: map[string]any{"id": int64(500), "name": "Dup", "city": nil, "age": int64(2)}},
		{line: 3, values: map[string]any{"id": int64(501), "name": "OK2", "city": nil, "age": int64(3)}},
	}
	sum = importSummary{Errors: []rowFailure{}}
	if err := importBatch(context.Background(), db, "sqlite", dupInfo, "error", batch, &sum); err != nil {
		t.Fatal(err)
	}
	if sum.Inserted != 2 || sum.Failed != 1 || len(sum.Errors) != 1 {
		t.Fatalf("retry summary = %+v", sum)
	}

	// Cancelled context aborts the import and the batch.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	src.i = 0
	rr = src.reader([]string{"ID"})
	if _, err := runImport(ctx, db, "sqlite", info, rr, importRequest{Mapping: map[string]string{"id": "ID"}}, func(importSummary) {}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled runImport = %v", err)
	}
	if err := importBatch(ctx, db, "sqlite", info, "error", batch, &sum); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled importBatch = %v", err)
	}

	// A reader failure is returned.
	bad := &recordReader{fields: []string{"a"}}
	bad.next = func() (map[string]any, error) { return nil, errors.New("read failed") }
	if _, err := runImport(context.Background(), db, "sqlite", info, bad, importRequest{Mapping: map[string]string{"id": "a"}}, func(importSummary) {}); err == nil {
		t.Fatal("reader error must propagate")
	}

	// importOne directly: update with no non-key columns is a skip.
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	outcome, err := importOne(context.Background(), tx, "sqlite", dupInfo, "update", map[string]any{"id": int64(500)})
	if err != nil || outcome != "skipped" {
		t.Fatalf("key-only update = %q %v", outcome, err)
	}
	outcome, err = importOne(context.Background(), tx, "sqlite", dupInfo, "update", map[string]any{"id": int64(500), "name": "Renamed"})
	if err != nil || outcome != "updated" {
		t.Fatalf("update outcome = %q %v", outcome, err)
	}
	_ = tx.Rollback()

	// Summary caps reported failures.
	var capSum importSummary
	for i := range maxReportedFailures + 5 {
		capSum.fail(int64(i), errors.New("e"))
	}
	if capSum.Failed != int64(maxReportedFailures+5) || len(capSum.Errors) != maxReportedFailures {
		t.Fatalf("failure cap = %d/%d", capSum.Failed, len(capSum.Errors))
	}
	capSum.count("inserted")
	capSum.count("updated")
	capSum.count("skipped")
	capSum.count("other")
	if capSum.Inserted != 1 || capSum.Updated != 1 || capSum.Skipped != 1 {
		t.Fatalf("counts = %+v", capSum)
	}

	// samplePreview: malformed record fails; JSON fields discovered from rows.
	p, err := samplePreview(context.Background(), src.reader(nil))
	if err != nil || p.Records != 4 || len(p.Sample) != 4 || len(p.Fields) != 4 || p.Fields[0] != "Age" {
		t.Fatalf("preview = %+v %v", p, err)
	}
	badPreview := &recordReader{}
	badPreview.next = func() (map[string]any, error) {
		return nil, errors.New("broken")
	}
	if _, err := samplePreview(context.Background(), badPreview); err == nil {
		t.Fatal("preview must return reader error")
	}
}

func TestCovImportHandlersErrorPaths(t *testing.T) {
	cfg := editFixture(t)
	dir := t.TempDir()
	// Preview: nonexistent file, unknown conflict, unknown mapping column.
	w := serveDatabase(t, http.MethodPost, "/database/import/preview", map[string]any{"connection": cfg, "file": filepath.Join(dir, "missing.csv")})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("missing preview file = %d", w.Code)
	}
	src := filepath.Join(dir, "in.csv")
	if err := os.WriteFile(src, []byte("id,name\n1,A\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	w = serveDatabase(t, http.MethodPost, "/database/import", map[string]any{"connection": cfg, "file": src, "table": "people", "mapping": map[string]string{"id": "id"}, "onConflict": "bogus"})
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "onConflict") {
		t.Fatalf("bad onConflict = %d %s", w.Code, w.Body.String())
	}
	w = serveDatabase(t, http.MethodPost, "/database/import", map[string]any{"connection": cfg, "file": src, "table": "people", "mapping": map[string]string{"nope": "id"}})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("unknown mapping column = %d %s", w.Code, w.Body.String())
	}
	w = serveDatabase(t, http.MethodPost, "/database/import", map[string]any{"connection": cfg, "file": src, "table": "missing", "mapping": map[string]string{"id": "id"}})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("missing table = %d %s", w.Code, w.Body.String())
	}
	// Preview with malformed CSV-like JSON returns 400.
	badJSON := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(badJSON, []byte(`[{"a":1}, ???]`), 0o600); err != nil {
		t.Fatal(err)
	}
	w = serveDatabase(t, http.MethodPost, "/database/import/preview", map[string]any{"connection": cfg, "file": badJSON})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("malformed preview = %d %s", w.Code, w.Body.String())
	}
	// SQL script path through import handler with missing file.
	missingSQL := filepath.Join(dir, "missing.sql")
	w = serveDatabase(t, http.MethodPost, "/database/import", map[string]any{"connection": cfg, "file": missingSQL})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("missing script = %d", w.Code)
	}
	// Empty preview without table returns fields/sample.
	w = serveDatabase(t, http.MethodPost, "/database/import/preview", map[string]any{"connection": cfg, "file": src})
	p := decodeBody[importPreview](t, w.Body.String())
	if p.Records != 1 || p.Size <= 0 || len(p.Fields) != 2 {
		t.Fatalf("preview = %+v", p)
	}
}

// ── transfer_export.go ────────────────────────────────────────────────────

func TestCovExportLiteralsCellsAndSinks(t *testing.T) {
	if !isHex("00ffAB") || isHex("0") || isHex("zz") {
		t.Fatal("isHex results wrong")
	}
	cases := []struct {
		driver string
		v      any
		want   string
	}{
		{"sqlserver", true, "1"},
		{"oracle", false, "0"},
		{"postgres", true, "TRUE"},
		{"postgres", `\xcafe`, `'\xcafe'::bytea`},
		{"sqlserver", `\xcafe`, "0xcafe"},
		{"oracle", `\xcafe`, "HEXTORAW('cafe')"},
		{"sqlite", `\xcafe`, "X'cafe'"},
		{"sqlite", `\xzz`, `'\xzz'`},
		{"sqlite", nil, "NULL"},
		{"sqlite", "O'Hara", "'O''Hara'"},
		{"sqlite", true, "TRUE"},
		{"sqlite", int64(9), "9"},
	}
	for _, c := range cases {
		if got := exportLiteral(c.driver, c.v); got != c.want {
			t.Errorf("exportLiteral(%s,%#v) = %q want %q", c.driver, c.v, got, c.want)
		}
	}
	if cellText(nil, "NULL") != "NULL" || cellText("x", "") != "x" ||
		cellText(float64(1.5), "") != "1.5" || cellText(float32(2.5), "") != "2.5" ||
		cellText(int64(3), "") != "3" {
		t.Fatal("cellText results wrong")
	}

	var buf bytes.Buffer
	csvSink, err := newSink(&buf, "sqlite", "t", exportRequest{Format: "csv", NoHeader: true, NullText: "<null>"})
	if err != nil {
		t.Fatal(err)
	}
	if err := csvSink.header([]string{"a", "b"}); err != nil {
		t.Fatal(err)
	}
	if err := csvSink.row([]any{nil, "x"}); err != nil {
		t.Fatal(err)
	}
	if err := csvSink.close(); err != nil {
		t.Fatal(err)
	}
	if buf.String() != "<null>,x\n" {
		t.Fatalf("csv sink = %q", buf.String())
	}

	buf.Reset()
	if _, err := newSink(&buf, "sqlite", "t", exportRequest{Format: "xml"}); err == nil {
		t.Fatal("unknown format must fail")
	}
	if _, err := newSink(&buf, "sqlite", "t", exportRequest{Format: "csv", Delimiter: "zz"}); err == nil {
		t.Fatal("bad delimiter must fail")
	}
	if _, err := newSink(&buf, "sqlite", "t", exportRequest{Format: "csv", Encoding: "bad"}); err == nil {
		t.Fatal("bad encoding must fail")
	}

	buf.Reset()
	js, err := newSink(&buf, "sqlite", "t", exportRequest{Format: "json"})
	if err != nil {
		t.Fatal(err)
	}
	if err := js.header([]string{"a"}); err != nil {
		t.Fatal(err)
	}
	if err := js.row([]any{1}); err != nil {
		t.Fatal(err)
	}
	if err := js.row([]any{2}); err != nil {
		t.Fatal(err)
	}
	if err := js.close(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), `"a": 1`) || !strings.Contains(buf.String(), `"a": 2`) {
		t.Fatalf("json sink = %q", buf.String())
	}

	buf.Reset()
	ss, err := newSink(&buf, "mysql", "`t`", exportRequest{Format: "sql"})
	if err != nil {
		t.Fatal(err)
	}
	if err := ss.header([]string{"a", "b"}); err != nil {
		t.Fatal(err)
	}
	if err := ss.row([]any{nil, true}); err != nil {
		t.Fatal(err)
	}
	if err := ss.close(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "INSERT INTO `t` (`a`, `b`) VALUES (NULL, TRUE);") {
		t.Fatalf("sql sink = %q", buf.String())
	}

	// XLSX sink: every value kind and the row cap.
	buf.Reset()
	xs, err := newXLSXSink(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if err := xs.header([]string{"col"}); err != nil {
		t.Fatal(err)
	}
	if err := xs.row([]any{nil, true, false, int64(1), float64(2.5), "a<&>b", strings.Repeat("x", 33000)}); err != nil {
		t.Fatal(err)
	}
	if err := xs.close(); err != nil {
		t.Fatal(err)
	}
	if buf.Len() == 0 {
		t.Fatal("xlsx output empty")
	}
	xs2, _ := newXLSXSink(&bytes.Buffer{})
	xs2.rows = xlsxMaxRows
	if err := xs2.row([]any{"x"}); err == nil {
		t.Fatal("xlsx row cap must fail")
	}
}

func TestCovExportQueryAndRunErrors(t *testing.T) {
	cfg := editFixture(t)
	db, err := openSQLite(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	if _, _, err := exportQuery(ctx, db, "sqlite", exportRequest{}); err == nil {
		t.Fatal("empty export must fail")
	}
	if _, _, err := exportQuery(ctx, db, "sqlite", exportRequest{Query: "DELETE FROM people"}); err == nil {
		t.Fatal("write export must fail")
	}
	q, table, err := exportQuery(ctx, db, "sqlite", exportRequest{Query: "SELECT 1;", SQLTable: "out"})
	if err != nil || q != "SELECT 1" || table != `"out"` {
		t.Fatalf("query export = %q %q %v", q, table, err)
	}
	q, table, err = exportQuery(ctx, db, "sqlite", exportRequest{Query: "SELECT 1"})
	if err != nil || table != `"exported"` {
		t.Fatalf("default table = %q %q %v", q, table, err)
	}
	if _, _, err := exportQuery(ctx, db, "sqlite", exportRequest{Table: "people", Columns: []string{"nope"}}); err == nil {
		t.Fatal("unknown export column must fail")
	}
	if _, _, err := exportQuery(ctx, db, "sqlite", exportRequest{Table: "missing"}); err == nil {
		t.Fatal("missing export table must fail")
	}
	q, table, err = exportQuery(ctx, db, "sqlite", exportRequest{Table: "people", Columns: []string{"id", "name"}})
	if err != nil || q != `SELECT "id", "name" FROM "people"` || table != `"people"` {
		t.Fatalf("table export query = %q %q %v", q, table, err)
	}
	dir := t.TempDir()
	if _, err := runExport(ctx, db, "sqlite", "SELECT * FROM missing", "", filepath.Join(dir, "x.csv"), exportRequest{Format: "csv"}, func(int64, int64) {}); err == nil {
		t.Fatal("bad query export must fail")
	}
	// Failed export leaves no partial file.
	badPath := filepath.Join(dir, "bad.csv")
	if _, err := runExport(ctx, db, "sqlite", "SELECT 1", "", badPath, exportRequest{Format: "bogus"}, func(int64, int64) {}); err == nil {
		t.Fatal("unknown format export must fail")
	}
	if _, err := os.Stat(badPath + ".partial"); !os.IsNotExist(err) {
		t.Fatal("failed export left partial file")
	}
	// Happy path with CSV null text through runExport.
	out := filepath.Join(dir, "ok.csv")
	res, err := runExport(ctx, db, "sqlite", "SELECT id, city FROM people ORDER BY id", "", out, exportRequest{Format: "csv", NullText: "NULL"}, func(int64, int64) {})
	if err != nil || res.Rows != 4 || res.Bytes == 0 {
		t.Fatalf("runExport = %+v %v", res, err)
	}
	data, _ := os.ReadFile(out)
	if !strings.Contains(string(data), "id,city\n1,London\n2,Helsinki\n3,NULL\n") {
		t.Fatalf("csv output = %q", data)
	}
	// Export handler errors: bad path and bad query.
	w := serveDatabase(t, http.MethodPost, "/database/export", map[string]any{"connection": cfg, "table": "people", "format": "csv", "path": "rel.csv"})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("bad export path = %d", w.Code)
	}
	w = serveDatabase(t, http.MethodPost, "/database/export", map[string]any{"connection": cfg, "query": "DELETE FROM people", "format": "csv", "path": filepath.Join(dir, "q.csv")})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("write query export = %d", w.Code)
	}
}

// ── transfer_script.go ────────────────────────────────────────────────────

func TestCovScriptHelpersAndRunModes(t *testing.T) {
	dir := t.TempDir()
	scriptPath := filepath.Join(dir, "s.sql")
	if err := os.WriteFile(scriptPath, []byte("\ufeffINSERT INTO logs VALUES ('a');"), 0o600); err != nil {
		t.Fatal(err)
	}
	text, size, err := readScript(scriptPath)
	if err != nil || size == 0 || strings.HasPrefix(text, "\ufeff") {
		t.Fatalf("readScript = %q %d %v", text, size, err)
	}
	if _, _, err := readScript("relative.sql"); err == nil {
		t.Fatal("relative script must fail")
	}
	if _, _, err := readScript(dir); err == nil {
		t.Fatal("directory script must fail")
	}

	stmts := splitScript("mysql", "SELECT 1; INSERT INTO t VALUES ('a\\\\b;c'); -- x;\nDELETE FROM t")
	if len(stmts) != 3 {
		t.Fatalf("mysql split = %q", stmts)
	}
	if got := splitScript("oracle", "SELECT 1 FROM dual; BEGIN NULL; END; /\nSELECT 2 FROM dual"); len(got) != 2 {
		t.Fatalf("oracle split = %q", got)
	}
	if got := splitScript("sqlserver", "SELECT 1\nGO\nSELECT 2"); len(got) != 2 {
		t.Fatalf("sqlserver split = %q", got)
	}

	all := "COPY t FROM stdin;\n\\i file.sql\nCREATE TABLE t (a INT) ENGINE=InnoDB;\nSELECT 1\nGO\nPRAGMA foreign_keys=ON;"
	warns := scriptWarnings("postgres", all)
	if len(warns) != 5 {
		t.Fatalf("scriptWarnings = %v", warns)
	}
	if got := scriptWarnings("mysql", "CREATE TABLE t (a INT) ENGINE=InnoDB"); len(got) != 0 {
		t.Fatalf("mysql warnings = %v", got)
	}
	if got := scriptWarnings("sqlserver", "SELECT 1\nGO"); len(got) != 0 {
		t.Fatalf("sqlserver GO warning = %v", got)
	}
	if clip("abcdef", 3) != "abc…" || clip("abc", 5) != "abc" {
		t.Fatal("clip results wrong")
	}

	cfg := editFixture(t)
	db, err := openSQLite(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	// Stop on error leaves earlier statements applied.
	sum, err := runScript(context.Background(), db, []string{"INSERT INTO logs VALUES ('a')", "INSERT INTO missing VALUES (1)", "INSERT INTO logs VALUES ('b')"},
		sqlScriptRequest{StopOnError: true}, func(int) {})
	if err != nil || !sum.Stopped || sum.Failed != 1 || sum.Executed != 1 || len(sum.Errors) != 1 {
		t.Fatalf("stopOnError summary = %+v %v", sum, err)
	}
	// Normal mode continues after a failure.
	sum, err = runScript(context.Background(), db, []string{"INSERT INTO missing VALUES (1)", "INSERT INTO logs VALUES ('c')"}, sqlScriptRequest{}, func(int) {})
	if err != nil || sum.Failed != 1 || sum.Executed != 1 || sum.RolledBack {
		t.Fatalf("continue summary = %+v %v", sum, err)
	}
	// Cancelled context aborts.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := runScript(ctx, db, []string{"SELECT 1"}, sqlScriptRequest{}, func(int) {}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled script = %v", err)
	}
	// Handler: empty script, missing file, read-only policy.
	emptyFile := filepath.Join(dir, "empty.sql")
	if err := os.WriteFile(emptyFile, []byte(" ; \n -- only comment\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	w := serveDatabase(t, http.MethodPost, "/database/import", map[string]any{"connection": cfg, "file": emptyFile})
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "no statements") {
		t.Fatalf("empty script = %d %s", w.Code, w.Body.String())
	}
	ro := cfg
	ro.ReadOnly = true
	w = serveDatabase(t, http.MethodPost, "/database/import", map[string]any{"connection": ro, "file": scriptPath})
	if w.Code != http.StatusForbidden {
		t.Fatalf("read-only script = %d %s", w.Code, w.Body.String())
	}
	w = serveDatabase(t, http.MethodPost, "/database/import/preview", map[string]any{"connection": cfg, "file": scriptPath})
	if w.Code != http.StatusOK {
		t.Fatalf("preview script = %d %s", w.Code, w.Body.String())
	}
}

// F-6357138ba7: CSV export must neutralize spreadsheet formulas stored in
// table data, otherwise opening the file in Excel/LibreOffice executes them.
func TestCovCsvSinkNeutralizesFormulas(t *testing.T) {
	var buf bytes.Buffer
	sink, err := newSink(&buf, "sqlite", "t", exportRequest{Format: "csv"})
	if err != nil {
		t.Fatal(err)
	}
	if err := sink.header([]string{"c1", "c2", "c3", "c4", "c5", "c6", "c7", "c8", "c9", "c10", "c11", "c12", "=cmd|'/c calc'!A1"}); err != nil {
		t.Fatal(err)
	}
	if err := sink.row([]any{"=cmd|'/c calc'!A1", "+SUM(A1:A2)", "-2+3", "@rush", "\t=1", "\r=1", "  =1", "plain", "-5", 5, -5, float64(-2.5), nil}); err != nil {
		t.Fatal(err)
	}
	if err := sink.close(); err != nil {
		t.Fatal(err)
	}
	got := buf.String()
	for _, want := range []string{
		"'=cmd|'/c calc'!A1", // header and row cells neutralized
		"'+SUM(A1:A2)",
		"'-2+3",
		"'@rush",
		"'\t=1",
		"'\r=1",
		"'  =1",
		"plain",
		"-5", // numbers stay numeric text, no prefix
		"-2.5",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("csv output missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "\n=cmd") || strings.HasPrefix(got, "=cmd") {
		t.Errorf("raw formula cell leaked into csv:\n%s", got)
	}
}
