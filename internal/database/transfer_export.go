package database

import (
	"archive/zip"
	"bufio"
	"context"
	"database/sql"
	"encoding/csv"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
	"golang.org/x/text/encoding"
)

// exportRequest exports a table (Table set) or a read query (Query set) to a file,
// reading every row: the console limit does not apply.
type exportRequest struct {
	dbQueryRequest
	textOptions
	Schema string `json:"schema"`
	Table  string `json:"table"`
	// Columns selects and orders the exported columns; empty = all.
	Columns []string `json:"columns"`
	Format  string   `json:"format"` // csv | json | sql | xlsx
	Path    string   `json:"path"`
	// SQLTable names the INSERT target of a SQL export of a query (default "exported").
	SQLTable string `json:"sqlTable"`
}

type exportResult struct {
	Path       string `json:"path"`
	Rows       int64  `json:"rows"`
	Bytes      int64  `json:"bytes"`
	DurationMS int64  `json:"durationMs"`
}

// rowSink is one output format.
type rowSink interface {
	header(cols []string) error
	row(vals []any) error
	close() error
}

const xlsxMaxRows = 1_048_576

func databaseExportHandler(w http.ResponseWriter, r *http.Request) {
	var req exportRequest
	if !decodePost(w, r, &req) {
		return
	}
	path, err := targetFile(req.Path)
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
	query, insertTable, err := exportQuery(r.Context(), db, driver, req)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	stream := newJobStream(w)
	res, err := runExport(r.Context(), db, driver, query, insertTable, path, req, func(rows, bytes int64) {
		stream.progress(map[string]int64{"rows": rows, "bytes": bytes}, false)
	})
	if err != nil {
		stream.fail(err)
		return
	}
	stream.done(res)
}

// exportQuery builds the SELECT of a table export (columns checked against the
// catalog and quoted) or validates a query export (reads only).
func exportQuery(ctx context.Context, db *sql.DB, driver string, req exportRequest) (string, string, error) {
	if strings.TrimSpace(req.Table) == "" {
		q := strings.TrimSpace(strings.TrimRight(strings.TrimSpace(req.Query), ";"))
		if q == "" {
			return "", "", errors.New("choose a table or a query to export")
		}
		if isWriteQuery(driver, q) {
			return "", "", errors.New("only a query that reads rows can be exported")
		}
		name := strings.TrimSpace(req.SQLTable)
		if name == "" {
			name = "exported"
		}
		return q, quoteSQLIdent(driver, name), nil
	}
	schema, table := splitSchemaTable(driver, strings.TrimSpace(req.Schema), strings.TrimSpace(req.Table))
	info, err := loadTableInfo(ctx, db, driver, schema, table)
	if err != nil {
		return "", "", errors.New(safeDatabaseError(err))
	}
	cols := req.Columns
	if len(cols) == 0 {
		for _, c := range info.Columns {
			cols = append(cols, c.Name)
		}
	}
	quoted := make([]string, 0, len(cols))
	for _, c := range cols {
		if _, ok := info.column(c); !ok {
			return "", "", fmt.Errorf("column %s does not exist in %s", c, table)
		}
		quoted = append(quoted, quoteSQLIdent(driver, c))
	}
	target := qualifiedTable(driver, schema, table)
	return "SELECT " + strings.Join(quoted, ", ") + " FROM " + target, target, nil
}

func runExport(ctx context.Context, db *sql.DB, driver, query, insertTable, path string, req exportRequest, progress func(rows, bytes int64)) (exportResult, error) {
	start := time.Now()
	rows, err := db.QueryContext(ctx, query) // NOSONAR -- table/columns quoted from the catalog, or a user query checked to only read
	if err != nil {
		return exportResult{}, serverError(err.Error())
	}
	defer rows.Close()
	types, err := rows.ColumnTypes()
	if err != nil {
		return exportResult{}, err
	}
	cols, meta := describeColumns(types)
	file, err := createAtomic(path)
	if err != nil {
		return exportResult{}, err
	}
	counter := &countingWriter{w: file}
	buffered := bufio.NewWriterSize(counter, 256<<10)
	sink, err := newSink(buffered, driver, insertTable, req)
	if err != nil {
		file.discard()
		return exportResult{}, err
	}
	n, err := copyRows(rows, cols, meta, sink, req, func(n int64) { progress(n, counter.n) })
	if err == nil {
		err = sink.close()
	}
	if err == nil {
		err = buffered.Flush()
	}
	if err != nil {
		file.discard()
		return exportResult{}, err
	}
	if err := file.commit(); err != nil {
		return exportResult{}, err
	}
	return exportResult{Path: path, Rows: n, Bytes: counter.n, DurationMS: time.Since(start).Milliseconds()}, nil
}

