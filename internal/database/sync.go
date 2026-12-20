package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
)

// Database Sync (§6): one-way copy of structure and/or data from a source to a
// target connection of the same engine. /database/sync/plan compares both sides
// and returns what would change (with samples of overwritten and deleted rows);
// /database/sync/run recomputes the same diff and applies it in batches,
// streaming progress, after the user confirmed the plan.
// Cross-engine migration needs explicit type mapping and is a later phase.

type syncRequest struct {
	Source       dbQueryRequest `json:"source"`
	Target       dbQueryRequest `json:"target"`
	SourceSchema string         `json:"sourceSchema"`
	TargetSchema string         `json:"targetSchema"`
	// Tables to sync; empty means every base table of the source schema.
	Tables []string `json:"tables"`
	// Mode: structure, data or both (default).
	Mode string `json:"mode"`
	// DeleteMissing deletes target rows whose key is not in the source.
	DeleteMissing bool `json:"deleteMissing"`
	// Atomic applies the data of each table in one transaction (all or nothing per table).
	Atomic    bool `json:"atomic"`
	BatchSize int  `json:"batchSize"`
	// Confirm is the explicit approval of the reviewed plan (run only).
	Confirm bool `json:"confirm"`
}

type rowSample struct {
	Key     string   `json:"key"`
	Changes []string `json:"changes,omitempty"` // column: old → new
}

type syncTablePlan struct {
	Table      string   `json:"table"`
	Action     string   `json:"action"` // create | update | same | skip
	Statements []string `json:"statements"`
	Inserts    int64    `json:"inserts"`
	Updates    int64    `json:"updates"`
	Deletes    int64    `json:"deletes"`
	// Extra target rows not in the source, kept because DeleteMissing is off.
	Extra     int64       `json:"extra"`
	Unchanged int64       `json:"unchanged"`
	Updated   []rowSample `json:"updatedSample"`
	Deleted   []rowSample `json:"deletedSample"`
	Warnings  []string    `json:"warnings"`
	// Conflict blocks the data sync of this table (no key, missing table…).
	Conflict string `json:"conflict,omitempty"`
}

type syncPlan struct {
	Driver   string          `json:"driver"`
	Tables   []syncTablePlan `json:"tables"`
	Inserts  int64           `json:"inserts"`
	Updates  int64           `json:"updates"`
	Deletes  int64           `json:"deletes"`
	DDL      int             `json:"ddl"`
	Warnings []string        `json:"warnings"`
}

type syncTableResult struct {
	Table    string       `json:"table"`
	Inserted int64        `json:"inserted"`
	Updated  int64        `json:"updated"`
	Deleted  int64        `json:"deleted"`
	Failed   int64        `json:"failed"`
	Errors   []rowFailure `json:"errors"`
	Error    string       `json:"error,omitempty"`
}

type syncSummary struct {
	Tables     []syncTableResult `json:"tables"`
	DurationMS int64             `json:"durationMs"`
}

type syncProgress struct {
	Table string `json:"table"`
	Phase string `json:"phase"` // structure | compare | apply
	Rows  int64  `json:"rows"`
	Index int    `json:"index"`
	Total int    `json:"total"`
}

const maxSyncSamples = 10

// syncSides opens both connections and checks they are a compatible pair.
type syncSides struct {
	src, dst        *sql.DB
	driver          string
	srcSchema       string
	dstSchema       string
	tables          []string
	cleanup         func()
	structure, rows bool
	deleteMissing   bool
	atomic          bool
	batchSize       int
}

