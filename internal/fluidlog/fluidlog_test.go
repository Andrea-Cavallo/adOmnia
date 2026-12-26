package fluidlog

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/fluidui"

	"github.com/Andrea-Cavallo/adOmnia/internal/logindex"
)

// pagedSource serves fixed pages, then reports the index exhausted.
type pagedSource struct {
	mu      sync.Mutex
	pages   []logindex.QueryResult
	queries []logindex.Query
}

func (s *pagedSource) Query(q logindex.Query) logindex.QueryResult {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.queries = append(s.queries, q)
	if len(s.pages) == 0 {
		return logindex.QueryResult{Exhausted: true, NextFrom: q.From}
	}
	page := s.pages[0]
	s.pages = s.pages[1:]
	return page
}

func entries(from, count int) []logindex.Entry {
	out := make([]logindex.Entry, count)
	for i := range out {
		out[i] = logindex.Entry{Index: int64(from + i), TS: -1, Level: "info", Text: "line"}
	}
	return out
}

func collect(t *testing.T, source Source, filter Filter) []Progress {
	t.Helper()
	var reports []Progress
	Load(context.Background(), source, filter, func(p Progress) { reports = append(reports, p) })
	if len(reports) == 0 {
		t.Fatal("Load reported nothing")
	}
	return reports
}

func TestLoad_PagesUntilExhausted(t *testing.T) {
	source := &pagedSource{pages: []logindex.QueryResult{
		{Entries: entries(0, 3), NextFrom: 3, Scanned: 3, Records: 5},
		{Entries: entries(3, 2), NextFrom: 5, Scanned: 2, Records: 5, Exhausted: true},
	}}
	reports := collect(t, source, Filter{Text: "boom", Level: "error"})
	last := reports[len(reports)-1]
	if !last.Done || len(last.Rows) != 5 || last.Rows[4].Key != "r4" {
		t.Fatalf("last progress = %+v", last)
	}
	if q := source.queries[1]; q.From != 3 || q.Text != "boom" || len(q.Levels) != 1 || q.Levels[0] != "error" {
		t.Fatalf("second query = %+v", q)
	}
}

func TestLoad_StopsAtRowCap(t *testing.T) {
	source := &pagedSource{pages: []logindex.QueryResult{{Entries: entries(0, maxRows+10), NextFrom: maxRows + 10, Scanned: 1}}}
	last := collect(t, source, Filter{})[0]
	if !last.Truncated || !last.Done || len(last.Rows) != maxRows {
		t.Fatalf("progress = truncated %v done %v rows %d", last.Truncated, last.Done, len(last.Rows))
	}
}

func TestLoad_ReportsQueryError(t *testing.T) {
	source := &pagedSource{pages: []logindex.QueryResult{{Error: "index gone"}}}
	last := collect(t, source, Filter{})[0]
	if last.Err == nil || !last.Done || !strings.Contains(statusLine(last), "index gone") {
		t.Fatalf("progress = %+v", last)
	}
}

func TestLoad_CancelledWhileIndexing(t *testing.T) {
	source := &pagedSource{pages: []logindex.QueryResult{{Indexing: true, NextFrom: 0}}}
	ctx, cancel := context.WithCancel(context.Background())
	reported := make(chan struct{}, 1)
	finished := make(chan struct{})
	go func() {
		Load(ctx, source, Filter{}, func(Progress) { reported <- struct{}{} })
		close(finished)
	}()
	<-reported
	cancel()
	select {
	case <-finished:
	case <-time.After(2 * time.Second):
		t.Fatal("Load kept running after cancel")
	}
}

func TestStatusLine(t *testing.T) {
	cases := map[string]Progress{
		"indexing…":    {Indexing: true},
		"scanning…":    {},
		"refine":       {Truncated: true, Done: true},
		"2 shown · 10": {Rows: make([]Row, 2), Records: 10, Done: true},
	}
	for want, progress := range cases {
		if got := statusLine(progress); !strings.Contains(got, want) {
			t.Errorf("statusLine(%+v) = %q, want %q", progress, got, want)
		}
	}
}

func TestRowHelpers(t *testing.T) {
	if got := firstLine("panic: x\n\tat main.go:3"); got != "panic: x …" {
		t.Errorf("firstLine = %q", got)
	}
	if levelLabel("unknown") != "·" || levelLabel("warn") != "warn" {
		t.Error("levelLabel mismatch")
	}
	if formatTime(-1) != "" || formatTime(0) == "" {
		t.Error("formatTime mismatch")
	}
}

func writeLog(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "app.log")
	lines := []string{
		"2026-12-26T10:00:00Z INFO server started",
		"2026-12-26T10:00:01Z ERROR database unreachable",
		"2026-12-26T10:00:02Z WARN retrying",
		"2026-12-26T10:00:03Z ERROR database still unreachable",
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func waitForRows(t *testing.T, v *Viewer, want int) []Row {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if rows := v.rows.Get(); len(rows) == want && !strings.Contains(v.status.Get(), "…") {
			return rows
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("rows = %d (want %d), status %q", len(v.rows.Get()), want, v.status.Get())
	return nil
}

func TestViewer_FiltersARealFile(t *testing.T) {
	v, err := Open(writeLog(t))
	if err != nil {
		t.Fatal(err)
	}
	defer v.Close()
	if !strings.HasPrefix(v.Title(), "app.log") {
		t.Errorf("Title = %q", v.Title())
	}
	v.Start()
	waitForRows(t, v, 4)

	v.level.Set("error")
	rows := waitForRows(t, v, 2)
	if rows[0].Level != "error" || !strings.Contains(rows[1].Text, "still") {
		t.Fatalf("error rows = %+v", rows)
	}

	v.text.Set("still")
	waitForRows(t, v, 1)
}

func TestViewer_CloseIsIdempotent(t *testing.T) {
	closes := 0
	v := newViewer("x.log", &pagedSource{}, func() { closes++ })
	v.Close()
	v.Close()
	v.reload()
	if closes != 1 {
		t.Fatalf("closer ran %d times", closes)
	}
}

func TestOpen_RejectsMissingFile(t *testing.T) {
	if _, err := Open(""); err == nil {
		t.Error("empty path accepted")
	}
	if _, err := Open(filepath.Join(t.TempDir(), "missing.log")); err == nil {
		t.Error("missing file accepted")
	}
}

// The tree must mount and lay out headless: this is what the window draws.
func TestContent_MountsAndLaysOut(t *testing.T) {
	v := newViewer("app.log", &pagedSource{}, nil)
	v.rows.Set([]Row{{Key: "r0", Time: "10:00", Level: "error", Text: "boom\n\tat x"}})
	ui := fluidui.NewUI()
	if err := ui.AddTree(v.Content()); err != nil {
		t.Fatalf("AddTree: %v", err)
	}
	if err := ui.Layout(fluidui.Rect{W: 960, H: 600}); err != nil {
		t.Fatalf("Layout: %v", err)
	}
	for _, id := range []string{"toolbar", "filter-text", "filter-level", "records", "status"} {
		if _, ok := ui.Bounds(id); !ok {
			t.Errorf("%s not laid out", id)
		}
	}
}
