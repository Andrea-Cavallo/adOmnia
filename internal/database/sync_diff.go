package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"hash/fnv"
	"slices"
	"strings"
)

// Data side of Database Sync: the target rows are indexed as key → hash of the
// other columns, then the source is streamed and compared row by row. Matching
// by key in a map (not a merge of two ORDER BY streams) keeps the result right
// even when the two servers sort text differently.
// ponytail: target index held in memory, capped at maxSyncIndexRows; a chunked
// key-range diff is the upgrade path for bigger tables.
const maxSyncIndexRows = 2_000_000

type targetRow struct {
	hash uint64
	key  map[string]any
}

// syncOp receives each difference; nil while planning.
type syncOp func(rowChange) error

func syncColumns(src, dst tableInfo) []string {
	var cols []string
	for _, c := range src.Columns {
		if _, ok := dst.column(c.Name); ok {
			cols = append(cols, c.Name)
		}
	}
	return cols
}

// selectRows streams key and value columns of a table.
func selectRows(ctx context.Context, db *sql.DB, driver, schema, table string, cols []string, each func(vals map[string]any) error) error {
	quoted := make([]string, len(cols))
	for i, c := range cols {
		quoted[i] = quoteSQLIdent(driver, c)
	}
	rows, err := db.QueryContext(ctx, "SELECT "+strings.Join(quoted, ", ")+" FROM "+qualifiedTable(driver, schema, table)) // NOSONAR nosemgrep: go.lang.security.audit.database.string-formatted-query.string-formatted-query -- identifiers quoted from the catalog
	if err != nil {
		return err
	}
	defer rows.Close()
	types, err := rows.ColumnTypes()
	if err != nil {
		return err
	}
	_, meta := describeColumns(types)
	raw := make([]any, len(cols))
	ptrs := make([]any, len(cols))
	for i := range raw {
		ptrs[i] = &raw[i]
	}
	for rows.Next() {
		if err := rows.Scan(ptrs...); err != nil {
			return err
		}
		vals := make(map[string]any, len(cols))
		for i, c := range cols {
			vals[c] = jsonValue(raw[i], &meta[i])
		}
		if err := each(vals); err != nil {
			return err
		}
	}
	return rows.Err()
}

func valueText(v any) string {
	if v == nil {
		return "\x01NULL"
	}
	return fmt.Sprint(v)
}

func keyText(keys []string, vals map[string]any) string {
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = valueText(vals[k])
	}
	return strings.Join(parts, "\x00")
}

func displayKey(keys []string, vals map[string]any) string {
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = k + "=" + fmt.Sprint(vals[k])
	}
	return strings.Join(parts, ", ")
}

func rowHash(cols, keys []string, vals map[string]any) uint64 {
	h := fnv.New64a()
	for _, c := range cols {
		if slices.Contains(keys, c) {
			continue
		}
		_, _ = h.Write([]byte(valueText(vals[c]))) // hash.Hash never fails
		_, _ = h.Write([]byte{0})
	}
	return h.Sum64()
}

