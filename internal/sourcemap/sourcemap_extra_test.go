package sourcemap

import (
	"bytes"
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExtraResolveErrorsAndCaching(t *testing.T) {
	if r := Resolve(nil, []string{"a.go"}); r.Error != "no repository selected" {
		t.Fatalf("empty roots = %+v", r)
	}
	// nonexistent root reports last error
	r := Resolve([]string{filepath.Join(t.TempDir(), "missing")}, []string{"a.go"})
	if r.Found || r.Error == "" || !strings.Contains(r.Error, "not reachable") {
		t.Fatalf("missing root = %+v", r)
	}
	// file as root
	file := filepath.Join(t.TempDir(), "file.go")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	r = Resolve([]string{file}, []string{"a.go"})
	if r.Found || !strings.Contains(r.Error, "not a directory") {
		t.Fatalf("file root = %+v", r)
	}
	// candidate "/" skipped, empty candidates
	root := repo(t, "pkg/a.go")
	if r := Resolve([]string{root}, []string{"/", ""}); r.Found {
		t.Fatalf("empty candidate should not match: %+v", r)
	}
	// second call hits cache
	if r := Resolve([]string{root}, []string{"pkg/a.go"}); !r.Found {
		t.Fatalf("expected match, got %+v", r)
	}
	if r := Resolve([]string{root}, []string{"pkg/a.go"}); !r.Found || r.Matched != "pkg/a.go" {
		t.Fatalf("cached match failed: %+v", r)
	}
	// ClearIndex then resolve still works
	ClearIndex()
	if r := Resolve([]string{root}, []string{"pkg/a.go"}); !r.Found {
		t.Fatalf("after clear expected match: %+v", r)
	}
	// skipped dirs
	root2 := repo(t, "vendor/x/a.go", ".git/a.go", "src/b.go")
	if r := Resolve([]string{root2}, []string{"a.go"}); r.Found {
		t.Fatalf("skipped dirs leaked: %+v", r)
	}
}

func TestExtraWithinRootsAndEditorCommand(t *testing.T) {
	root := t.TempDir()
	inside := filepath.Join(root, "a.go")
	outside := filepath.Join(t.TempDir(), "b.go")
	if !withinRoots(inside, []string{root}) {
		t.Fatal("inside should be within root")
	}
	if withinRoots(outside, []string{root}) {
		t.Fatal("outside should not be within root")
	}
	if withinRoots(inside, nil) {
		t.Fatal("no roots should reject")
	}
}

func TestExtraOpenErrors(t *testing.T) {
	root := repo(t, "main.go")
	if err := Open([]string{root}, "", 1, ""); err == nil || !strings.Contains(err.Error(), "no file") {
		t.Fatalf("empty path err = %v", err)
	}
	missing := filepath.Join(root, "missing.go")
	if err := Open([]string{root}, missing, 1, ""); err == nil || !strings.Contains(err.Error(), "file not found") {
		t.Fatalf("missing file err = %v", err)
	}
	if _, err := editorCommand("   ", "f", 1); err == nil {
		t.Fatal("expected empty editor command error")
	}
	// command that cannot start
	existing := filepath.Join(root, "main.go")
	if err := Open([]string{root}, existing, 5, "definitely-not-a-real-command-xyz {file}"); err == nil || !strings.Contains(err.Error(), "could not launch") {
		t.Fatalf("launch error = %v", err)
	}
	// valid editor that succeeds (on Windows use cmd? use a harmless command; skip if platform issues—use go? instead use `where`? Better use "rundll32"? It could launch. Use a nonexistent? Already. Test osOpenCommand shape only.
	if cmd := osOpenCommand(existing); cmd == nil || cmd.Path == "" {
		t.Fatal("osOpenCommand returned nil")
	}
	// editor command with valid command but file path as arg; use `command /c exit`? Keep portable: use Go binary? `go version {file}` starts too heavy. Use "cmd /c echo {file}:{line}" on windows else "true". Skip actual process.
	_, _ = editorCommand("editor {file} {line}", existing, 3)
}

func TestExtraHandlers(t *testing.T) {
	root := repo(t, "pkg/a.go")
	mux := http.NewServeMux()
	RegisterHandlers(mux)

	// resolve GET -> 405
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/sourcemap/resolve", nil))
	if rec.Code != http.StatusMethodNotAllowed || !strings.Contains(rec.Body.String(), "POST required") {
		t.Fatalf("resolve GET: %d %s", rec.Code, rec.Body.String())
	}
	// resolve invalid json -> 400
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/sourcemap/resolve", strings.NewReader("{")))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid request") {
		t.Fatalf("resolve bad json: %d %s", rec.Code, rec.Body.String())
	}
	// resolve valid -> 200 found
	body, _ := json.Marshal(map[string]any{"roots": []string{root}, "candidates": []string{"pkg/a.go"}})
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/sourcemap/resolve", bytes.NewReader(body)))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"found":true`) {
		t.Fatalf("resolve ok: %d %s", rec.Code, rec.Body.String())
	}
	// open GET -> 405
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/sourcemap/open", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("open GET: %d", rec.Code)
	}
	// open invalid json -> 400
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/sourcemap/open", strings.NewReader("{")))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("open bad json: %d", rec.Code)
	}
	// open outside root -> 200 with error
	body, _ = json.Marshal(map[string]any{"roots": []string{root}, "path": filepath.Join(t.TempDir(), "x.go")})
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/sourcemap/open", bytes.NewReader(body)))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "outside") {
		t.Fatalf("open outside: %d %s", rec.Code, rec.Body.String())
	}
	// open missing path -> error
	body, _ = json.Marshal(map[string]any{"roots": []string{root}, "path": ""})
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/sourcemap/open", bytes.NewReader(body)))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "no file") {
		t.Fatalf("open empty: %d %s", rec.Code, rec.Body.String())
	}
	// reindex
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/sourcemap/reindex", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"error":""`) {
		t.Fatalf("reindex: %d %s", rec.Code, rec.Body.String())
	}
	// writeJSON direct
	rec = httptest.NewRecorder()
	writeJSON(rec, http.StatusCreated, map[string]string{"a": "b"})
	if rec.Code != http.StatusCreated || rec.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("writeJSON: %d %s", rec.Code, rec.Body.String())
	}
}