func newSink(w io.Writer, driver, insertTable string, req exportRequest) (rowSink, error) {
	switch req.Format {
	case "csv", "":
		delim, err := req.delimiter()
		if err != nil {
			return nil, err
		}
		enc, err := textEncoding(req.Encoding)
		if err != nil {
			return nil, err
		}
		if enc != nil {
			w = encoding.ReplaceUnsupported(enc.NewEncoder()).Writer(w)
		}
		cw := csv.NewWriter(w)
		cw.Comma = delim
		return &csvSink{w: cw, withHeader: !req.NoHeader, null: req.NullText}, nil
	case "json":
		return &jsonSink{w: w}, nil
	case "sql":
		return &sqlSink{w: w, driver: driver, table: insertTable}, nil
	case "xlsx":
		return newXLSXSink(w)
	}
	return nil, errors.New("unknown export format " + req.Format)
}

func copyRows(rows *sql.Rows, cols []string, meta []columnMeta, sink rowSink, req exportRequest, progress func(int64)) (int64, error) {
	if err := sink.header(cols); err != nil {
		return 0, err
	}
	values := make([]any, len(cols))
	ptrs := make([]any, len(cols))
	for i := range values {
		ptrs[i] = &values[i]
	}
	out := make([]any, len(cols))
	var n int64
	for rows.Next() {
		if err := rows.Scan(ptrs...); err != nil {
			return n, err
		}
		for i, v := range values {
			if t, ok := v.(time.Time); ok {
				out[i] = formatTime(t, req.DateFormat)
				continue
			}
			out[i] = jsonValue(v, &meta[i])
		}
		if err := sink.row(out); err != nil {
			return n, err
		}
		n++
		if n%500 == 0 {
			progress(n)
		}
	}
	progress(n)
	return n, rows.Err()
}

// cellText is the text form of a value for CSV.
func cellText(v any, null string) string {
	switch t := v.(type) {
	case nil:
		return null
	case string:
		return t
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	case float32:
		return strconv.FormatFloat(float64(t), 'f', -1, 32)
	default:
		return fmt.Sprint(t)
	}
}

type csvSink struct {
	w          *csv.Writer
	withHeader bool
	null       string
	rec        []string
}

// csvCellText neutralizes spreadsheet formula injection (F-6357138ba7): a text
// cell whose first non-blank character is =, +, - or @, or that starts with a
// tab or carriage return, is prefixed with a single quote so Excel and
// LibreOffice treat it as literal text instead of evaluating it as a formula.
// Numeric values are formatted by cellText and can never be formulas, so they
// are passed through unchanged.
func csvCellText(s string) string {
	if s == "" {
		return s
	}
	if s[0] == '\t' || s[0] == '\r' {
		return "'" + s
	}
	trimmed := strings.TrimLeft(s, " \t\r\n\v\f")
	if trimmed == "" {
		return s
	}
	switch trimmed[0] {
	case '=', '+', '-', '@':
		return "'" + s
	}
	return s
}

func (s *csvSink) header(cols []string) error {
	s.rec = make([]string, len(cols))
	if !s.withHeader {
		return nil
	}
	for i, c := range cols {
		s.rec[i] = csvCellText(c)
	}
	return s.w.Write(s.rec)
}

func (s *csvSink) row(vals []any) error {
	for i, v := range vals {
		text := cellText(v, s.null)
		if _, ok := v.(string); ok {
			text = csvCellText(text)
		}
		s.rec[i] = text
	}
	return s.w.Write(s.rec)
}

func (s *csvSink) close() error { s.w.Flush(); return s.w.Error() }

type jsonSink struct {
	w    io.Writer
	keys [][]byte
	n    int
}

func (s *jsonSink) header(cols []string) error {
	for _, c := range cols {
		k, err := jsonutil.Marshal(c)
		if err != nil {
			return err
		}
		s.keys = append(s.keys, k)
	}
	_, err := io.WriteString(s.w, "[")
	return err
}

func (s *jsonSink) row(vals []any) error {
	var b strings.Builder
	if s.n > 0 {
		b.WriteString(",")
	}
	s.n++
	b.WriteString("\n  {")
	for i, v := range vals {
		if i > 0 {
			b.WriteString(", ")
		}
		data, err := jsonutil.Marshal(v)
		if err != nil {
			return err
		}
		b.Write(s.keys[i])
		b.WriteString(": ")
		b.Write(data)
	}
	b.WriteString("}")
	_, err := io.WriteString(s.w, b.String())
	return err
}

func (s *jsonSink) close() error {
	_, err := io.WriteString(s.w, "\n]\n")
	return err
}

type sqlSink struct {
	w      io.Writer
	driver string
	table  string
	prefix string
}

func (s *sqlSink) header(cols []string) error {
	quoted := make([]string, len(cols))
	for i, c := range cols {
		quoted[i] = quoteSQLIdent(s.driver, c)
	}
	s.prefix = "INSERT INTO " + s.table + " (" + strings.Join(quoted, ", ") + ") VALUES ("
	return nil
}