// diffTable counts (and, with emit, applies) the differences of one table.
// added are columns the plan's DDL will create: absent from the target yet, NULL once added.
func diffTable(ctx context.Context, s *syncSides, src, dst tableInfo, added []tableColumn, tp *syncTablePlan, emit syncOp, progress func(int64)) error {
	existing := syncColumns(src, dst)
	cols := slices.Clone(existing)
	for _, c := range added {
		cols = append(cols, c.Name)
	}
	keys := src.PrimaryKey
	if len(keys) == 0 || !slices.Equal(keys, dst.PrimaryKey) {
		n, err := countRows(ctx, s.dst, s.driver, s.dstSchema, dst.Table)
		if err != nil {
			return err
		}
		if n > 0 {
			tp.Conflict = "rows cannot be matched: the table needs the same primary key on both sides (or an empty target)"
			return nil
		}
		return copyAll(ctx, s, src.Table, cols, tp, emit, progress)
	}
	index := map[string]targetRow{}
	err := selectRows(ctx, s.dst, s.driver, s.dstSchema, dst.Table, existing, func(vals map[string]any) error {
		if len(index) >= maxSyncIndexRows {
			return fmt.Errorf("the target table has more than %d rows: sync it by schema tools or in parts", maxSyncIndexRows)
		}
		key := map[string]any{}
		for _, k := range keys {
			key[k] = vals[k]
		}
		index[keyText(keys, vals)] = targetRow{hash: rowHash(cols, keys, vals), key: key}
		return nil
	})
	if err != nil {
		return err
	}
	var seen int64
	err = selectRows(ctx, s.src, s.driver, s.srcSchema, src.Table, cols, func(vals map[string]any) error {
		seen++
		if seen%1000 == 0 {
			progress(seen)
		}
		k := keyText(keys, vals)
		row, ok := index[k]
		if !ok {
			tp.Inserts++
			return emitOp(emit, rowChange{Op: "insert", Values: vals})
		}
		delete(index, k)
		if row.hash == rowHash(cols, keys, vals) {
			tp.Unchanged++
			return nil
		}
		tp.Updates++
		rest := map[string]any{}
		for _, c := range cols {
			if !slices.Contains(keys, c) {
				rest[c] = vals[c]
			}
		}
		if emit == nil && len(tp.Updated) < maxSyncSamples {
			tp.Updated = append(tp.Updated, rowSample{Key: displayKey(keys, vals), Changes: changedColumns(ctx, s, dst, existing, cols, row.key, vals)})
		}
		return emitOp(emit, rowChange{Op: "update", Key: row.key, Values: rest})
	})
	if err != nil {
		return err
	}
	progress(seen)
	for _, row := range index {
		if !s.deleteMissing {
			tp.Extra++
			continue
		}
		tp.Deletes++
		if emit == nil && len(tp.Deleted) < maxSyncSamples {
			tp.Deleted = append(tp.Deleted, rowSample{Key: displayKey(keys, row.key)})
		}
		if err := emitOp(emit, rowChange{Op: "delete", Key: row.key}); err != nil {
			return err
		}
	}
	if tp.Extra > 0 {
		tp.Warnings = append(tp.Warnings, fmt.Sprintf("%d target rows are not in the source and are kept (turn on delete to remove them)", tp.Extra))
	}
	return nil
}

func emitOp(emit syncOp, ch rowChange) error {
	if emit == nil {
		return nil
	}
	return emit(ch)
}

// copyAll inserts every source row into an empty target table.
func copyAll(ctx context.Context, s *syncSides, table string, cols []string, tp *syncTablePlan, emit syncOp, progress func(int64)) error {
	if emit == nil {
		n, err := countRows(ctx, s.src, s.driver, s.srcSchema, table)
		tp.Inserts = n
		return err
	}
	return selectRows(ctx, s.src, s.driver, s.srcSchema, table, cols, func(vals map[string]any) error {
		tp.Inserts++
		if tp.Inserts%1000 == 0 {
			progress(tp.Inserts)
		}
		return emit(rowChange{Op: "insert", Values: vals})
	})
}

// changedColumns reads the target row of a sample update to show what is overwritten.
func changedColumns(ctx context.Context, s *syncSides, dst tableInfo, existing, cols []string, key, src map[string]any) []string {
	var where []string
	var args []any
	for _, k := range dst.PrimaryKey {
		col, _ := dst.column(k)
		v, err := sqlValue(s.driver, col, key[k])
		if err != nil {
			return nil
		}
		args = append(args, v)
		where = append(where, quoteSQLIdent(s.driver, k)+" = "+bind(s.driver, col, len(args)))
	}
	var old map[string]any
	quoted := make([]string, len(existing))
	for i, c := range existing {
		quoted[i] = quoteSQLIdent(s.driver, c)
	}
	rows, err := s.dst.QueryContext(ctx, "SELECT "+strings.Join(quoted, ", ")+" FROM "+qualifiedTable(s.driver, s.dstSchema, dst.Table)+" WHERE "+strings.Join(where, " AND "), args...) // NOSONAR -- identifiers from the catalog, values bound
	if err != nil {
		return nil
	}
	_, _, list, _, err := scanRows(rows, 1)
	_ = rows.Close() // read-only handle, already drained
	if err != nil || len(list) == 0 {
		return nil
	}
	old = list[0]
	var out []string
	for _, c := range cols {
		if valueText(old[c]) != valueText(src[c]) && !slices.Contains(dst.PrimaryKey, c) {
			out = append(out, fmt.Sprintf("%s: %s → %s", c, shownValue(old[c]), shownValue(src[c])))
		}
	}
	return out
}

