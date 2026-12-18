package devlog

import (
	"bufio"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// initTemp punta il log su una cartella temporanea e chiude il file a fine test
// (su Windows un file aperto impedisce la pulizia di t.TempDir).
func initTemp(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	Init(dir)
	if logFile == nil {
		t.Fatal("Init did not open the log file")
	}
	t.Cleanup(func() {
		mu.Lock()
		defer mu.Unlock()
		if logFile != nil {
			_ = logFile.Close() // best effort: il file è solo di test
			logFile = nil
		}
	})
	return dir
}

func TestInitWritesLevelsAndSources(t *testing.T) {
	dir := initTemp(t)
	if Dir() != filepath.Join(dir, "logs") {
		t.Fatalf("Dir() = %q", Dir())
	}
	if filepath.Dir(CurrentPath()) != Dir() || !strings.HasSuffix(CurrentPath(), ".jsonl") {
		t.Fatalf("CurrentPath() = %q", CurrentPath())
	}

	Log("fnA", "debug msg", map[string]any{"k": "v"})
	Info("fnB", "info msg", nil)
	Err("fnC", "error msg", errors.New("boom"), nil)
	Err("fnD", "error without err", nil, map[string]any{"x": 1})
	WriteSource("frontend", "WARN", "console", "from ui", nil)

	entries, err := ReadEntries(CurrentPath(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 5 {
		t.Fatalf("entries = %+v", entries)
	}
	want := []struct{ level, fn, source string }{
		{"DEBUG", "fnA", "backend"},
		{"INFO", "fnB", "backend"},
		{"ERROR", "fnC", "backend"},
		{"ERROR", "fnD", "backend"},
		{"WARN", "console", "frontend"},
	}
	for i, w := range want {
		e := entries[i]
		if e.Level != w.level || e.Func != w.fn || e.Source != w.source {
			t.Errorf("entry %d = %+v, want %+v", i, e, w)
		}
	}
	if entries[2].Data["error"] != "boom" {
		t.Errorf("Err must record the error: %+v", entries[2].Data)
	}
	if _, ok := entries[3].Data["error"]; ok {
		t.Errorf("nil error must not add a key: %+v", entries[3].Data)
	}
	if entries[1].I <= entries[0].I {
		t.Errorf("indexes must grow: %d, %d", entries[0].I, entries[1].I)
	}

	files, err := ListFiles()
	if err != nil || len(files) != 1 || files[0].Name != filepath.Base(CurrentPath()) || files[0].Size == 0 {
		t.Fatalf("ListFiles = %+v, %v", files, err)
	}
	read, err := ReadFile(files[0].Name)
	if err != nil || len(read) != 5 {
		t.Fatalf("ReadFile = %d entries, %v", len(read), err)
	}

	Clear()
	after, err := ReadEntries(CurrentPath(), 0)
	if err != nil || len(after) != 0 {
		t.Fatalf("after Clear = %+v, %v", after, err)
	}
	Info("fnE", "after clear", nil)
	after, err = ReadEntries(CurrentPath(), 0)
	if err != nil || len(after) != 1 || after[0].Msg != "after clear" {
		t.Fatalf("write after Clear = %+v, %v", after, err)
	}
}

func TestListFilesSkipsOtherFilesAndDirs(t *testing.T) {
	dir := initTemp(t)
	logs := filepath.Join(dir, "logs")
	if err := os.WriteFile(filepath.Join(logs, "notes.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(logs, "old.jsonl"), 0o755); err != nil {
		t.Fatal(err)
	}
	files, err := ListFiles()
	if err != nil || len(files) != 1 {
		t.Fatalf("ListFiles = %+v, %v", files, err)
	}
}

func TestListFilesMissingDir(t *testing.T) {
	old := baseDir
	baseDir = filepath.Join(t.TempDir(), "missing")
	t.Cleanup(func() { baseDir = old })
	if _, err := ListFiles(); err == nil {
		t.Fatal("missing logs dir must fail")
	}
	if _, err := ReadFile("debug.jsonl"); err == nil {
		t.Fatal("missing file must fail")
	}
}

func TestWriteWithoutFileIsNoop(t *testing.T) {
	mu.Lock()
	saved := logFile
	logFile = nil
	mu.Unlock()
	t.Cleanup(func() { logFile = saved })
	Info("fn", "dropped", nil) // non deve andare in panic
	Clear()
}

func TestInitFailsOnUnwritableBase(t *testing.T) {
	// Una "cartella base" che è un file: MkdirAll fallisce e Init non apre nulla.
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	saved := logFile
	logFile = nil
	mu.Unlock()
	t.Cleanup(func() { logFile = saved })
	Init(file)
	if logFile != nil {
		t.Fatal("Init must not open a file under a non-directory base")
	}
}

func TestReadEntriesMissingFile(t *testing.T) {
	if _, err := ReadEntries(filepath.Join(t.TempDir(), "nope.jsonl"), 0); err == nil {
		t.Fatal("missing file must fail")
	}
	if _, err := ReadSince(filepath.Join(t.TempDir(), "nope.jsonl"), 0, 0); err == nil {
		t.Fatal("missing file must fail")
	}
}

func TestReadSinceLimitAndNegativeOffset(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.jsonl")
	if err := os.WriteFile(path, []byte(`{"msg":"a"}`+"\n"+`{"msg":"b"}`+"\n"+`{"msg":"c"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	chunk, err := ReadSince(path, -5, 2)
	if err != nil || len(chunk.Entries) != 2 || chunk.Entries[0].Msg != "b" {
		t.Fatalf("chunk = %+v, %v", chunk, err)
	}
}

func TestStreamHandler(t *testing.T) {
	initTemp(t)
	mux := http.NewServeMux()
	RegisterHandlers(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	resp, err := http.Post(srv.URL+"/devlogs/stream", "text/plain", nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close() // solo lo status conta
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("POST status = %d", resp.StatusCode)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/devlogs/stream", nil)
	if err != nil {
		t.Fatal(err)
	}
	// Gli header arrivano solo con il primo evento e il flusso parte dalla fine del file:
	// si scrive di continuo finché il client non riceve una riga.
	stop := make(chan struct{})
	writerDone := make(chan struct{})
	defer func() { close(stop); <-writerDone }()
	go func() {
		defer close(writerDone)
		tick := time.NewTicker(100 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-stop:
				return
			case <-tick.C:
				Info("stream", "live entry", nil)
			}
		}
	}()
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("Content-Type = %q", ct)
	}
	scanner := bufio.NewScanner(resp.Body)
	for scanner.Scan() {
		if line := scanner.Text(); strings.HasPrefix(line, "data: ") {
			if !strings.Contains(line, "live entry") {
				t.Fatalf("line = %q", line)
			}
			return
		}
	}
	t.Fatalf("no SSE line received: %v", scanner.Err())
}

func TestStreamHandlerMissingFile(t *testing.T) {
	old := baseDir
	baseDir = filepath.Join(t.TempDir(), "missing")
	t.Cleanup(func() { baseDir = old })
	rec := httptest.NewRecorder()
	streamHandler(rec, httptest.NewRequest(http.MethodGet, "/devlogs/stream", nil))
	if !strings.Contains(rec.Body.String(), "log file not found") {
		t.Fatalf("body = %q", rec.Body.String())
	}
}