func openSync(ctx context.Context, req *syncRequest) (*syncSides, int, error) {
	mode := req.Mode
	if mode == "" {
		mode = "both"
	}
	if !slices.Contains([]string{"structure", "data", "both"}, mode) {
		return nil, http.StatusBadRequest, errors.New("mode must be structure, data or both")
	}
	src, srcDriver, closeSrc, status, err := openSQL(ctx, &req.Source)
	if err != nil {
		return nil, status, fmt.Errorf("source: %w", err)
	}
	dst, dstDriver, closeDst, status, err := openSQL(ctx, &req.Target)
	if err != nil {
		closeSrc()
		return nil, status, fmt.Errorf("target: %w", err)
	}
	s := &syncSides{src: src, dst: dst, driver: srcDriver, cleanup: func() { closeDst(); closeSrc() },
		srcSchema: strings.TrimSpace(req.SourceSchema), dstSchema: strings.TrimSpace(req.TargetSchema),
		structure: mode != "data", rows: mode != "structure", deleteMissing: req.DeleteMissing, atomic: req.Atomic, batchSize: req.BatchSize}
	if s.batchSize <= 0 || s.batchSize > 5000 {
		s.batchSize = 500
	}
	fail := func(status int, msg string) (*syncSides, int, error) {
		s.cleanup()
		return nil, status, errors.New(msg)
	}
	if srcDriver != dstDriver {
		return fail(http.StatusBadRequest, "sync works between databases of the same engine ("+srcDriver+" → "+dstDriver+"): export and import to move data across engines")
	}
	if req.Source.ConnectionID != "" && req.Source.ConnectionID == req.Target.ConnectionID && s.srcSchema == s.dstSchema {
		return fail(http.StatusBadRequest, "source and target are the same database: choose another target or schema")
	}
	s.tables = req.Tables
	if len(s.tables) == 0 {
		if s.tables, err = listTables(ctx, src, srcDriver, s.srcSchema); err != nil {
			return fail(http.StatusBadRequest, "source: "+safeDatabaseError(err))
		}
	}
	if len(s.tables) == 0 {
		return fail(http.StatusBadRequest, "the source has no tables to sync")
	}
	return s, 0, nil
}

func databaseSyncPlanHandler(w http.ResponseWriter, r *http.Request) {
	var req syncRequest
	if !decodePost(w, r, &req) {
		return
	}
	s, status, err := openSync(r.Context(), &req)
	if err != nil {
		http.Error(w, err.Error(), status)
		return
	}
	defer s.cleanup()
	stream := newJobStream(w)
	plan := syncPlan{Driver: s.driver, Tables: []syncTablePlan{}, Warnings: []string{}}
	if s.structure && !ddlDrivers[s.driver] {
		plan.Warnings = append(plan.Warnings, "Structure differences are reported but no DDL is generated for "+s.driver+": create or alter those tables by hand.")
	}
	for i, table := range s.tables {
		stream.progress(syncProgress{Table: table, Phase: "compare", Index: i + 1, Total: len(s.tables)}, true)
		tp, err := planTable(r.Context(), s, table, func(n int64) {
			stream.progress(syncProgress{Table: table, Phase: "compare", Rows: n, Index: i + 1, Total: len(s.tables)}, false)
		})
		if err != nil {
			stream.fail(err)
			return
		}
		plan.Tables = append(plan.Tables, tp)
		plan.Inserts += tp.Inserts
		plan.Updates += tp.Updates
		plan.Deletes += tp.Deletes
		plan.DDL += len(tp.Statements)
	}
	stream.done(plan)
}

// planTable compares one table. A context error is returned; table problems become a Conflict.
func planTable(ctx context.Context, s *syncSides, table string, progress func(int64)) (syncTablePlan, error) {
	tp := syncTablePlan{Table: table, Action: "same", Statements: []string{}, Warnings: []string{}, Updated: []rowSample{}, Deleted: []rowSample{}}
	src, err := loadTableInfo(ctx, s.src, s.driver, s.srcSchema, table)
	if err != nil {
		tp.Action, tp.Conflict = "skip", "source: "+safeDatabaseError(err)
		return tp, ctx.Err()
	}
	dst, exists, err := tableExists(ctx, s.dst, s.driver, s.dstSchema, table)
	if err != nil {
		tp.Action, tp.Conflict = "skip", "target: "+safeDatabaseError(err)
		return tp, ctx.Err()
	}
	if !exists {
		if !s.structure || !ddlDrivers[s.driver] {
			tp.Action, tp.Conflict = "skip", "the table does not exist in the target"
			return tp, nil
		}
		ddl, notes := createTableDDL(s.driver, s.dstSchema, table, src)
		tp.Action, tp.Statements, tp.Warnings = "create", []string{ddl}, append(tp.Warnings, notes...)
		if s.rows {
			tp.Inserts, err = countRows(ctx, s.src, s.driver, s.srcSchema, table)
		}
		return tp, err
	}
	var added []tableColumn
	if s.structure {
		added = compareStructure(s.driver, &tp, src, dst, s.dstSchema, true)
	}
	if s.rows {
		if err := diffTable(ctx, s, src, dst, added, &tp, nil, progress); err != nil {
			return tp, err
		}
	}
	if len(tp.Statements) > 0 || tp.Inserts+tp.Updates+tp.Deletes > 0 {
		tp.Action = "update"
	}
	return tp, nil
}

