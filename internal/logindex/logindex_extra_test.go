package logindex

import (
	"context"
	"encoding/json/v2"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestExtraLevelAndDetectionHelpers(t *testing.T) {
	if levelCode("FATAL") != 6 || levelCode("trace") != 1 || levelCode("nope") != 0 {
		t.Fatal("levelCode mismatch")
	}
	cases := []struct {
		line string
		want uint8
	}{
		{"PANIC something", 6},
		{"SEVERE bad", 6},
		{"ERROR failed", 5},
		{`{"err":"x"}`, 5},
		{"warn here", 4},
		{"NOTICE x", 3},
		{"INFO x", 3},
		{"DEBUG x", 2},
		{"TRACE x", 1},
		{"plain text", 0},
	}
	for _, c := range cases {
		if got := detectLevel([]byte(c.line)); got != c.want {
			t.Fatalf("detectLevel(%q) = %d want %d", c.line, got, c.want)
		}
	}
	// long line truncated to 256 bytes: level after 256 is not seen
	long := strings.Repeat("a", 300) + " ERROR"
	if detectLevel([]byte(long)) != 0 {
		t.Fatal("detectLevel should only scan head")
	}
}

func TestExtraFirstTokensAndTimestamps(t *testing.T) {
	first, second := firstTokens([]byte("one\ttwo three"))
	if string(first) != "one" || string(second) != "two" {
		t.Fatalf("firstTokens = %q %q", first, second)
	}
	f, s := firstTokens([]byte("single"))
	if string(f) != "single" || s != nil {
		t.Fatalf("single = %q %v", f, s)
	}
	f, s = firstTokens([]byte("first    second"))
	if string(f) != "first" || string(s) != "second" {
		t.Fatalf("spaces = %q %q", f, s)
	}
	// >128 bytes truncated
	f, _ = firstTokens([]byte(strings.Repeat("x", 200) + " tail"))
	if len(f) != 128 {
		t.Fatalf("head len = %d", len(f))
	}
	if tryLayouts([]byte("short")) != -1 {
		t.Fatal("short token should fail")
	}
	if tryLayouts([]byte("2026-09-10T08:00:00Z")) <= 0 {
		t.Fatal("rfc3339 failed")
	}
	if tryLayouts([]byte("2026-09-10 08:00:05,123")) <= 0 {
		t.Fatal("comma layout failed")
	}
	if tryLayouts([]byte("not-a-timestamp")) != -1 {
		t.Fatal("invalid should fail")
	}
	if parseTimestamp(nil) != -1 {
		t.Fatal("empty should be -1")
	}
	// single token timestamp
	if ts := parseTimestamp([]byte("  2026-09-10T08:00:00Z")); ts <= 0 {
		t.Fatal("leading spaces timestamp failed")
	}
	// pair layout date + time
	if ts := parseTimestamp([]byte("2026-09-10 08:00:05,123")); ts <= 0 {
		t.Fatal("pair timestamp failed")
	}
	// pair non-timestamp
	if ts := parseTimestamp([]byte("hello world")); ts != -1 {
		t.Fatal("non timestamp should be -1")
	}
	if ts := timestampOf([]byte("no timestamp")); ts != -1 {
		t.Fatal("timestampOf plain should be -1")
	}
	if ts := timestampOf([]byte(`{"time":bad}`)); ts != -1 {
		t.Fatal("timestampOf bad json should be -1")
	}
}

func TestExtraJSONTimestampAndContinuation(t *testing.T) {
	// string formats across keys
	if ts := jsonTimestamp([]byte(`{"timestamp":"2026-09-10T08:00:00Z"}`)); ts <= 0 {
		t.Fatal("timestamp string failed")
	}
	if ts := jsonTimestamp([]byte(`{"@timestamp":"2026-09-10T08:00:00Z"}`)); ts <= 0 {
		t.Fatal("at timestamp failed")
	}
	if ts := jsonTimestamp([]byte(`{"eventTime":"2026-09-10T08:00:00Z"}`)); ts <= 0 {
		t.Fatal("eventTime failed")
	}
	if ts := jsonTimestamp([]byte(`{"ts":1757491200}`)); ts != 1757491200000 {
		t.Fatalf("seconds ts = %d", ts)
	}
	if ts := jsonTimestamp([]byte(`{"ts":1757491200000}`)); ts != 1757491200000 {
		t.Fatalf("ms ts = %d", ts)
	}
	if ts := jsonTimestamp([]byte(`{"ts":1757491200000000}`)); ts != 1757491200000 {
		t.Fatalf("us ts = %d", ts)
	}
	if ts := jsonTimestamp([]byte(`{"ts":0}`)); ts != -1 {
		t.Fatal("zero should be ignored")
	}
	if ts := jsonTimestamp([]byte(`{"ts":"not-a-date"}`)); ts != -1 {
		t.Fatal("invalid string should be -1")
	}
	if ts := jsonTimestamp([]byte(`{"ts":`)); ts != -1 {
		t.Fatal("empty after key should be -1")
	}
	if ts := jsonTimestamp([]byte(`no keys`)); ts != -1 {
		t.Fatal("no keys should be -1")
	}
	if ts := jsonTimestamp([]byte(`{"ts":"2026-09-10T08:00:00Z"}`)); ts <= 0 {
		t.Fatal("quoted valid should parse")
	}
	// unquoted numeric at end without comma/brace
	if ts := jsonTimestamp([]byte(`{"ts":1757491200`)); ts != 1757491200000 {
		t.Fatalf("end numeric ts = %d", ts)
	}
	// quoted with empty string
	if ts := jsonTimestamp([]byte(`{"ts":""}`)); ts != -1 {
		t.Fatal("empty quoted should be -1")
	}
	// continuation detection
	if isContinuation(nil) {
		t.Fatal("empty line not continuation")
	}
	for _, line := range []string{" indented", "\ttabbed", "  at x.y", "Caused by: boom", "... 3 more", "Suppressed: x"} {
		if !isContinuation([]byte(line)) {
			t.Fatalf("%q should be continuation", line)
		}
	}
	if isContinuation([]byte("normal line")) {
		t.Fatal("normal line should not be continuation")
	}
}

func TestExtraDecodeEntryAndWriteEntry(t *testing.T) {
	buf := make([]byte, entrySize)
	// writeEntry via bufio not needed: construct raw bytes.
	entry := decodeEntry([]byte{
		1, 0, 0, 0, 0, 0, 0, 0,
		5, 0, 0, 0,
		2, 0, 0, 0, 0, 0, 0, 0,
		255, flagContinuation,
	}, 9)
	if entry.Offset != 1 || entry.Length != 5 || entry.TS != 2 || entry.Index != 9 || !entry.Continuation {
		t.Fatalf("decodeEntry = %+v", entry)
	}
	// out-of-range level wraps modulo len(levelNames)
	entry = decodeEntry(append([]byte{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}, 7, 0), 0)
	if entry.Level != "unknown" || entry.Continuation {
		t.Fatalf("wrapped level = %+v", entry)
	}
	_ = buf
}

func TestExtraOpenErrorsAndFail(t *testing.T) {
	if _, err := Open(filepath.Join(t.TempDir(), "missing.log")); err == nil || !strings.Contains(err.Error(), "cannot read") {
		t.Fatalf("missing open err = %v", err)
	}
	dir := t.TempDir()
	if _, err := Open(dir); err == nil || !strings.Contains(err.Error(), "is a folder") {
		t.Fatalf("folder open err = %v", err)
	}
	// Job.fail sets err and done
	j := &Job{}
	j.fail(errors.New("boom"))
	j.mu.Lock()
	if j.err != "boom" || !j.done {
		t.Fatalf("fail did not update: %+v", j)
	}
	j.mu.Unlock()
	// index on missing path uses fail
	j2 := &Job{path: filepath.Join(t.TempDir(), "nope.log")}
	j2.index(context.Background())
	j2.mu.Lock()
	if j2.err == "" || !j2.done {
		t.Fatalf("index missing path: %+v", j2)
	}
	j2.mu.Unlock()
	// readText edge cases
	if got := (&Job{}).readText(Entry{Length: 0}); got != "" {
		t.Fatalf("zero length = %q", got)
	}
	if got := (&Job{}).readText(Entry{Length: -4}); got != "" {
		t.Fatalf("negative length = %q", got)
	}
	// reader closed -> read error path returns ""
	f, err := os.CreateTemp(t.TempDir(), "r")
	if err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	jr := &Job{reader: f}
	if got := jr.readText(Entry{Length: 3, Offset: 0}); got != "" {
		t.Fatalf("closed reader readText = %q", got)
	}
}

func TestExtraQueryFiltersAndContinuationMode(t *testing.T) {
	job := indexed(t, write(t,
		`2026-09-10T08:00:00Z INFO first`,
		`	at frame`,
		`2026-09-10T08:00:05Z ERROR second`,
		`2026-09-10T08:00:10Z WARN third`,
	))
	// negative From, level filters matching case-insensitively, time range
	res := job.Query(Query{ID: job.ID(), From: -5, Levels: []string{"ERROR", "warn"}, FromTS: time.Date(2026, 9, 10, 8, 0, 5, 0, time.UTC).UnixMilli(), ToTS: time.Date(2026, 9, 10, 8, 0, 5, 0, time.UTC).UnixMilli(), Limit: 10})
	if len(res.Entries) != 1 || res.Entries[0].Level != "error" {
		t.Fatalf("filtered query = %+v", res.Entries)
	}
	// WithContinuations includes the frame line as its own entry
	res = job.Query(Query{ID: job.ID(), WithContinuations: true, Limit: 10})
	if len(res.Entries) != 4 {
		t.Fatalf("with continuations entries = %d", len(res.Entries))
	}
	// limit out of range defaults to 200: use >5000 to ensure clamped and no error
	res = job.Query(Query{ID: job.ID(), Limit: 99999})
	if len(res.Entries) != 3 {
		t.Fatalf("default limit entries = %d", len(res.Entries))
	}
	// continuation not matching previous appended record (filter out first)
	res = job.Query(Query{ID: job.ID(), Levels: []string{"error"}, WithContinuations: false, Limit: 10})
	if len(res.Entries) != 1 || strings.Contains(res.Entries[0].Text, "at frame") {
		t.Fatalf("continuation attached incorrectly: %+v", res.Entries)
	}
	// continuation with no prior match and not requested is skipped
	res = job.Query(Query{ID: job.ID(), Levels: []string{"warn"}, Limit: 10})
	if len(res.Entries) != 1 || res.Entries[0].Level != "warn" {
		t.Fatalf("warn = %+v", res.Entries)
	}
	// invalid index path -> error
	bad := &Job{id: "bad", indexPath: filepath.Join(t.TempDir(), "missing.idx")}
	if r := bad.Query(Query{ID: "bad"}); r.Error == "" {
		t.Fatal("expected query error for missing index")
	}
	// exhausted behavior with Done status
	res = job.Query(Query{ID: job.ID(), From: 100, Limit: 5})
	if !res.Exhausted || res.NextFrom != 100 {
		t.Fatalf("past end = %+v", res)
	}
}

func TestExtraQueryContinuationAttachesToPriorMatchWhenLevelFiltered(t *testing.T) {
	job := indexed(t, write(t,
		`2026-09-10T08:00:00Z ERROR boom`,
		`	at frame`,
	))
	res := job.Query(Query{ID: job.ID(), Levels: []string{"error"}, Limit: 10})
	if len(res.Entries) != 1 || !strings.Contains(res.Entries[0].Text, "at frame") {
		t.Fatalf("continuation should attach: %+v", res.Entries)
	}
}

func TestExtraCloseAllAndHandlers(t *testing.T) {
	job := indexed(t, write(t, "2026-09-10T08:00:00Z INFO one"))
	id := job.ID()
	mux := http.NewServeMux()
	RegisterHandlers(mux)

	// open invalid json
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/logindex/open", strings.NewReader("{")))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("open invalid status = %d", rec.Code)
	}
	// open missing path returns 200 with error
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/logindex/open", strings.NewReader(`{"path":"`+strings.ReplaceAll(filepath.Join(t.TempDir(), "nope.log"), `\`, `\\`)+`"}`)))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "error") {
		t.Fatalf("open missing: %d %s", rec.Code, rec.Body.String())
	}
	// open a real file through handler
	logPath := write(t, "2026-09-10T08:00:00Z INFO via handler")
	body, _ := json.Marshal(map[string]string{"path": logPath})
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/logindex/open", strings.NewReader(string(body))))
	if rec.Code != http.StatusOK {
		t.Fatalf("open real status = %d %s", rec.Code, rec.Body.String())
	}
	var opened Status
	if err := json.Unmarshal(rec.Body.Bytes(), &opened); err != nil || opened.ID == "" {
		t.Fatalf("open response = %s err=%v", rec.Body.String(), err)
	}
	defer Close(opened.ID)

	// status unknown
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/logindex/status?id=nope", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "no longer open") {
		t.Fatalf("status unknown: %d %s", rec.Code, rec.Body.String())
	}
	// status known
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/logindex/status?id="+id, nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), id) {
		t.Fatalf("status known: %d %s", rec.Code, rec.Body.String())
	}
	// query invalid json
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/logindex/query", strings.NewReader("{")))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid request") {
		t.Fatalf("query invalid: %d %s", rec.Code, rec.Body.String())
	}
	// query unknown id
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/logindex/query", strings.NewReader(`{"id":"nope"}`)))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "no longer open") {
		t.Fatalf("query unknown: %d %s", rec.Code, rec.Body.String())
	}
	// query known id
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/logindex/query", strings.NewReader(`{"id":"`+id+`","limit":10}`)))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "entries") {
		t.Fatalf("query known: %d %s", rec.Code, rec.Body.String())
	}
	// cancel and close unknown ids
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/logindex/cancel?id=nope", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("cancel unknown: %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/logindex/close?id=nope", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("close unknown: %d", rec.Code)
	}

	// CloseAll releases open jobs
	job2 := indexed(t, write(t, "2026-09-10T08:00:00Z INFO two"))
	CloseAll()
	if lookup(opened.ID) != nil || lookup(job2.ID()) != nil {
		t.Fatal("CloseAll should close every open job")
	}
	// writeJSON direct
	rec = httptest.NewRecorder()
	writeJSON(rec, http.StatusAccepted, map[string]string{"ok": "yes"})
	if rec.Code != http.StatusAccepted || rec.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("writeJSON: %d %s", rec.Code, rec.Body.String())
	}
}

func TestExtraOpenAndStatusFirstRecord(t *testing.T) {
	// Open on empty file produces done status with no records
	path := filepath.Join(t.TempDir(), "empty.log")
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	job, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer Close(job.ID())
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && !job.Status().Done {
		time.Sleep(5 * time.Millisecond)
	}
	st := job.Status()
	if !st.Done || st.Records != 0 || st.Size != 0 {
		t.Fatalf("empty file status = %+v", st)
	}
	// Close unknown id is a no-op
	Close("does-not-exist")
	Cancel("does-not-exist")
}
