package database

import (
	"bytes"
	jsonv1 "encoding/json"
	"fmt"
	"slices"
	"strconv"
)

// esDecode keeps numbers exact: integers past 2^53 (counts, long fields) become strings.
func esDecode(data []byte) (any, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, nil
	}
	dec := jsonv1.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var out any
	if err := dec.Decode(&out); err != nil {
		return nil, fmt.Errorf("Elasticsearch returned invalid JSON: %w", err)
	}
	return esNumbers(out), nil
}

func esNumbers(v any) any {
	switch t := v.(type) {
	case map[string]any:
		for k, item := range t {
			t[k] = esNumbers(item)
		}
	case []any:
		for i, item := range t {
			t[i] = esNumbers(item)
		}
	case jsonv1.Number:
		if i, err := t.Int64(); err == nil {
			return jsonValue(i, &columnMeta{})
		}
		if f, err := t.Float64(); err == nil {
			return f
		}
		return t.String()
	}
	return v
}

func esObject(v any) map[string]any { m, _ := v.(map[string]any); return m }

func esInt(v any) int64 {
	switch t := v.(type) {
	case int64:
		return t
	case float64:
		return int64(t)
	case string:
		n, _ := strconv.ParseInt(t, 10, 64)
		return n
	}
	return 0
}

// esShape turns an Elasticsearch answer into grid rows: hits for searches,
// buckets/values for aggregations, one row per item for _bulk (with the partial
// failures counted), and the raw object for everything else.
func esShape(data []byte, status int, resp *dbQueryResponse) error {
	decoded, err := esDecode(data)
	if err != nil {
		return err
	}
	switch v := decoded.(type) {
	case nil:
		resp.Rows = []map[string]any{{"status": int64(status)}} // HEAD answers with a status only
	case []any: // _cat/...?format=json
		for _, item := range v {
			if row := esObject(item); row != nil {
				resp.Rows = append(resp.Rows, row)
			}
		}
	case map[string]any:
		esShapeObject(v, resp)
	}
	if resp.Rows == nil {
		resp.Rows = []map[string]any{}
	}
	resp.Columns = esColumns(resp.Rows)
	return nil
}

func esShapeObject(obj map[string]any, resp *dbQueryResponse) {
	hits := esObject(obj["hits"])
	if aggs := esObject(obj["aggregations"]); aggs != nil && (hits == nil || len(hitList(hits)) == 0) {
		resp.Rows = esAggregationRows(aggs)
		return
	}
	if hits != nil {
		list := hitList(hits)
		for _, item := range list {
			resp.Rows = append(resp.Rows, esHitRow(esObject(item)))
		}
		total := hits["total"]
		if t := esObject(total); t != nil {
			total = t["value"]
		}
		resp.Limited = esInt(total) > int64(len(list))
		return
	}
	if items, ok := obj["items"].([]any); ok { // _bulk
		esBulkRows(obj, items, resp)
		return
	}
	if count, ok := obj["count"]; ok && len(obj) <= 2 { // _count: {count, _shards}
		resp.Rows = []map[string]any{{"count": count}}
		return
	}
	switch obj["result"] {
	case "created", "updated", "deleted":
		resp.RowsAffected = 1
	}
	if _, ok := obj["deleted"]; ok { // _delete_by_query / _update_by_query
		resp.RowsAffected = esInt(obj["deleted"]) + esInt(obj["updated"])
		if failures, _ := obj["failures"].([]any); len(failures) > 0 {
			resp.Warning = fmt.Sprintf("%d documents failed (version conflicts or rejections); the others were changed.", len(failures))
		}
	}
	resp.Rows = []map[string]any{obj}
}

func hitList(hits map[string]any) []any { list, _ := hits["hits"].([]any); return list }

// esHitRow flattens one hit: metadata first, then the _source fields.
func esHitRow(hit map[string]any) map[string]any {
	row := map[string]any{}
	for _, key := range []string{"_index", "_id", "_score", "_version", "_seq_no", "_primary_term"} {
		if v, ok := hit[key]; ok {
			row[key] = v
		}
	}
	for key, v := range esObject(hit["_source"]) {
		if _, taken := row[key]; !taken {
			row[key] = v
		}
	}
	if fields := esObject(hit["fields"]); fields != nil {
		row["fields"] = fields
	}
	if hl := esObject(hit["highlight"]); hl != nil {
		row["highlight"] = hl
	}
	return row
}

func esAggregationRows(aggs map[string]any) []map[string]any {
	names := make([]string, 0, len(aggs))
	for name := range aggs {
		names = append(names, name)
	}
	slices.Sort(names)
	rows := []map[string]any{}
	for _, name := range names {
		agg := esObject(aggs[name])
		buckets, isBucket := agg["buckets"].([]any)
		if !isBucket {
			row := map[string]any{"aggregation": name}
			for k, v := range agg {
				row[k] = v
			}
			rows = append(rows, row)
			continue
		}
		for _, b := range buckets {
			row := map[string]any{"aggregation": name}
			for k, v := range esObject(b) {
				row[k] = v
			}
			rows = append(rows, row)
		}
	}
	return rows
}

func esBulkRows(obj map[string]any, items []any, resp *dbQueryResponse) {
	failed := 0
	for _, item := range items {
		for action, raw := range esObject(item) { // one key: index | create | update | delete
			result := esObject(raw)
			row := map[string]any{"action": action, "_index": result["_index"], "_id": result["_id"], "status": result["status"], "result": result["result"]}
			if e := esObject(result["error"]); e != nil {
				failed++
				row["error"] = fmt.Sprint(e["type"], ": ", e["reason"])
			}
			resp.Rows = append(resp.Rows, row)
		}
	}
	resp.RowsAffected = int64(len(items) - failed)
	if errorsFlag, _ := obj["errors"].(bool); errorsFlag || failed > 0 {
		resp.Warning = fmt.Sprintf("%d of %d bulk operations failed and were not applied; the other %d succeeded (bulk is not atomic).", failed, len(items), len(items)-failed)
	}
}

// esColumns: metadata columns first, the rest in alphabetical order (stable across runs).
func esColumns(rows []map[string]any) []string {
	first := []string{"aggregation", "action", "_index", "_id", "_score", "_version", "_seq_no", "_primary_term", "status", "result", "error"}
	rest := columnsFromRows(rows)
	slices.Sort(rest)
	cols := []string{}
	for _, c := range first {
		if slices.Contains(rest, c) {
			cols = append(cols, c)
		}
	}
	for _, c := range rest {
		if !slices.Contains(first, c) {
			cols = append(cols, c)
		}
	}
	return cols
}