func (s *sqlSink) row(vals []any) error {
	parts := make([]string, len(vals))
	for i, v := range vals {
		parts[i] = exportLiteral(s.driver, v)
	}
	_, err := io.WriteString(s.w, s.prefix+strings.Join(parts, ", ")+");\n")
	return err
}

func (s *sqlSink) close() error { return nil }

// exportLiteral renders a scanned value as a literal of the dialect; binary
// values (\x… hex from jsonValue) use the engine's hex syntax.
func exportLiteral(driver string, v any) string {
	switch t := v.(type) {
	case bool:
		if driver == "sqlserver" || driver == "oracle" {
			if t {
				return "1"
			}
			return "0"
		}
	case string:
		if hexDigits, ok := strings.CutPrefix(t, `\x`); ok && isHex(hexDigits) {
			switch driver {
			case "postgres":
				return "'\\x" + hexDigits + "'::bytea"
			case "sqlserver":
				return "0x" + hexDigits
			case "oracle":
				return "HEXTORAW('" + hexDigits + "')"
			default:
				return "X'" + hexDigits + "'"
			}
		}
	}
	return sqlLiteral(v)
}

func isHex(s string) bool {
	if len(s)%2 != 0 {
		return false
	}
	for _, c := range s {
		if !strings.ContainsRune("0123456789abcdefABCDEF", c) {
			return false
		}
	}
	return true
}

// xlsxSink writes a minimal Office Open XML workbook (one sheet, inline strings)
// row by row, so a large export never sits in memory.
// ponytail: no styles part (plain header row); add xl/styles.xml when bold headers or date cells are asked for.
type xlsxSink struct {
	zip   *zip.Writer
	sheet io.Writer
	rows  int
}

const xlsxNS = `http://schemas.openxmlformats.org/`

var xlsxParts = []struct{ name, body string }{
	{"[Content_Types].xml", `<Types xmlns="` + xlsxNS + `package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/></Types>`},
	{"_rels/.rels", `<Relationships xmlns="` + xlsxNS + `package/2006/relationships"><Relationship Id="rId1" Type="` + xlsxNS + `officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/></Relationships>`},
	{"xl/workbook.xml", `<workbook xmlns="` + xlsxNS + `spreadsheetml/2006/main" xmlns:r="` + xlsxNS + `officeDocument/2006/relationships"><sheets><sheet name="Data" sheetId="1" r:id="rId1"/></sheets></workbook>`},
	{"xl/_rels/workbook.xml.rels", `<Relationships xmlns="` + xlsxNS + `package/2006/relationships"><Relationship Id="rId1" Type="` + xlsxNS + `officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/></Relationships>`},
}

func newXLSXSink(w io.Writer) (*xlsxSink, error) {
	z := zip.NewWriter(w)
	for _, p := range xlsxParts {
		f, err := z.Create(p.name)
		if err != nil {
			return nil, err
		}
		if _, err := io.WriteString(f, xml.Header+p.body); err != nil {
			return nil, err
		}
	}
	sheet, err := z.Create("xl/worksheets/sheet1.xml")
	if err != nil {
		return nil, err
	}
	if _, err := io.WriteString(sheet, xml.Header+`<worksheet xmlns="`+xlsxNS+`spreadsheetml/2006/main"><sheetData>`); err != nil {
		return nil, err
	}
	return &xlsxSink{zip: z, sheet: sheet}, nil
}

func (s *xlsxSink) header(cols []string) error {
	vals := make([]any, len(cols))
	for i, c := range cols {
		vals[i] = c
	}
	return s.row(vals)
}

func (s *xlsxSink) row(vals []any) error {
	if s.rows >= xlsxMaxRows {
		return errors.New("Excel sheets hold at most 1,048,576 rows: export to CSV or filter the rows")
	}
	s.rows++
	var b strings.Builder
	b.WriteString("<row>")
	for _, v := range vals {
		switch t := v.(type) {
		case nil:
			b.WriteString("<c/>")
		case bool:
			b.WriteString(`<c t="b"><v>`)
			if t {
				b.WriteString("1")
			} else {
				b.WriteString("0")
			}
			b.WriteString("</v></c>")
		case int64, int32, int, uint64, float64, float32:
			fmt.Fprintf(&b, `<c><v>%v</v></c>`, t)
		default:
			text := cellText(t, "")
			if r := []rune(text); len(r) > 32767 {
				text = string(r[:32767]) // Excel's cell limit
			}
			b.WriteString(`<c t="inlineStr"><is><t xml:space="preserve">`)
			if err := xml.EscapeText(&b, []byte(text)); err != nil {
				return err
			}
			b.WriteString("</t></is></c>")
		}
	}
	b.WriteString("</row>")
	_, err := io.WriteString(s.sheet, b.String())
	return err
}

func (s *xlsxSink) close() error {
	if _, err := io.WriteString(s.sheet, `</sheetData></worksheet>`); err != nil {
		return err
	}
	return s.zip.Close()
}
