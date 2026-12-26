// Package fluidlog is the native (FluidUI) Log Viewer: the first adOmnia module
// drawn on the GPU without a WebView (issue #421). It reuses internal/logindex
// for indexing and querying, so the WebView Log Inspector and this window read
// the same engine and never disagree on what a file contains.
//
// The package does not import pkg/application: opening the window is the job of
// internal/nativewindow, which keeps this code buildable and testable anywhere.
package fluidlog

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/logindex"
)

const (
	// pageSize is how many matches one logindex query returns.
	pageSize = 2000
	// maxRows caps what one window holds in memory; the status bar says so.
	maxRows = 100_000
	// queryBudgetMs keeps one scan short so a filter change is felt at once.
	queryBudgetMs = 120
	// indexingPoll is how long to wait for the indexer before asking again.
	indexingPoll = 150 * time.Millisecond
)

// Filter narrows the records shown. Zero value shows everything.
type Filter struct {
	Text  string
	Level string // "" means every level
}

// Row is one record as the list draws it.
type Row struct {
	Key   string
	Time  string
	Level string
	Text  string
}

// Progress is what the loader reports after each page.
type Progress struct {
	Rows      []Row
	Records   int64
	Indexing  bool
	Truncated bool
	Done      bool
	Err       error
}

// Source is the part of logindex the loader needs, so tests can fake it.
type Source interface {
	Query(q logindex.Query) logindex.QueryResult
}

// Load walks the index with filter and calls report after every page, on the
// calling goroutine. It returns when the index is exhausted, the row cap is
// reached or ctx is cancelled (then it reports nothing more).
func Load(ctx context.Context, source Source, filter Filter, report func(Progress)) {
	if source == nil || report == nil {
		return
	}
	rows := make([]Row, 0, pageSize)
	var cursor int64
	for ctx.Err() == nil {
		result := source.Query(buildQuery(filter, cursor))
		if result.Error != "" {
			report(Progress{Rows: rows, Records: result.Records, Done: true, Err: errors.New(result.Error)})
			return
		}
		rows = appendRows(rows, result.Entries)
		truncated := len(rows) >= maxRows
		if truncated {
			rows = rows[:maxRows]
		}
		done := truncated || (result.Exhausted && !result.Indexing)
		report(Progress{Rows: rows, Records: result.Records, Indexing: result.Indexing, Truncated: truncated, Done: done})
		if done {
			return
		}
		if result.NextFrom >= 0 {
			cursor = result.NextFrom
		}
		if result.Scanned == 0 && !waitForIndexer(ctx) {
			return
		}
	}
}

// waitForIndexer pauses while the indexer catches up; false when cancelled.
func waitForIndexer(ctx context.Context) bool {
	timer := time.NewTimer(indexingPoll)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func buildQuery(filter Filter, from int64) logindex.Query {
	query := logindex.Query{From: from, Limit: pageSize, Text: filter.Text, BudgetMs: queryBudgetMs}
	if filter.Level != "" {
		query.Levels = []string{filter.Level}
	}
	return query
}

func appendRows(rows []Row, entries []logindex.Entry) []Row {
	for _, entry := range entries {
		rows = append(rows, toRow(entry))
	}
	return rows
}

func toRow(entry logindex.Entry) Row {
	return Row{Key: formatKey(entry.Index), Time: formatTime(entry.TS), Level: entry.Level, Text: entry.Text}
}

const timeLayout = "2006-01-02 15:04:05.000"

func formatTime(unixMillis int64) string {
	if unixMillis < 0 {
		return ""
	}
	return time.UnixMilli(unixMillis).Format(timeLayout)
}

func formatKey(index int64) string {
	return "r" + strconv.FormatInt(index, 10)
}