// applier writes the differences of one table in batches. A failed batch is
// retried row by row so one bad row does not block the rest; in atomic mode the
// whole table is one transaction and any error rolls it back.
type applier struct {
	ctx      context.Context
	s        *syncSides
	info     tableInfo
	res      *syncTableResult
	progress func(int64)
	batch    []rowChange
	tx       *sql.Tx
	done     int64
}

func (a *applier) run(src, dst tableInfo) error {
	if a.s.atomic {
		tx, err := a.s.dst.BeginTx(a.ctx, nil)
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback() }()
		a.tx = tx
	}
	var tp syncTablePlan
	err := diffTable(a.ctx, a.s, src, dst, nil, &tp, a.add, func(int64) {})
	if err == nil {
		err = a.flush()
	}
	if tp.Conflict != "" {
		return errors.New(tp.Conflict)
	}
	if a.tx != nil {
		if err == nil {
			err = a.tx.Commit()
		}
		if err != nil {
			a.res.Inserted, a.res.Updated, a.res.Deleted = 0, 0, 0
			return fmt.Errorf("rolled back: %w", err)
		}
	}
	return err
}

func (a *applier) add(ch rowChange) error {
	a.batch = append(a.batch, ch)
	if len(a.batch) >= a.s.batchSize {
		return a.flush()
	}
	return nil
}

func (a *applier) flush() error {
	if len(a.batch) == 0 {
		return nil
	}
	batch := a.batch
	a.batch = nil
	defer func() { a.done += int64(len(batch)); a.progress(a.done) }()
	if a.tx != nil {
		for _, ch := range batch {
			if err := execChange(a.ctx, a.tx, a.s.driver, a.info, ch); err != nil {
				return fmt.Errorf("%s %s: %s", ch.Op, displayKey(a.info.PrimaryKey, keyOf(ch)), safeDatabaseError(err))
			}
			a.count(ch.Op)
		}
		return nil
	}
	err := inTx(a.ctx, a.s.dst, func(tx *sql.Tx) error {
		for _, ch := range batch {
			if err := execChange(a.ctx, tx, a.s.driver, a.info, ch); err != nil {
				return err
			}
		}
		return nil
	})
	if err == nil {
		for _, ch := range batch {
			a.count(ch.Op)
		}
		return nil
	}
	if a.ctx.Err() != nil {
		return a.ctx.Err()
	}
	for _, ch := range batch {
		err := inTx(a.ctx, a.s.dst, func(tx *sql.Tx) error { return execChange(a.ctx, tx, a.s.driver, a.info, ch) })
		if a.ctx.Err() != nil {
			return a.ctx.Err()
		}
		if err != nil {
			a.res.Failed++
			if len(a.res.Errors) < maxReportedFailures {
				a.res.Errors = append(a.res.Errors, rowFailure{Reason: ch.Op + " " + displayKey(a.info.PrimaryKey, keyOf(ch)) + ": " + safeDatabaseError(err)})
			}
			continue
		}
		a.count(ch.Op)
	}
	return nil
}

func keyOf(ch rowChange) map[string]any {
	if ch.Key != nil {
		return ch.Key
	}
	return ch.Values
}

func (a *applier) count(op string) {
	switch op {
	case "insert":
		a.res.Inserted++
	case "update":
		a.res.Updated++
	case "delete":
		a.res.Deleted++
	}
}

func shownValue(v any) string {
	if v == nil {
		return "NULL"
	}
	return clip(fmt.Sprint(v), 40)
}