func countRows(ctx context.Context, db *sql.DB, driver, schema, table string) (int64, error) {
	var n int64
	err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+qualifiedTable(driver, schema, table)).Scan(&n) // NOSONAR nosemgrep: go.lang.security.audit.database.string-formatted-query.string-formatted-query -- identifier quoted from the catalog
	return n, err
}

func databaseSyncRunHandler(w http.ResponseWriter, r *http.Request) {
	var req syncRequest
	if !decodePost(w, r, &req) {
		return
	}
	if !req.Confirm {
		http.Error(w, "review the sync plan and confirm it before running", http.StatusConflict)
		return
	}
	req.Target.Confirm = true // the reviewed plan is the Safe Mode confirmation
	if status, err := writePolicy(req.Target); err != nil {
		http.Error(w, "target: "+err.Error(), status)
		return
	}
	s, status, err := openSync(r.Context(), &req)
	if err != nil {
		http.Error(w, err.Error(), status)
		return
	}
	defer s.cleanup()
	stream := newJobStream(w)
	start := time.Now()
	sum := syncSummary{Tables: []syncTableResult{}}
	var written int64
	for i, table := range s.tables {
		res := syncTable(r.Context(), s, table, func(phase string, n int64) {
			stream.progress(syncProgress{Table: table, Phase: phase, Rows: n, Index: i + 1, Total: len(s.tables)}, phase != "apply")
		})
		sum.Tables = append(sum.Tables, res)
		written += res.Inserted + res.Updated + res.Deleted
		if r.Context().Err() != nil {
			break
		}
	}
	sum.DurationMS = time.Since(start).Milliseconds()
	audit := req.Target
	audit.Query = fmt.Sprintf("-- sync %d tables from %s", len(s.tables), sourceLabel(req.Source))
	recordOperation("sync", audit, dbQueryResponse{RowsAffected: written}, r.Context().Err(), time.Since(start))
	if err := r.Context().Err(); err != nil {
		stream.fail(err)
		return
	}
	stream.done(sum)
}

func sourceLabel(req dbQueryRequest) string {
	if req.ConnectionID != "" {
		return "connection " + req.ConnectionID
	}
	return req.Connection.Driver
}

// syncTable applies structure then data for one table; errors stay in the result.
func syncTable(ctx context.Context, s *syncSides, table string, progress func(string, int64)) syncTableResult {
	res := syncTableResult{Table: table, Errors: []rowFailure{}}
	progress("structure", 0)
	tp, err := planTable(ctx, s, table, func(int64) {})
	if err != nil {
		res.Error = safeDatabaseError(err)
		return res
	}
	if s.structure {
		if err := runDDL(ctx, s.dst, s.driver, tp.Statements); err != nil {
			res.Error = err.Error()
			return res
		}
	}
	if !s.rows || tp.Conflict != "" {
		res.Error = tp.Conflict
		return res
	}
	src, err := loadTableInfo(ctx, s.src, s.driver, s.srcSchema, table)
	if err == nil {
		var dst tableInfo
		if dst, err = loadTableInfo(ctx, s.dst, s.driver, s.dstSchema, table); err == nil {
			ap := &applier{ctx: ctx, s: s, info: dst, res: &res, progress: func(n int64) { progress("apply", n) }}
			err = ap.run(src, dst)
		}
	}
	if err != nil {
		res.Error = safeDatabaseError(err)
	}
	return res
}
