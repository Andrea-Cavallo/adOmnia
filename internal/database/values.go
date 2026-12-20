package database

import (
	"database/sql"
	"encoding/hex"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// columnMeta is the native description of one SQL result column.
type columnMeta struct {
	Name      string `json:"name"`
	Type      string `json:"type,omitempty"`
	Nullable  *bool  `json:"nullable,omitempty"`
	Precision *int64 `json:"precision,omitempty"`
	Scale     *int64 `json:"scale,omitempty"`
	// Binary: values are hex strings prefixed with \x (the PostgreSQL bytea form).
	Binary bool `json:"binary,omitempty"`
}

// maxSafeJSONInt is the largest integer a JavaScript number holds exactly (2^53-1).
const maxSafeJSONInt = 1<<53 - 1

// scanRows reads a result set without losing information on the way to JSON:
// NULL stays null, big integers and NaN/Infinity become strings, timestamps keep
// nanoseconds, binary data is hex, and duplicate column names (a.id, b.id) get
// a numeric suffix instead of overwriting each other. maxRows 0 means no cap;
// truncated reports that rows were left unread.
type rowBatch func([]string, []columnMeta, []map[string]any) error

func scanRows(rows *sql.Rows, maxRows int) ([]string, []columnMeta, []map[string]any, bool, error) {
	return scanRowBatches(rows, maxRows, nil)
}

func scanRowBatches(rows *sql.Rows, maxRows int, emit rowBatch) (cols []string, meta []columnMeta, out []map[string]any, truncated bool, err error) {
	types, err := rows.ColumnTypes()
	if err != nil {
		return nil, nil, nil, false, err
	}
	cols, meta = describeColumns(types)
	out = make([]map[string]any, 0)
	values := make([]any, len(cols))
	ptrs := make([]any, len(cols))
	for i := range values {
		ptrs[i] = &values[i]
	}
	for count := 0; rows.Next(); count++ {
		if maxRows > 0 && count == maxRows {
			return cols, meta, out, true, nil
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, nil, nil, false, err
		}
		row := make(map[string]any, len(cols))
		for i, col := range cols {
			row[col] = jsonValue(values[i], &meta[i])
		}
		out = append(out, row)
		if emit != nil && len(out) == 64 {
			if err := emit(cols, meta, out); err != nil {
				return nil, nil, nil, false, err
			}
			out = make([]map[string]any, 0, 64)
		}
	}
	return cols, meta, out, false, rows.Err()
}

func describeColumns(types []*sql.ColumnType) ([]string, []columnMeta) {
	cols := make([]string, len(types))
	meta := make([]columnMeta, len(types))
	used := map[string]bool{}
	for i, t := range types {
		name := t.Name()
		for n := 2; used[name]; n++ {
			name = t.Name() + "_" + strconv.Itoa(n)
		}
		used[name] = true
		cols[i] = name
		m := columnMeta{Name: name, Type: t.DatabaseTypeName(), Binary: isBinaryType(t.DatabaseTypeName())}
		if nullable, ok := t.Nullable(); ok {
			m.Nullable = &nullable
		}
		if precision, scale, ok := t.DecimalSize(); ok {
			m.Precision, m.Scale = &precision, &scale
		}
		meta[i] = m
	}
	return cols, meta
}

func isBinaryType(name string) bool {
	switch strings.ToUpper(name) {
	case "BYTEA", "BLOB", "TINYBLOB", "MEDIUMBLOB", "LONGBLOB", "BINARY", "VARBINARY", "RAW", "LONG RAW", "LONGRAW", "IMAGE":
		return true
	}
	return false
}

func jsonValue(value any, meta *columnMeta) any {
	switch v := value.(type) {
	case []byte:
		if meta.Type == "UNIQUEIDENTIFIER" {
			if guid, ok := sqlServerGUID(v); ok {
				return guid
			}
		}
		// SQLite reports no type for expression columns: invalid UTF-8 is binary too.
		if meta.Binary || !utf8.Valid(v) {
			meta.Binary = true
			return `\x` + hex.EncodeToString(v)
		}
		return string(v)
	case time.Time:
		return v.Format(time.RFC3339Nano)
	case int64:
		if v > maxSafeJSONInt || v < -maxSafeJSONInt {
			return strconv.FormatInt(v, 10)
		}
	case uint64:
		if v > maxSafeJSONInt {
			return strconv.FormatUint(v, 10)
		}
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return strconv.FormatFloat(v, 'g', -1, 64) // JSON has no NaN/Infinity
		}
	case float32:
		if f := float64(v); math.IsNaN(f) || math.IsInf(f, 0) {
			return strconv.FormatFloat(f, 'g', -1, 32)
		}
	}
	return value
}
